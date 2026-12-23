package calendar

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/ics"
	"github.com/jeremi16/ressist-api/internal/pkg/classcode"
	"github.com/jeremi16/ressist-api/internal/pkg/coursealias"
	"github.com/jeremi16/ressist-api/internal/pkg/sortutil"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"gorm.io/gorm"
)

const (
	upcomingWindowDays = 60
	syncCooldown       = time.Hour
)

// Handler handles calendar HTTP requests. Renamed from CalendarHandler.
type Handler struct {
	db  *gorm.DB
	svc *Service
}

// NewHandler creates a new Handler.
func NewHandler(db *gorm.DB, cfg *config.Config) *Handler {
	return NewHandlerWithService(db, NewService(db, cfg))
}

// NewHandlerWithService creates a Handler that shares an existing Service.
func NewHandlerWithService(db *gorm.DB, svc *Service) *Handler {
	return &Handler{db: db, svc: svc}
}

// GetRaw returns raw Moodle ICS for debugging parser (Opsi A).
func (h *Handler) GetRaw(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	user, err := h.findUser(c, userID)
	if err != nil {
		h.respondUserLookupError(c, err)
		return
	}
	if user.MoodleCalendarURL == nil || text.Dereference(user.MoodleCalendarURL, "") == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "moodle calendar URL not configured"})
		return
	}
	raw, err := h.svc.MoodleClient().FetchMoodleCalendar(c.Request.Context(), *user.MoodleCalendarURL)
	if err != nil {
		log.Printf("[calendar] raw calendar fetch failed user=%s err=%v", userID, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to fetch moodle calendar", "details": syncErrorCode(err)})
		return
	}
	// Also parse to count, for quick sanity
	parsed := ics.ParseMoodleICS(raw)
	c.Header("X-Event-Count", strconv.Itoa(len(parsed)))
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(raw))
}

// GetPreview returns calendar preview (cached or fresh).
func (h *Handler) GetPreview(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	user, err := h.findUser(c, userID)
	if err != nil {
		h.respondUserLookupError(c, err)
		return
	}

	providers := h.svc.GetEnabledProviders(user)
	forceRefresh := c.Query("force") == "true"
	sortBy := sortutil.Parse(c.Query("sort"))

	if forceRefresh {
		// The cooldown was previously only advertised via nextRefreshAt and
		// never enforced, so ?force=true was an unbounded fan-out trigger.
		if h.rejectIfCoolingDown(c, user) {
			return
		}
		response, err := h.syncAndBuildResponse(c, user, providers, sortBy)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to refresh calendar preview"})
			return
		}
		c.JSON(http.StatusOK, response)
		return
	}

	response, err := h.buildResponse(c, user, providers, nil, true, sortBy)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch calendar preview"})
		return
	}
	c.JSON(http.StatusOK, response)
}

// TestPreview tests LMS sources without caching.
func (h *Handler) TestPreview(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req calendarTestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	user, err := h.findUser(c, userID)
	if err != nil {
		h.respondUserLookupError(c, err)
		return
	}

	providers := h.getTestProviders(user, req)
	if len(providers) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No LMS source configured for testing"})
		return
	}

	sortBy := sortutil.Parse(c.Query("sort"))
	// TestPreview syncs exactly like a forced refresh, so it is subject to the
	// same budget.
	if h.rejectIfCoolingDown(c, user) {
		return
	}
	response, err := h.syncAndBuildResponse(c, user, providers, sortBy)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to test calendar"})
		return
	}
	c.JSON(http.StatusOK, response)
}

// syncAndBuildResponse syncs data and builds response.
func (h *Handler) syncAndBuildResponse(c *gin.Context, user *models.User, providers []string, sortBy string) (gin.H, error) {
	if len(providers) == 0 {
		return h.buildResponse(c, user, providers, nil, true, sortBy)
	}

	result, done := h.svc.syncDetached(c.Request.Context(), user, providers)
	if !done {
		response, err := h.buildResponse(c, user, providers, nil, true, sortBy)
		if err != nil {
			return nil, err
		}
		response["syncInProgress"] = true
		response["newAssignments"] = []newAssignmentInfo{}
		response["newAssignmentsCount"] = 0
		return response, nil
	}
	fromCache := result.succeeded == 0

	// Per-provider timestamps are now updated inside Service.SyncProviders.
	// Keep in-memory user timestamps in sync for response.
	if result.succeeded > 0 {
		now := time.Now().UTC()
		user.LMSLastSyncedAt = &now
	}

	response, err := h.buildResponse(c, user, providers, result.sources, fromCache, sortBy)
	if err != nil {
		return nil, err
	}

	response["newAssignments"] = result.created
	response["newAssignmentsCount"] = len(result.created)
	return response, nil
}

// buildResponse builds the calendar response.
func (h *Handler) buildResponse(c *gin.Context, user *models.User, providers []string, sourceInfoOverride []calendarSourceInfo, fromCache bool, sortBy string) (gin.H, error) {
	events, err := h.loadCachedEvents(c, user.ID, providers, sortBy)
	if err != nil {
		return nil, err
	}

	// Filter tasks (per-matkul single, fallback tampil semua)
	events = classcode.FilterWithCourseClass(events, user.MutedCourses, user.ClassCode, user.CourseKeywordFilters, user.CourseClassFilters)

	// Parse course aliases and apply them to previews
	aliases := coursealias.Parse(user.CourseAliases)
	previews := h.convertEventsToPreviews(events, aliases)
	sourceInfo := h.buildSourceInfo(user, providers, events, sourceInfoOverride)
	successful := 0
	for _, source := range sourceInfo {
		if source.Success {
			successful++
		}
	}
	nextRefreshAt := h.calculateNextRefreshAt(user)

	return gin.H{
		"events":            previews,
		"sources":           sourceInfo,
		"total":             len(previews),
		"successfulSources": successful,
		"failedSources":     len(sourceInfo) - successful,
		"fromCache":         fromCache,
		"sortBy":            sortBy,
		"lastSyncedAt":      user.LMSLastSyncedAt,
		"nextRefreshAt":     nextRefreshAt,
	}, nil
}

// convertEventsToPreviews converts Event models to preview structs.
func (h *Handler) convertEventsToPreviews(events []models.Event, aliases map[string]string) []calendarEventPreview {
	previews := make([]calendarEventPreview, 0, len(events))
	for _, event := range events {
		originalCourse := text.Dereference(event.Course, "Unknown Course")
		course := coursealias.Apply(originalCourse, aliases)
		status := event.Status
		if status == "" {
			if event.Completed {
				status = "completed"
			} else {
				status = "pending"
			}
		}
		previews = append(previews, calendarEventPreview{
			ID:              event.ID,
			Title:           event.Title,
			FullTitle:       event.Title,
			Course:          course,
			OriginalCourse:  originalCourse,
			CourseID:        event.CourseID,
			ClassCode:       event.ClassCode,
			Description:     event.Description,
			URL:             event.URL,
			Deadline:        event.Deadline.UTC().Format(time.RFC3339),
			TimeRemaining:   formatTimeRemaining(event.Deadline),
			DeadlineDate:    event.Deadline,
			Source:          event.Source,
			Completed:       event.Completed,
			CompletedAt:     event.CompletedAt,
			Status:          status,
			StatusUpdatedAt: event.StatusUpdatedAt,
		})
	}
	return previews
}

// buildSourceInfo builds source info list. Without a fresh result it reports
// the stored outcome of the last sync, so a broken connection stays visible.
func (h *Handler) buildSourceInfo(user *models.User, providers []string, events []models.Event, override []calendarSourceInfo) []calendarSourceInfo {
	if override != nil {
		return override
	}

	sourceInfo := make([]calendarSourceInfo, 0, len(providers))
	for _, provider := range providers {
		syncError := user.MoodleSyncError
		if provider == "google_classroom" {
			syncError = user.GoogleSyncError
		}
		count := 0
		for _, event := range events {
			if event.Source == provider {
				count++
			}
		}
		sourceInfo = append(sourceInfo, calendarSourceInfo{Provider: provider, Count: count, Success: syncError == "", Error: syncError})
	}
	return sourceInfo
}

// calculateNextRefreshAt calculates when next refresh is allowed.
func (h *Handler) calculateNextRefreshAt(user *models.User) *time.Time {
	if user.LMSLastSyncedAt == nil {
		return nil
	}
	next := user.LMSLastSyncedAt.Add(syncCooldown)
	return &next
}

// cooldownRemaining reports how long until a forced refresh is allowed again.
//
// This deliberately reads LMSLastSyncedAt — the same field
// calculateNextRefreshAt advertises to clients as nextRefreshAt. Enforcing on
// a different field would make the response header lie.
func (h *Handler) cooldownRemaining(user *models.User) (time.Duration, bool) {
	if user == nil || user.LMSLastSyncedAt == nil {
		return 0, false
	}
	if elapsed := time.Since(*user.LMSLastSyncedAt); elapsed < syncCooldown {
		return syncCooldown - elapsed, true
	}
	return 0, false
}

// rejectIfCoolingDown writes a 429 + Retry-After when the user refreshed too
// recently, and reports whether it handled the request.
func (h *Handler) rejectIfCoolingDown(c *gin.Context, user *models.User) bool {
	remaining, cooling := h.cooldownRemaining(user)
	if !cooling {
		return false
	}
	seconds := int(remaining.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	c.Header("Retry-After", strconv.Itoa(seconds))
	c.JSON(http.StatusTooManyRequests, gin.H{
		"error":               "refresh cooldown active",
		"retry_after_seconds": seconds,
		"next_refresh_at":     h.calculateNextRefreshAt(user),
	})
	return true
}

// loadCachedEvents loads events from database. Excludes completed/missed tasks so calendar only shows pending.
func (h *Handler) loadCachedEvents(c *gin.Context, userID string, providers []string, sortBy string) ([]models.Event, error) {
	if len(providers) == 0 {
		return []models.Event{}, nil
	}

	now := time.Now()
	cutoff := now.Add(time.Hour * 24 * upcomingWindowDays)

	var events []models.Event
	err := h.db.WithContext(c.Request.Context()).
		Where("user_id = ? AND source IN ? AND deadline > ? AND deadline <= ? AND (status = ? OR (status IS NULL OR status = '') AND (completed IS NULL OR completed = ?))", userID, providers, now, cutoff, "pending", false).
		Order(sortutil.OrderClause(sortBy)).
		Find(&events).Error
	if err != nil {
		return nil, err
	}
	return events, nil
}

// getTestProviders returns providers for testing based on request.
func (h *Handler) getTestProviders(user *models.User, req calendarTestRequest) []string {
	var providers []string
	if req.TestMoodle && user.MoodleEnabled && user.MoodleCalendarURL != nil {
		providers = append(providers, "moodle")
	}
	if req.TestGoogle && user.GoogleClassroomEnabled {
		providers = append(providers, "google_classroom")
	}
	return providers
}

// findUser finds a user by ID.
func (h *Handler) findUser(c *gin.Context, userID string) (*models.User, error) {
	var user models.User
	err := h.db.WithContext(c.Request.Context()).Where("id = ?", userID).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// respondUserLookupError responds with appropriate error for user lookup failure.
func (h *Handler) respondUserLookupError(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch user"})
}

// formatTimeRemaining formats the remaining time until deadline.
func formatTimeRemaining(deadline time.Time) string {
	now := time.Now()
	if !deadline.After(now) {
		return "deadline lewat"
	}

	diff := deadline.Sub(now)
	days := int(diff.Hours()) / 24
	hours := int(diff.Hours()) % 24
	minutes := int(diff.Minutes()) % 60

	if days > 0 {
		if hours > 0 {
			return strings.TrimSpace(daysToString(days) + " " + hoursToString(hours))
		}
		if days == 1 {
			return dayLabelForTomorrow(deadline, now, diff)
		}
		return daysToString(days)
	}
	if hours > 0 {
		if minutes > 0 {
			return strings.TrimSpace(hoursToString(hours) + " " + minutesToString(minutes))
		}
		return hoursToString(hours)
	}
	if minutes > 0 {
		return minutesToString(minutes)
	}
	return "kurang dari 1 menit"
}

// wib is Asia/Jakarta (UTC+7, no DST) for calendar-day comparisons.
var wib = time.FixedZone("WIB", 7*3600)

// dayLabelForTomorrow maps the "1 hari" bucket: midnight WIB -> "Hari ini",
// otherwise "besok" only when diff <=24h and the WIB calendar day differs.
func dayLabelForTomorrow(deadline, now time.Time, diff time.Duration) string {
	dl := deadline.In(wib)
	nw := now.In(wib)
	if dl.Hour() == 0 && dl.Minute() == 0 {
		return "Hari ini"
	}
	if diff <= 24*time.Hour && (dl.YearDay() != nw.YearDay() || dl.Year() != nw.Year()) {
		return "besok"
	}
	return daysToString(1)
}

func daysToString(days int) string {
	return strconv.Itoa(days) + " hari"
}

func hoursToString(hours int) string {
	return strconv.Itoa(hours) + " jam"
}

func minutesToString(minutes int) string {
	return strconv.Itoa(minutes) + " menit"
}
