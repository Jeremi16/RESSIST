package calendar

import "time"

// ============================================================================
// Calendar Types (copied from handlers/types.go, calendar-related only)
// ============================================================================

type calendarEventPreview struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	FullTitle       string     `json:"full_title"`
	Course          string     `json:"course"`
	OriginalCourse  string     `json:"original_course"`
	CourseID        *string    `json:"course_id,omitempty"`
	ClassCode       *string    `json:"class_code,omitempty"`
	Description     *string    `json:"description,omitempty"`
	URL             *string    `json:"url,omitempty"`
	Deadline        string     `json:"deadline"`
	TimeRemaining   string     `json:"timeRemaining"`
	DeadlineDate    time.Time  `json:"deadlineDate"`
	Source          string     `json:"source"`
	Completed       bool       `json:"completed"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	Status          string     `json:"status"`
	StatusUpdatedAt *time.Time `json:"status_updated_at,omitempty"`
}

type calendarSourceInfo struct {
	Provider string `json:"provider"`
	Count    int    `json:"count"`
	Success  bool   `json:"success"`
	// Observability for Classroom partial/skip (omitempty keeps old clients working).
	Error             string   `json:"error,omitempty"`
	FailedCourses     []string `json:"failed_courses,omitempty"`
	Partial           bool     `json:"partial,omitempty"`
	TotalCourseWork   int      `json:"total_course_work,omitempty"`
	SkippedNoDeadline int      `json:"skipped_no_deadline,omitempty"`
	SkippedPast       int      `json:"skipped_past_deadline,omitempty"`
	SkippedFarFuture  int      `json:"skipped_far_future,omitempty"`
}

type calendarTestRequest struct {
	MoodleCalendarURL string `json:"moodle_calendar_url"`
	TestMoodle        bool   `json:"test_moodle"`
	TestGoogle        bool   `json:"test_google"`
}

type newAssignmentInfo struct {
	Title    string    `json:"title"`
	Course   string    `json:"course"`
	Deadline time.Time `json:"deadline"`
	Source   string    `json:"source"`
}
