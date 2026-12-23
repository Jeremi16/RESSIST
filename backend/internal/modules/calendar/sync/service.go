package sync

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/coursealias"
	"github.com/jeremi16/ressist-api/internal/pkg/synckey"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AssignmentRecord represents a single assignment from an LMS provider.
type AssignmentRecord struct {
	Title       string
	Course      string
	ClassCode   *string
	Description *string
	URL         *string
	Deadline    time.Time
	ExternalID  string
	Source      string
	IsCompleted bool
	// CompletionUnknown means the provider could not report completion; the
	// stored state is kept instead of being overwritten with "not completed".
	CompletionUnknown bool
}

// NewAssignmentInfo represents a newly created assignment returned to the client.
type NewAssignmentInfo struct {
	Title    string    `json:"title"`
	Course   string    `json:"course"`
	Deadline time.Time `json:"deadline"`
	Source   string    `json:"source"`
}

// FetchStats carries observability counters for a provider fetch, so callers
// can tell the user why tasks were skipped instead of silently returning empty.
type FetchStats struct {
	TotalCourses      int      `json:"total_courses"`
	SucceededCourses  int      `json:"succeeded_courses"`
	FailedCourses     int      `json:"failed_courses"`
	FailedCourseIDs   []string `json:"failed_course_ids,omitempty"`
	TotalCourseWork   int      `json:"total_course_work"`
	Kept              int      `json:"kept"`
	SkippedNoDeadline int      `json:"skipped_no_deadline"`
	SkippedPast       int      `json:"skipped_past_deadline"`
	SkippedFarFuture  int      `json:"skipped_far_future"`
}

// PartialFetchError is returned when a provider fetch partially succeeded:
// some courses succeeded (Assignments non-empty) while others failed.
// Callers MUST persist Assignments with stale-marking disabled to avoid
// incorrectly completing tasks from the failed courses.
type PartialFetchError struct {
	Assignments   []AssignmentRecord
	FailedCourses []string
	Stats         *FetchStats
	Err           error
}

func (e *PartialFetchError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "partial fetch: some courses failed"
}

func (e *PartialFetchError) Unwrap() error { return e.Err }

// ErrUserGone is returned when the account was deleted during its sync.
var ErrUserGone = errors.New("user no longer exists")

// Outcome sums up a sync of all providers of one user.
type Outcome struct {
	TotalEvents int
	Created     []NewAssignmentInfo
	Succeeded   int
}

// SyncService handles assignment synchronization logic.
type SyncService struct {
	db *gorm.DB
}

// NewSyncService creates a new SyncService.
func NewSyncService(db *gorm.DB) *SyncService {
	return &SyncService{db: db}
}

// PersistAssignments saves assignments to database, returns newly created assignments.
func (s *SyncService) PersistAssignments(
	ctx context.Context,
	userID string,
	provider string,
	assignments []AssignmentRecord,
	courseAliasesJSON string,
) ([]NewAssignmentInfo, error) {
	return s.persist(ctx, userID, provider, assignments, courseAliasesJSON, false)
}

// PersistAssignmentsWithoutStale upserts assignments but skips stale-marking.
// Use this for partial fetches (some courses failed) to avoid incorrectly
// completing tasks from courses that were not fetched.
func (s *SyncService) PersistAssignmentsWithoutStale(
	ctx context.Context,
	userID string,
	provider string,
	assignments []AssignmentRecord,
	courseAliasesJSON string,
) ([]NewAssignmentInfo, error) {
	return s.persist(ctx, userID, provider, assignments, courseAliasesJSON, true)
}

func (s *SyncService) persist(
	ctx context.Context,
	userID string,
	provider string,
	assignments []AssignmentRecord,
	courseAliasesJSON string,
	skipStale bool,
) ([]NewAssignmentInfo, error) {
	now := time.Now().UTC()
	assignmentsByKey := buildAssignmentsByKey(assignments, provider)
	keys := getAssignmentKeys(assignmentsByKey)
	aliases := coursealias.Parse(courseAliasesJSON)
	newAssignments := make([]NewAssignmentInfo, 0)

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Blocks deletion of the account until this commits. Without it a sync
		// running at that moment would leave events without an owner.
		var owner []string
		if err := tx.Model(&models.User{}).Clauses(clause.Locking{Strength: "KEY SHARE"}).
			Where("id = ?", userID).Pluck("id", &owner).Error; err != nil {
			return err
		}
		if len(owner) == 0 {
			return ErrUserGone
		}

		for _, key := range keys {
			assignment := assignmentsByKey[key]
			originalCourse := assignment.Course
			if originalCourse == "" {
				originalCourse = "Unknown Course"
			}

			// Find or create course for global dictionary.
			// FirstOrCreate does SELECT-then-INSERT, so two concurrent syncs
			// for different users both miss and both INSERT, and the loser
			// gets a unique-violation that aborts the whole transaction.
			// Resolve with an ON CONFLICT DO NOTHING insert plus a re-read.
			var course models.Course
			courseErr := tx.Where("name = ?", originalCourse).First(&course).Error
			if errors.Is(courseErr, gorm.ErrRecordNotFound) {
				candidate := models.Course{Name: originalCourse}
				res := tx.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "name"}},
					DoNothing: true,
				}).Create(&candidate)
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected > 0 {
					course = candidate
				} else if err := tx.Where("name = ?", originalCourse).First(&course).Error; err != nil {
					return err
				}
			} else if courseErr != nil {
				return courseErr
			}
			courseIDValue := text.NullableStringPointer(course.ID)

			// Store the provider's name. Mute, class and keyword preferences are
			// keyed by it, so storing the alias here silently disabled them.
			// Aliases are applied when a response is built.
			courseValue := text.NullableStringPointer(assignment.Course)
			sourceIDValue := text.NullableStringPointer(assignment.ExternalID)

			var existing models.Event
			err := tx.Where("user_id = ? AND sync_key = ?", userID, key).First(&existing).Error
			if err != nil {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				// Already over before we first saw it: not a new task.
				if !assignment.Deadline.After(now) {
					continue
				}
				if err := s.createAssignment(tx, assignment, userID, provider, key, courseValue, sourceIDValue, courseIDValue); err != nil {
					return err
				}
				newAssignments = append(newAssignments, NewAssignmentInfo{
					Title:    assignment.Title,
					Course:   text.DefaultString(coursealias.Apply(assignment.Course, aliases), "Unknown Course"),
					Deadline: assignment.Deadline.UTC(),
					Source:   provider,
				})
				continue
			}

			changes := diffAssignment(&existing, assignment, provider, courseValue, sourceIDValue, courseIDValue, now)
			if len(changes) == 0 {
				continue
			}
			if err := tx.Model(&models.Event{}).Where("id = ?", existing.ID).Updates(changes).Error; err != nil {
				return err
			}
		}

		if skipStale {
			return nil
		}

		if provider == "moodle" {
			return s.markStaleAsMissed(tx, userID, provider, keys, now)
		}
		// Gone after the deadline without a submission on record is a missed
		// task. Gone before the deadline means the teacher withdrew it.
		if err := s.markStaleAsMissed(tx.Where("deadline <= ?", now), userID, provider, keys, now); err != nil {
			return err
		}
		return s.markStaleAsCompleted(tx, userID, provider, keys, now)
	})

	if err != nil {
		return nil, err
	}
	return newAssignments, nil
}

// buildAssignmentsByKey creates a map of assignments by their sync key.
func buildAssignmentsByKey(assignments []AssignmentRecord, provider string) map[string]AssignmentRecord {
	result := make(map[string]AssignmentRecord, len(assignments))
	for _, assignment := range assignments {
		key := synckey.Build(provider, assignment.ExternalID, assignment.Course, assignment.Title)
		result[key] = assignment
	}
	return result
}

// getAssignmentKeys returns all keys, ordered by course. Two users syncing the
// same new courses in different orders would otherwise wait on each other's
// uncommitted course rows and deadlock.
func getAssignmentKeys(assignments map[string]AssignmentRecord) []string {
	keys := make([]string, 0, len(assignments))
	for key := range assignments {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := assignments[keys[i]].Course, assignments[keys[j]].Course
		if a != b {
			return a < b
		}
		return keys[i] < keys[j]
	})
	return keys
}

// createAssignment inserts a new assignment into the database.
func (s *SyncService) createAssignment(
	tx *gorm.DB,
	assignment AssignmentRecord,
	userID, provider, key string,
	courseValue, sourceIDValue, courseIDValue *string,
) error {
	completed := assignment.IsCompleted
	var completedAt *time.Time
	status := "pending"
	var statusUpdatedAt *time.Time
	if completed {
		t := time.Now().UTC()
		completedAt = &t
		statusUpdatedAt = &t
		status = "completed"
	}
	event := models.Event{
		ID:              uuid.NewString(),
		UserID:          userID,
		Title:           assignment.Title,
		Course:          courseValue,
		CourseID:        courseIDValue,
		ClassCode:       assignment.ClassCode,
		Description:     assignment.Description,
		URL:             assignment.URL,
		Deadline:        assignment.Deadline.UTC(),
		Source:          provider,
		SourceID:        sourceIDValue,
		SyncKey:         key,
		Completed:       completed,
		CompletedAt:     completedAt,
		Status:          status,
		StatusUpdatedAt: statusUpdatedAt,
		Reminder24HSent: false,
		RemindersSent:   "[]",
	}
	return tx.Create(&event).Error
}

// diffAssignment returns the columns to change so that existing matches the
// provider's record; an empty map means nothing changed.
func diffAssignment(
	existing *models.Event,
	assignment AssignmentRecord,
	provider string,
	courseValue, sourceIDValue, courseIDValue *string,
	now time.Time,
) map[string]interface{} {
	changes := make(map[string]interface{})
	if existing.Title != assignment.Title {
		changes["title"] = assignment.Title
	}
	for column, pair := range map[string][2]*string{
		"course":      {existing.Course, courseValue},
		"course_id":   {existing.CourseID, courseIDValue},
		"class_code":  {existing.ClassCode, assignment.ClassCode},
		"description": {existing.Description, assignment.Description},
		"url":         {existing.URL, assignment.URL},
		"source_id":   {existing.SourceID, sourceIDValue},
	} {
		if !stringsEqual(pair[0], pair[1]) {
			changes[column] = pair[1]
		}
	}
	if !existing.Deadline.Truncate(time.Second).Equal(assignment.Deadline.Truncate(time.Second)) {
		changes["deadline"] = assignment.Deadline.UTC()
		// Reminders already sent were for the old deadline.
		changes["reminders_sent"] = "[]"
		changes["reminder_24h_sent"] = false
	}

	current := existing.Status
	if current == "" {
		current = statusPending
		if existing.Completed {
			current = statusCompleted
		}
	}
	next := nextStatus(current, assignment, provider, now)
	if next != current || existing.Completed != (next == statusCompleted) {
		// completed_at is only touched on a real transition: rewriting it on
		// every edit made tasks handed in on time look late.
		changes["status"] = next
		changes["status_updated_at"] = now
		changes["completed"] = next == statusCompleted
		if next == statusCompleted {
			changes["completed_at"] = now
		} else {
			changes["completed_at"] = nil
		}
	}
	return changes
}

const (
	statusPending   = "pending"
	statusCompleted = "completed"
	statusMissed    = "missed"
)

// nextStatus applies the per-provider completion rules.
//
// Moodle's calendar says nothing about completion, so the user's own mark is
// never reverted and a missed task that reappears is pending again. Classroom
// is the source of truth in both directions.
func nextStatus(current string, assignment AssignmentRecord, provider string, now time.Time) string {
	open := statusPending
	if !assignment.Deadline.After(now) {
		open = statusMissed
	}
	switch {
	case assignment.IsCompleted && !assignment.CompletionUnknown:
		return statusCompleted
	case current == statusCompleted && (provider == "moodle" || assignment.CompletionUnknown):
		return statusCompleted
	case assignment.CompletionUnknown && open == statusMissed:
		return current
	}
	return open
}

// markStaleAsCompleted marks assignments that no longer exist in source as completed (for Classroom).
func (s *SyncService) markStaleAsCompleted(
	tx *gorm.DB,
	userID, provider string,
	keys []string,
	now time.Time,
) error {
	// Empty keys means the upstream fetch returned nothing (or failed
	// partially). Treating that as "everything is stale" would mark every
	// pending assignment completed. Skipping is the safe interpretation:
	// absence of data is not evidence of absence.
	if len(keys) == 0 {
		return nil
	}
	query := tx.Model(&models.Event{}).
		Where("user_id = ? AND source = ?", userID, provider).
		Where("(status = ? OR status IS NULL OR status = '') AND (completed IS NULL OR completed = ?)", "pending", false).
		Where("sync_key NOT IN ?", keys)
	return query.Updates(map[string]interface{}{
		"completed":         true,
		"completed_at":      now,
		"status":            "completed",
		"status_updated_at": now,
		"updated_at":        now,
	}).Error
}

// markStaleAsMissed marks pending Moodle assignments that disappeared from ICS as missed (terlewat).
func (s *SyncService) markStaleAsMissed(
	tx *gorm.DB,
	userID, provider string,
	keys []string,
	now time.Time,
) error {
	// See markStaleAsCompleted: empty keys must never mean "mark everything
	// missed". A transient upstream failure would otherwise wipe the whole
	// pending list for this user.
	if len(keys) == 0 {
		return nil
	}
	query := tx.Model(&models.Event{}).
		Where("user_id = ? AND source = ?", userID, provider).
		Where("(status = ? OR status IS NULL OR status = '') AND (completed IS NULL OR completed = ?)", "pending", false).
		Where("sync_key NOT IN ?", keys)
	return query.Updates(map[string]interface{}{
		"status":            "missed",
		"status_updated_at": now,
		"updated_at":        now,
	}).Error
}

// stringsEqual compares two string pointers for equality.
func stringsEqual(a, b *string) bool {
	aval := ""
	bval := ""
	if a != nil {
		aval = *a
	}
	if b != nil {
		bval = *b
	}
	return aval == bval
}
