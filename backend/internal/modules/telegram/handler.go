package telegram

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/classcode"
	"github.com/jeremi16/ressist-api/internal/pkg/coursealias"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"gorm.io/gorm"
)

// Handler handles telegram HTTP requests.
type Handler struct {
	db  *gorm.DB
	bot *Bot
}

// NewHandler creates a new telegram Handler.
func NewHandler(db *gorm.DB, telegramBot *Bot) *Handler {
	return &Handler{db: db, bot: telegramBot}
}

// SendTestReminder sends a reminder for the user's next task. When there is no
// task, or every task is hidden by the user's own filters, a dummy is sent so
// the connection can still be checked.
func (h *Handler) SendTestReminder(c *gin.Context) {
	user, chatID, ok := h.recipient(c)
	if !ok {
		return
	}

	now := time.Now()
	var upcoming []models.Event
	if err := h.pending(c, user.ID).
		Where("deadline > ?", now).
		Order("deadline asc").Limit(maxBriefingAssignments).
		Find(&upcoming).Error; err != nil {
		log.Printf("[telegram] test reminder query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}

	message := buildReminderMessage("Tugas Contoh (DUMMY)", "Kelas Contoh", now.Add(24*time.Hour), now)
	response := gin.H{"success": true, "message": "Test reminder sent successfully (dummy)"}
	if visible := filterFor(user, upcoming); len(visible) > 0 {
		next := visible[0]
		course := coursealias.Apply(text.Dereference(next.Course, "N/A"), coursealias.Parse(user.CourseAliases))
		message = buildReminderMessage(next.Title, course, next.Deadline, now)
		response["message"] = "Test reminder sent successfully"
	} else if len(upcoming) > 0 {
		response["message"] = "Tugas asli ter-filter, dummy reminder dikirim. Cek Telegram."
		response["filtered"] = true
		response["reason"] = "semua tugas disembunyikan oleh filter mata kuliah/kelas"
	}

	if err := h.bot.SendMessage(chatID, message); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send notification", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, response)
}

// SendMorningBriefing sends a morning briefing to the authenticated user.
func (h *Handler) SendMorningBriefing(c *gin.Context) {
	user, chatID, ok := h.recipient(c)
	if !ok {
		return
	}

	now := time.Now().In(wib)
	endOfNextDay := time.Date(now.Year(), now.Month(), now.Day()+1, 23, 59, 59, 0, wib)
	var events []models.Event
	if err := h.pending(c, user.ID).
		Where("deadline BETWEEN ? AND ?", now, endOfNextDay).
		Order("deadline asc").Limit(maxBriefingAssignments + 1).
		Find(&events).Error; err != nil {
		// Without this check a failed query was announced as "all done".
		log.Printf("[telegram] briefing query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}
	more := len(events) > maxBriefingAssignments
	if more {
		events = events[:maxBriefingAssignments]
	}

	message := buildMorningBriefingMessage(user.Name, filterFor(user, events), coursealias.Parse(user.CourseAliases), more, now)
	if err := h.bot.SendMessage(chatID, message); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send morning briefing", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Morning briefing sent successfully"})
}

// recipient resolves the caller and their chat, or writes the error response.
func (h *Handler) recipient(c *gin.Context) (*models.User, int64, bool) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return nil, 0, false
	}
	if h.bot == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Telegram bot is not configured on the server"})
		return nil, 0, false
	}
	var user models.User
	err := h.db.WithContext(c.Request.Context()).
		Where("id = ? AND telegram_enabled = ? AND telegram_chat_id IS NOT NULL", userID, true).
		First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "telegram not connected or not enabled"})
		return nil, 0, false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return nil, 0, false
	}
	chatID, err := strconv.ParseInt(*user.TelegramChatID, 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "telegram chat id is invalid, please reconnect"})
		return nil, 0, false
	}
	return &user, chatID, true
}

func (h *Handler) pending(c *gin.Context, userID string) *gorm.DB {
	return h.db.WithContext(c.Request.Context()).
		Where("user_id = ? AND (status = ? OR status IS NULL OR status = '') AND (completed IS NULL OR completed = ?)", userID, "pending", false)
}

func filterFor(user *models.User, events []models.Event) []models.Event {
	return classcode.FilterWithCourseClass(events, user.MutedCourses, user.ClassCode, user.CourseKeywordFilters, user.CourseClassFilters)
}
