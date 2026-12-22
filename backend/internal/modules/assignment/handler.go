package assignment

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/classcode"
	"github.com/jeremi16/ressist-api/internal/pkg/coursealias"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"gorm.io/gorm"
)

// Handler handles assignment HTTP requests.
type Handler struct {
	db *gorm.DB
}

const (
	// maxAssignments caps one page of the assignment list.
	maxAssignments = 500
	// assignmentRetentionDays bounds how far back completed history is read.
	// Pending rows are always included regardless of age.
	assignmentRetentionDays = 90
)

// NewHandler creates a new assignment Handler.
func NewHandler(db *gorm.DB) *Handler {
	return &Handler{db: db}
}

// CompleteAssignmentRequest is the payload for marking assignment complete.
type CompleteAssignmentRequest struct {
	AssignmentID string `json:"assignment_id"`
}

// CompleteAssignmentResponse is the response after completing assignment.
type CompleteAssignmentResponse struct {
	Success     bool      `json:"success"`
	Message     string    `json:"message"`
	CompletedAt time.Time `json:"completed_at"`
}

// CompleteAssignment marks an assignment as completed.
func (h *Handler) CompleteAssignment(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req CompleteAssignmentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	if req.AssignmentID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "assignment_id is required"})
		return
	}

	ctx := c.Request.Context()
	var event models.Event
	err := h.db.WithContext(ctx).
		Select("id", "source", "completed", "completed_at").
		Where("id = ? AND user_id = ?", req.AssignmentID, userID).
		First(&event).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Assignment not found"})
		return
	}
	if err != nil {
		// Continuing here would skip the read-only check below.
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update assignment"})
		return
	}
	// Classroom is the source of truth for its own tasks.
	if event.Source == "google_classroom" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Classroom tasks are read-only, status follows Classroom"})
		return
	}

	now := time.Now()
	if event.Completed && event.CompletedAt != nil {
		// A repeated request (double tap, retry) keeps the first completion
		// time; moving it made on-time tasks count as late.
		now = *event.CompletedAt
	}
	if err := h.db.WithContext(ctx).Model(&event).Updates(map[string]interface{}{
		"completed":         true,
		"completed_at":      now,
		"status":            "completed",
		"status_updated_at": now,
	}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update assignment"})
		return
	}

	c.JSON(http.StatusOK, CompleteAssignmentResponse{
		Success:     true,
		Message:     "Assignment marked as completed",
		CompletedAt: now,
	})
}

// GetAssignments returns filtered assignments for the authenticated user.
func (h *Handler) GetAssignments(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	type declType struct {
		ID              string     `json:"id"`
		Title           string     `json:"title"`
		FullTitle       string     `json:"full_title"`
		Course          *string    `json:"course"`
		OriginalCourse  *string    `json:"original_course"`
		ClassCode       *string    `json:"class_code"`
		Deadline        time.Time  `json:"deadline"`
		Completed       bool       `json:"completed"`
		CompletedAt     *time.Time `json:"completed_at"`
		Status          string     `json:"status"`
		StatusUpdatedAt *time.Time `json:"status_updated_at"`
		Source          string     `json:"source"`
		Description     *string    `json:"description"`
		URL             *string    `json:"url"`
	}
	var assignments []declType

	var user struct {
		ClassCode            *string `gorm:"column:class_code"`
		MutedCourses         string  `gorm:"column:muted_courses"`
		CourseKeywordFilters string  `gorm:"column:course_keyword_filters"`
		CourseClassFilters   string  `gorm:"column:course_class_filters"`
		CourseAliases        string  `gorm:"column:course_aliases"`
	}
	// WithContext so a client disconnect or the request deadline cancels the
	// query instead of letting it run to completion for a gone caller.
	ctx := c.Request.Context()
	if err := h.db.WithContext(ctx).Table("users").Select("class_code, muted_courses, course_keyword_filters, course_class_filters, course_aliases").Where("id = ?", userID).Scan(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch user"})
		return
	}

	// Bound the result set. This used to select the user's entire history with
	// no deadline filter and no LIMIT, materialising every row they had ever
	// accumulated. Old rows add nothing to a "my tasks" view, so they are
	// excluded unless still pending.
	cutoff := time.Now().AddDate(0, 0, -assignmentRetentionDays)
	if err := h.db.WithContext(ctx).Raw(`
		SELECT * FROM (
		SELECT id, title, title as full_title, course, course as original_course, 
		       class_code, deadline, COALESCE(completed, false) as completed, 
		       completed_at, COALESCE(NULLIF(status, ''), CASE WHEN completed THEN 'completed' ELSE 'pending' END) as status, status_updated_at, source, description, url
		FROM events
		WHERE user_id = ?
		  AND (deadline >= ? OR status = 'pending' OR status IS NULL OR status = '')
		-- Keep the newest rows: cutting from the other end dropped upcoming
		-- tasks once a user had more than one page of history.
		ORDER BY deadline DESC
		LIMIT ?
		) AS recent
		ORDER BY deadline ASC, id ASC
	`, userID, cutoff, maxAssignments).Scan(&assignments).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch assignments"})
		return
	}

	// Reuse central Filter logic via temporary models.Event slice to avoid
	// duplication. Carry the row ID through so we can map results back
	// unambiguously: the previous approach re-matched on title+course+code,
	// which mis-pairs whenever two rows share those values.
	events := make([]models.Event, 0, len(assignments))
	for _, a := range assignments {
		events = append(events, models.Event{
			ID:        a.ID,
			Title:     a.Title,
			Course:    a.Course,
			ClassCode: a.ClassCode,
		})
	}
	byID := make(map[string]declType, len(assignments))
	for _, a := range assignments {
		byID[a.ID] = a
	}
	filteredEvents := classcode.FilterWithCourseClass(events, user.MutedCourses, user.ClassCode, user.CourseKeywordFilters, user.CourseClassFilters)
	aliases := coursealias.Parse(user.CourseAliases)
	filtered := make([]declType, 0, len(filteredEvents))
	for _, fe := range filteredEvents {
		if row, ok := byID[fe.ID]; ok {
			row.Course = coursealias.ApplyPtr(row.OriginalCourse, aliases)
			filtered = append(filtered, row)
		}
	}
	assignments = filtered

	c.JSON(http.StatusOK, assignments)
}
