package botservice

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/classcode"
	"github.com/jeremi16/ressist-api/internal/pkg/coursealias"
	"gorm.io/gorm"
)

// Handler serves service-to-service endpoints for ressist-bot.
// All routes are guarded by middleware.RequireBotService.
type Handler struct {
	db *gorm.DB
}

// NewHandler creates a new internal Handler.
func NewHandler(db *gorm.DB) *Handler {
	return &Handler{db: db}
}

// GetUserByTelegram resolves a telegram chat id to a user id.
// GET /internal/users/by-telegram/:chatID
func (h *Handler) GetUserByTelegram(c *gin.Context) {
	chatID := strings.TrimSpace(c.Param("chatID"))
	if chatID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "chatID is required"})
		return
	}
	var users []models.User
	if err := h.db.WithContext(c.Request.Context()).
		Where("telegram_chat_id = ?", chatID).
		Limit(2).
		Find(&users).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	// More than one row claiming the same chat means the binding is ambiguous;
	// picking one arbitrarily would deliver another user's reminders to
	// whoever happens to sort first.
	if len(users) > 1 {
		log.Printf("[botservice] ambiguous telegram chat binding detected")
		c.JSON(http.StatusConflict, gin.H{"error": "ambiguous chat binding"})
		return
	}
	if len(users) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	user := users[0]
	c.JSON(http.StatusOK, gin.H{
		"id":                user.ID,
		"name":              user.Name,
		"telegram_enabled":  user.TelegramEnabled,
		"telegram_chat_id":  user.TelegramChatID,
		"telegram_username": user.TelegramUsername,
	})
}

// GetUser returns the minimal profile the bot needs for /status.
// GET /internal/users/:id
func (h *Handler) GetUser(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id is required"})
		return
	}
	var user models.User
	if err := h.db.WithContext(c.Request.Context()).
		Where("id = ?", id).
		First(&user).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"id":               user.ID,
		"name":             user.Name,
		"telegram_enabled": user.TelegramEnabled,
		"telegram_chat_id": user.TelegramChatID,
		"morning_briefing": user.MorningBriefing,
		"reminder_hours":   user.ReminderHours,
		"muted_courses":    user.MutedCourses,
		"class_code":       user.ClassCode,
	})
}

type verifyTelegramRequest struct {
	Code             string  `json:"code"`
	ChatID           string  `json:"chat_id"`
	TelegramUsername *string `json:"telegram_username"`
}

// telegramAttemptWindow is how long a failed verification is remembered, and
// how long a chat is locked out once it exceeds maxTelegramAttempts.
const (
	maxTelegramAttempts   = 5
	telegramAttemptWindow = 10 * time.Minute
)

// verifyAttemptLimiter tracks failed code redemptions per chat id.
type verifyAttemptLimiter struct {
	mu      sync.Mutex
	entries map[string]*attemptEntry
}

type attemptEntry struct {
	count     int
	firstSeen time.Time
	lockedFor time.Time
}

var telegramAttempts = &verifyAttemptLimiter{entries: make(map[string]*attemptEntry)}

// allow reports whether this chat id may attempt a redemption now.
func (l *verifyAttemptLimiter) allow(chatID string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry, ok := l.entries[chatID]
	if !ok {
		return true, 0
	}
	if now.Sub(entry.firstSeen) > telegramAttemptWindow {
		delete(l.entries, chatID)
		return true, 0
	}
	if now.Before(entry.lockedFor) {
		return false, entry.lockedFor.Sub(now)
	}
	return true, 0
}

// fail records a failed attempt and returns the lockout duration once the
// threshold is reached (0 otherwise).
func (l *verifyAttemptLimiter) fail(chatID string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	// Opportunistic cleanup so the map cannot grow without bound.
	if len(l.entries) > 4096 {
		for k, v := range l.entries {
			if now.Sub(v.firstSeen) > telegramAttemptWindow {
				delete(l.entries, k)
			}
		}
	}

	entry, ok := l.entries[chatID]
	if !ok || now.Sub(entry.firstSeen) > telegramAttemptWindow {
		l.entries[chatID] = &attemptEntry{count: 1, firstSeen: now}
		return 0
	}
	entry.count++
	if entry.count >= maxTelegramAttempts {
		entry.lockedFor = now.Add(telegramAttemptWindow)
		entry.count = 0
		entry.firstSeen = now
		return telegramAttemptWindow
	}
	return 0
}

func (l *verifyAttemptLimiter) reset(chatID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, chatID)
}

// recordFailedAttempt logs the failure and locks the chat out after too many.
func (h *Handler) recordFailedAttempt(c *gin.Context, chatID string) {
	now := time.Now()
	if lock := telegramAttempts.fail(chatID, now); lock > 0 {
		log.Printf("[botservice] telegram verify locked out after %d failed attempts", maxTelegramAttempts)
	}
}

// VerifyTelegram links a telegram chat to a user via verify code.
// POST /internal/telegram/verify
// Logic moved here from the old in-process bot so ressist-bot stays stateless.
func (h *Handler) VerifyTelegram(c *gin.Context) {
	var req verifyTelegramRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	// Codes are generated in upper case; people retype them in either.
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.ChatID = strings.TrimSpace(req.ChatID)
	if req.Code == "" || req.ChatID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code and chat_id are required"})
		return
	}

	if ok, wait := telegramAttempts.allow(req.ChatID, time.Now()); !ok {
		seconds := int(wait.Seconds())
		if seconds < 1 {
			seconds = 1
		}
		c.Header("Retry-After", strconv.Itoa(seconds))
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":               "too many failed attempts",
			"retry_after_seconds": seconds,
		})
		return
	}

	var user models.User
	if err := h.db.WithContext(c.Request.Context()).
		Where("telegram_verify_code = ? AND telegram_verify_expires > ?", req.Code, time.Now()).
		First(&user).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			// A wrong guess must cost something, otherwise the code space can
			// be swept silently. We do not know whose code was guessed, so the
			// counter is keyed by the chat that is guessing.
			h.recordFailedAttempt(c, req.ChatID)
			c.JSON(http.StatusNotFound, gin.H{"error": "invalid or expired code"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}

	// One chat belongs to one account. Report it, instead of failing on the
	// unique index with an opaque 500.
	var bound int64
	if err := h.db.WithContext(c.Request.Context()).Model(&models.User{}).
		Where("telegram_chat_id = ? AND id <> ?", req.ChatID, user.ID).
		Count(&bound).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	if bound > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "chat already linked to another account"})
		return
	}

	updates := map[string]interface{}{
		"telegram_chat_id":        &req.ChatID,
		"telegram_enabled":        true,
		"telegram_verify_code":    nil,
		"telegram_verify_expires": nil,
	}
	if req.TelegramUsername != nil && strings.TrimSpace(*req.TelegramUsername) != "" {
		username := strings.TrimSpace(*req.TelegramUsername)
		updates["telegram_username"] = &username
	}
	if err := h.db.WithContext(c.Request.Context()).
		Model(&user).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to link telegram"})
		return
	}
	telegramAttempts.reset(req.ChatID)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"user_id": user.ID,
		"name":    user.Name,
	})
}

// The gorm tag on ChatID matters: Scan maps columns by field name, so without
// it the chat id silently came back null and the bot skipped every reminder.
type dueAssignment struct {
	ID     string  `json:"id"`
	UserID string  `json:"user_id"`
	Title  string  `json:"title"`
	Course *string `json:"course"`
	// OriginalCourse is the LMS name; preferences are keyed by it.
	OriginalCourse *string   `json:"original_course"`
	ClassCode      *string   `json:"class_code"`
	Deadline       time.Time `json:"deadline"`
	RemindersSent  string    `json:"reminders_sent"`
	ChatID         *string   `json:"telegram_chat_id" gorm:"column:telegram_chat_id"`
	UserName       string    `json:"user_name"`
	Completed      bool      `json:"completed"`
	// Filters are already applied here; they are still sent for older bots.
	MutedCourses         string  `json:"muted_courses"`
	UserClassCode        *string `json:"user_class_code"`
	CourseKeywordFilters string  `json:"course_keyword_filters"`
	CourseClassFilters   string  `json:"course_class_filters"`
	ReminderHours        string  `json:"reminder_hours"`
	CourseAliases        string  `json:"-"`
}

// GetDueAssignments returns assignments due ~hoursBefore from now with owner chat info.
// GET /internal/scheduler/due?hours_before=24&window_minutes=30
// Lets the stateless bot send reminders without DB access. The owner's muted,
// class and keyword filters are applied here, so the rules exist only once.
func (h *Handler) GetDueAssignments(c *gin.Context) {
	hoursBefore := atoiDefault(c.Query("hours_before"), 24)
	windowMinutes := atoiDefault(c.Query("window_minutes"), 12)

	wib := time.FixedZone("WIB", 7*3600)
	now := time.Now().In(wib)
	target := now.Add(time.Duration(hoursBefore) * time.Hour)
	start := target.Add(-time.Duration(windowMinutes) * time.Minute)
	end := target.Add(time.Duration(windowMinutes) * time.Minute)

	var rows []dueAssignment
	if err := h.db.WithContext(c.Request.Context()).
		Table("events").
		Select("events.id, events.user_id, events.title, events.course as original_course, events.class_code, events.deadline, events.reminders_sent, events.completed, users.telegram_chat_id, users.name as user_name, users.muted_courses, users.class_code as user_class_code, users.course_keyword_filters, users.course_class_filters, users.course_aliases, users.reminder_hours").
		Joins("JOIN users ON users.id = events.user_id").
		Where("events.deadline BETWEEN ? AND ? AND ((events.status = ? OR events.status IS NULL OR events.status = '') AND events.completed = ?) AND users.telegram_enabled = ? AND users.telegram_chat_id IS NOT NULL", start, end, "pending", false, true).
		Scan(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	due := make([]dueAssignment, 0, len(rows))
	for _, row := range rows {
		event := models.Event{Title: row.Title, Course: row.OriginalCourse, ClassCode: row.ClassCode}
		if len(classcode.FilterWithCourseClass([]models.Event{event}, row.MutedCourses, row.UserClassCode, row.CourseKeywordFilters, row.CourseClassFilters)) == 0 {
			continue
		}
		row.Course = coursealias.ApplyPtr(row.OriginalCourse, coursealias.Parse(row.CourseAliases))
		due = append(due, row)
	}
	c.JSON(http.StatusOK, due)
}

type markSentRequest struct {
	AssignmentID string `json:"assignment_id"`
	Key          string `json:"key"`
}

// MarkReminderSent appends a reminder key (e.g. "24h") to events.reminders_sent.
// POST /internal/scheduler/mark-sent
func (h *Handler) MarkReminderSent(c *gin.Context) {
	var req markSentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	req.AssignmentID = strings.TrimSpace(req.AssignmentID)
	req.Key = strings.TrimSpace(req.Key)
	if req.AssignmentID == "" || req.Key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "assignment_id and key are required"})
		return
	}

	var event models.Event
	if err := h.db.WithContext(c.Request.Context()).
		Where("id = ?", req.AssignmentID).
		First(&event).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "assignment not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	if containsReminder(event.RemindersSent, req.Key) {
		c.JSON(http.StatusOK, gin.H{"success": true, "already_sent": true})
		return
	}
	newReminders := event.RemindersSent
	if newReminders != "" {
		newReminders += ","
	}
	newReminders += req.Key
	if err := h.db.WithContext(c.Request.Context()).
		Model(&event).Update("reminders_sent", newReminders).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type briefingCandidate struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	TelegramChat *string `json:"telegram_chat_id" gorm:"column:telegram_chat_id"`
}

// GetBriefingCandidates returns users eligible for the morning briefing.
// GET /internal/scheduler/briefing-candidates?after_id=&limit=
//
// Paginated because this is a full user roster including telegram_chat_id.
// Returning every row in one response made a single call both expensive and a
// large disclosure surface; callers now walk it in pages.
func (h *Handler) GetBriefingCandidates(c *gin.Context) {
	limit := atoiDefault(c.Query("limit"), 200)
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	afterID := strings.TrimSpace(c.Query("after_id"))

	query := h.db.WithContext(c.Request.Context()).
		Table("users").
		Select("id, name, telegram_chat_id").
		Where("telegram_enabled = ? AND morning_briefing = ? AND telegram_chat_id IS NOT NULL", true, true)
	if afterID != "" {
		// Keyset pagination on the primary key: stable regardless of writes,
		// unlike OFFSET.
		query = query.Where("id > ?", afterID)
	}

	var rows []briefingCandidate
	if err := query.Order("id ASC").Limit(limit).Scan(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	if rows == nil {
		rows = []briefingCandidate{}
	}

	// Audit each call: this endpoint hands out chat ids in bulk.
	log.Printf("[botservice] briefing-candidates after_id=%q limit=%d returned=%d", afterID, limit, len(rows))

	nextAfter := ""
	if len(rows) == limit {
		nextAfter = rows[len(rows)-1].ID
	}
	c.JSON(http.StatusOK, gin.H{
		"users":      rows,
		"next_after": nextAfter,
	})
}

func containsReminder(reminders, key string) bool {
	if reminders == "" {
		return false
	}
	for _, p := range strings.Split(reminders, ",") {
		if strings.TrimSpace(p) == key {
			return true
		}
	}
	return false
}

// atoiDefault parses a non-negative integer, or returns def.
func atoiDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return def
	}
	return n
}
