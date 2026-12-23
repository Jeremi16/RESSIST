package user

import (
	crand "crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/classcode"
	"github.com/jeremi16/ressist-api/internal/pkg/coursealias"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"github.com/jeremi16/ressist-api/internal/pkg/urlutil"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Handler handles user HTTP requests.
type Handler struct {
	db                  *gorm.DB
	telegramBotUsername string
	http                *http.Client
}

// NewHandler creates a new user Handler.
func NewHandler(db *gorm.DB) *Handler {
	return NewHandlerWithConfig(db, "")
}

// NewHandlerWithConfig creates a new user Handler with injected config.
func NewHandlerWithConfig(db *gorm.DB, telegramBotUsername string) *Handler {
	username := strings.TrimSpace(telegramBotUsername)
	if username == "" {
		username = "ressist_bot"
	}
	return &Handler{db: db, telegramBotUsername: username, http: &http.Client{Timeout: googleRevokeTimeout}}
}

// GetCurrentUser returns the current authenticated user's profile.
func (h *Handler) GetCurrentUser(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	user, err := h.findUserByID(c, userID)
	if err != nil {
		h.handleUserError(c, err)
		return
	}

	response := h.buildUserResponse(user)
	if !middleware.HasFullAccess(c) {
		// The URL contains an authtoken for the user's Moodle calendar.
		response.MoodleCalendarURL = nil
	}
	c.JSON(http.StatusOK, response)
}

// UpdateCurrentUser updates the current user's settings.
func (h *Handler) UpdateCurrentUser(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req userUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	user, err := h.findUserByID(c, userID)
	if err != nil {
		h.handleUserError(c, err)
		return
	}

	if err := h.validateUpdateRequest(c, user, &req); err != nil {
		return
	}

	updateData, err := h.buildUpdateData(&req)
	if err != nil {
		log.Printf("[user] encrypt settings failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update user"})
		return
	}
	if len(updateData) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no fields to update"})
		return
	}

	if err := h.db.WithContext(c.Request.Context()).
		Model(&models.User{}).
		Where("id = ?", userID).
		Updates(updateData).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update user"})
		return
	}

	updatedUser, err := h.findUserByID(c, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch updated user"})
		return
	}

	c.JSON(http.StatusOK, h.buildUserResponse(updatedUser))
}

// DisconnectGoogleClassroom disconnects Google Classroom integration.
func (h *Handler) DisconnectGoogleClassroom(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var user models.User
	if err := h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
			"google_access_token":      nil,
			"google_refresh_token":     nil,
			"google_token_expiry":      nil,
			"google_classroom_enabled": false,
			"lms_last_synced_at":       nil,

			"google_classroom_last_synced_at": nil,
			"google_sync_error":               "",
			"google_sync_failed_at":           nil,
			"google_sync_failures":            0,
		}).Error; err != nil {
			return err
		}

		return tx.Where("user_id = ? AND source = ?", userID, "google_classroom").Delete(&models.Event{}).Error
	}); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			h.handleUserError(c, err)
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to disconnect google classroom"})
		return
	}
	h.revokeGoogle(c.Request.Context(), &user)

	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GetCourseAliases returns all course aliases for the current user.
func (h *Handler) GetCourseAliases(c *gin.Context) {
	user, err := h.getCurrentUser(c)
	if err != nil {
		return
	}

	c.JSON(http.StatusOK, courseAliasResponse{
		Aliases: coursealias.Parse(user.CourseAliases),
	})
}

// AddCourseAlias adds or updates a course alias.
func (h *Handler) AddCourseAlias(c *gin.Context) {
	var req courseAliasRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// binding:"required" accepts a string of spaces.
	original, alias := strings.TrimSpace(req.OriginalName), strings.TrimSpace(req.Alias)
	if original == "" || alias == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "original_name and alias are required"})
		return
	}

	if utf8.RuneCountInString(original) > maxNameRunes || utf8.RuneCountInString(alias) > maxNameRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "original_name or alias is too long"})
		return
	}

	h.editCourseAliases(c, func(aliases map[string]string) error {
		if _, known := aliases[original]; !known && len(aliases) >= maxPreferenceItems {
			return errTooManyAliases
		}
		aliases[original] = alias
		return nil
	})
}

// DeleteCourseAlias removes a course alias.
func (h *Handler) DeleteCourseAlias(c *gin.Context) {
	var req courseAliasDeleteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	h.editCourseAliases(c, func(aliases map[string]string) error {
		delete(aliases, strings.TrimSpace(req.OriginalName))
		return nil
	})
}

// GenerateTelegramVerifyCode generates a new verification code for Telegram.
func (h *Handler) GenerateTelegramVerifyCode(c *gin.Context) {
	user, err := h.getCurrentUser(c)
	if err != nil {
		return
	}

	code, err := generateAlphanumericCode(verifyCodeLength)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate code"})
		return
	}
	expiresAt := time.Now().Add(10 * time.Minute)

	// A new code clears any lockout so a user who fumbled earlier is not stuck.
	if err := h.db.WithContext(c.Request.Context()).Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
		"telegram_verify_code":    code,
		"telegram_verify_expires": expiresAt,
	}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate code"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":       code,
		"expires_at": expiresAt.Format(time.RFC3339),
	})
}

// Helper methods

func (h *Handler) findUserByID(c *gin.Context, userID string) (*models.User, error) {
	var user models.User
	err := h.db.WithContext(c.Request.Context()).Where("id = ?", userID).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (h *Handler) getCurrentUser(c *gin.Context) (*models.User, error) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return nil, errors.New("unauthorized")
	}

	user, err := h.findUserByID(c, userID)
	if err != nil {
		h.handleUserError(c, err)
		return nil, err
	}

	return user, nil
}

func (h *Handler) handleUserError(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	log.Printf("[user] fetch user failed: %v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch user"})
}

func (h *Handler) validateUpdateRequest(c *gin.Context, user *models.User, req *userUpdateRequest) error {
	if req.MoodleCalendarURL != nil && (req.MoodleEnabled == nil || *req.MoodleEnabled != false) {
		calendarURL := strings.TrimSpace(*req.MoodleCalendarURL)
		if calendarURL != "" {
			// Shape check first so the user gets the friendlier message,
			// then the scheme/userinfo check that actually gates the fetch.
			if !urlutil.IsLikelyMoodleCalendarURL(calendarURL) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid moodle calendar url"})
				return errors.New("invalid moodle calendar url")
			}
			if _, err := urlutil.ValidateOutboundHTTPURL(calendarURL, true); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid moodle calendar url"})
				return err
			}
		}
	}

	if req.GoogleClassroomEnabled != nil && *req.GoogleClassroomEnabled {
		if user.GoogleAccessToken == nil || text.Dereference(user.GoogleAccessToken, "") == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "please connect google classroom first before enabling it"})
			return errors.New("google classroom not connected")
		}
	}

	if req.WhatsAppNumber != nil {
		trimmed := strings.TrimSpace(*req.WhatsAppNumber)
		if trimmed != "" && (len(text.OnlyDigits(trimmed)) < 10 || len(trimmed) > maxWhatsAppLength) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid whatsapp number"})
			return errors.New("invalid whatsapp number")
		}
	}

	if err := validatePreferences(req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return err
	}

	return nil
}

func (h *Handler) buildUpdateData(req *userUpdateRequest) (map[string]interface{}, error) {
	updateData := make(map[string]interface{})
	nullableString := func(value *string) interface{} {
		if value == nil {
			return nil
		}
		trimmed := strings.TrimSpace(*value)
		if trimmed == "" {
			return nil
		}
		return trimmed
	}

	if req.WhatsAppEnabled != nil {
		updateData["whatsapp_enabled"] = *req.WhatsAppEnabled
	}
	if req.TelegramEnabled != nil {
		updateData["telegram_enabled"] = *req.TelegramEnabled
	}
	if req.MoodleEnabled != nil {
		updateData["moodle_enabled"] = *req.MoodleEnabled
	}
	if req.GoogleClassroomEnabled != nil {
		updateData["google_classroom_enabled"] = *req.GoogleClassroomEnabled
	}
	if req.MorningBriefing != nil {
		updateData["morning_briefing"] = *req.MorningBriefing
	}

	if req.WhatsAppNumber != nil {
		updateData["whatsapp_number"] = nullableString(req.WhatsAppNumber)
	}
	// telegram_chat_id is deliberately NOT writable here. It is the binding
	// between a Telegram account and this user, and accepting it from the
	// client let anyone point their row at somebody else's chat (or claim a
	// chat id they do not control). The only legitimate writer is
	// POST /internal/telegram/verify, which proves control of the chat by
	// presenting a single-use code generated in-app.
	if req.MoodleCalendarURL != nil {
		sealed, err := secretbox.Seal(strings.TrimSpace(*req.MoodleCalendarURL))
		if err != nil {
			return nil, err
		}
		updateData["moodle_calendar_url"] = nullableString(&sealed)
	}
	if req.ClassCode != nil {
		updateData["class_code"] = nullableString(req.ClassCode)
	}

	if req.ReminderHours != nil {
		updateData["reminder_hours"] = strings.TrimSpace(*req.ReminderHours)
	}
	if req.MutedCourses != nil {
		updateData["muted_courses"] = strings.TrimSpace(*req.MutedCourses)
	}
	if req.CourseAliases != nil {
		updateData["course_aliases"] = strings.TrimSpace(*req.CourseAliases)
	}
	if req.AvailableClassCodes != nil {
		updateData["available_class_codes"] = strings.TrimSpace(*req.AvailableClassCodes)
	}
	if req.CourseClassFilters != nil {
		updateData["course_class_filters"] = strings.TrimSpace(*req.CourseClassFilters)
	}

	if req.MoodleEnabled != nil || req.MoodleCalendarURL != nil || req.GoogleClassroomEnabled != nil {
		updateData["lms_last_synced_at"] = nil
	}
	// The daily sync looks at the per-provider timestamps. Without this a new
	// calendar URL waited until the old one's sync had aged out.
	if req.MoodleEnabled != nil || req.MoodleCalendarURL != nil {
		updateData["moodle_last_synced_at"] = nil
		updateData["moodle_sync_error"] = ""
		updateData["moodle_sync_failed_at"] = nil
		updateData["moodle_sync_failures"] = 0
	}
	if req.GoogleClassroomEnabled != nil {
		updateData["google_classroom_last_synced_at"] = nil
		updateData["google_sync_error"] = ""
		updateData["google_sync_failed_at"] = nil
		updateData["google_sync_failures"] = 0
	}

	return updateData, nil
}

var errTooManyAliases = errors.New("too many course aliases")

// editCourseAliases changes the alias map under a row lock, so two edits at
// the same time cannot overwrite each other, and writes the response.
func (h *Handler) editCourseAliases(c *gin.Context, edit func(map[string]string) error) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	var aliases map[string]string
	err := h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "course_aliases").Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}
		aliases = coursealias.Parse(user.CourseAliases)
		if err := edit(aliases); err != nil {
			return err
		}
		return tx.Model(&models.User{}).Where("id = ?", userID).Update("course_aliases", coursealias.ToJSON(aliases)).Error
	})
	if errors.Is(err, errTooManyAliases) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		h.handleUserError(c, err)
		return
	}
	c.JSON(http.StatusOK, courseAliasResponse{Aliases: aliases})
}

func (h *Handler) buildUserResponse(user *models.User) userResponse {
	telegramBotUsername := h.telegramBotUsername
	if strings.TrimSpace(telegramBotUsername) == "" {
		telegramBotUsername = "ressist_bot"
	}

	return userResponse{
		ID:                          user.ID,
		Email:                       user.Email,
		Name:                        text.DefaultString(user.Name, ""),
		AvatarURL:                   text.DefaultString(user.AvatarURL, ""),
		WhatsAppNumber:              user.WhatsAppNumber,
		WhatsAppEnabled:             user.WhatsAppEnabled,
		TelegramChatID:              user.TelegramChatID,
		TelegramEnabled:             user.TelegramEnabled,
		MoodleEnabled:               user.MoodleEnabled,
		MoodleCalendarURL:           user.MoodleCalendarURL,
		GoogleClassroomEnabled:      user.GoogleClassroomEnabled,
		GoogleConnected:             user.GoogleAccessToken != nil && text.Dereference(user.GoogleAccessToken, "") != "",
		TelegramBotUsername:         telegramBotUsername,
		ReminderHours:               text.DefaultString(user.ReminderHours, "[24,12,6,1]"),
		MorningBriefing:             user.MorningBriefing,
		MutedCourses:                text.DefaultString(user.MutedCourses, "[]"),
		CourseAliases:               coursealias.Parse(user.CourseAliases),
		CourseClassFilters:          classcode.ParseCourseClassFilters(user.CourseClassFilters),
		ClassCode:                   user.ClassCode,
		AvailableClassCodes:         classcode.ParseArray(user.AvailableClassCodes),
		LMSLastSyncedAt:             user.LMSLastSyncedAt,
		MoodleLastSyncedAt:          user.MoodleLastSyncedAt,
		GoogleClassroomLastSyncedAt: user.GoogleLastSyncedAt,
		MoodleSyncError:             user.MoodleSyncError,
		GoogleSyncError:             user.GoogleSyncError,
		CreatedAt:                   user.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
	}
}

// verifyCodeAlphabet omits characters that are easy to confuse when read aloud
// or retyped (I, O, 0, 1). 32 symbols = 5 bits per character.
const verifyCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// verifyCodeLength of 8 gives 40 bits of entropy. The previous 6 characters
// (30 bits) was small enough to sweep without a rate limit.
const verifyCodeLength = 8

// generateAlphanumericCode returns a cryptographically random code.
//
// math/rand is not designed to resist an observer who sees part of the output,
// and this value is the sole proof that a caller controls a Telegram chat, so
// it must come from crypto/rand.
func generateAlphanumericCode(length int) (string, error) {
	if length <= 0 {
		length = verifyCodeLength
	}
	max := big.NewInt(int64(len(verifyCodeAlphabet)))
	b := make([]byte, length)
	for i := range b {
		n, err := crand.Int(crand.Reader, max)
		if err != nil {
			return "", fmt.Errorf("crypto/rand: %w", err)
		}
		b[i] = verifyCodeAlphabet[n.Int64()]
	}
	return string(b), nil
}

// ---------------------------------------------------------------------------
// Request / Response Types (mirroring handlers/types.go user section)
// ---------------------------------------------------------------------------

type userUpdateRequest struct {
	WhatsAppNumber  *string `json:"whatsapp_number"`
	WhatsAppEnabled *bool   `json:"whatsapp_enabled"`

	// TelegramChatID is intentionally absent: the binding is only set through
	// the verification flow. The field used to be accepted here and let a
	// client write any chat id to its own row.
	TelegramEnabled        *bool   `json:"telegram_enabled"`
	MoodleEnabled          *bool   `json:"moodle_enabled"`
	MoodleCalendarURL      *string `json:"moodle_calendar_url"`
	GoogleClassroomEnabled *bool   `json:"google_classroom_enabled"`
	ReminderHours          *string `json:"reminder_hours"`
	MorningBriefing        *bool   `json:"morning_briefing"`
	MutedCourses           *string `json:"muted_courses"`
	CourseAliases          *string `json:"course_aliases"`
	CourseClassFilters     *string `json:"course_class_filters"`
	ClassCode              *string `json:"class_code"`
	AvailableClassCodes    *string `json:"available_class_codes"`
}

type userResponse struct {
	ID                          string            `json:"id"`
	Email                       string            `json:"email"`
	Name                        string            `json:"name"`
	AvatarURL                   string            `json:"avatar_url"`
	WhatsAppNumber              *string           `json:"whatsapp_number"`
	WhatsAppEnabled             bool              `json:"whatsapp_enabled"`
	TelegramChatID              *string           `json:"telegram_chat_id"`
	TelegramEnabled             bool              `json:"telegram_enabled"`
	MoodleEnabled               bool              `json:"moodle_enabled"`
	MoodleCalendarURL           *string           `json:"moodle_calendar_url"`
	GoogleClassroomEnabled      bool              `json:"google_classroom_enabled"`
	GoogleConnected             bool              `json:"google_connected"`
	TelegramBotUsername         string            `json:"telegram_bot_username"`
	ReminderHours               string            `json:"reminder_hours"`
	MorningBriefing             bool              `json:"morning_briefing"`
	MutedCourses                string            `json:"muted_courses"`
	CourseAliases               map[string]string `json:"course_aliases"`
	CourseClassFilters          map[string]string `json:"course_class_filters"`
	ClassCode                   *string           `json:"class_code"`
	AvailableClassCodes         []string          `json:"available_class_codes"`
	LMSLastSyncedAt             *time.Time        `json:"lms_last_synced_at"`
	MoodleLastSyncedAt          *time.Time        `json:"moodle_last_synced_at"`
	GoogleClassroomLastSyncedAt *time.Time        `json:"google_classroom_last_synced_at"`
	// Why the last sync failed: "", "reauth_required" or "fetch_failed".
	MoodleSyncError string `json:"moodle_sync_error"`
	GoogleSyncError string `json:"google_classroom_sync_error"`
	CreatedAt       string `json:"created_at"`
}

type courseAliasRequest struct {
	OriginalName string `json:"original_name" binding:"required"`
	Alias        string `json:"alias" binding:"required"`
}

type courseAliasDeleteRequest struct {
	OriginalName string `json:"original_name" binding:"required"`
}

type courseAliasResponse struct {
	Aliases map[string]string `json:"aliases"`
}
