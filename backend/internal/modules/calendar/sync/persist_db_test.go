package sync

import (
	"context"
	"errors"
	"fmt"
	gosync "sync"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"gorm.io/gorm"
)

const classroom = "google_classroom"

func record(id, title, course string, in time.Duration) AssignmentRecord {
	return AssignmentRecord{ExternalID: id, Title: title, Course: course, Deadline: time.Now().Add(in).UTC()}
}

func persist(t *testing.T, db *gorm.DB, userID, provider, aliases string, records ...AssignmentRecord) []NewAssignmentInfo {
	t.Helper()
	created, err := NewSyncService(db).PersistAssignments(context.Background(), userID, provider, records, aliases)
	if err != nil {
		t.Fatalf("persist: %v", err)
	}
	return created
}

func eventByKey(t *testing.T, db *gorm.DB, userID, key string) models.Event {
	t.Helper()
	var e models.Event
	if err := db.Where("user_id = ? AND sync_key = ?", userID, key).First(&e).Error; err != nil {
		t.Fatalf("event %s: %v", key, err)
	}
	return e
}

func TestPersistCreatesOnceAndStoresOriginalCourse(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	r := record("1", "Tugas 1", "Kalkulus", 48*time.Hour)

	created := persist(t, db, user.ID, "moodle", `{"Kalkulus":"Kalk"}`, r)
	if len(created) != 1 || created[0].Course != "Kalk" || created[0].Source != "moodle" {
		t.Fatalf("created = %+v", created)
	}
	e := eventByKey(t, db, user.ID, "moodle:1")
	// Preferences are keyed by the provider's course name, so that is stored.
	if e.Course == nil || *e.Course != "Kalkulus" {
		t.Fatalf("course = %v, want the original name", e.Course)
	}
	if e.Status != "pending" || e.Completed || e.RemindersSent != "[]" || e.CourseID == nil {
		t.Fatalf("event = %+v", e)
	}
	if again := persist(t, db, user.ID, "moodle", "{}", r); len(again) != 0 {
		t.Fatalf("second sync reported new tasks: %+v", again)
	}
}

func TestPersistSkipsTasksFirstSeenAfterTheirDeadline(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	if created := persist(t, db, user.ID, classroom, "{}", record("old", "Lama", "A", -time.Hour)); len(created) != 0 {
		t.Fatalf("created = %+v", created)
	}
	var count int64
	db.Model(&models.Event{}).Count(&count)
	if count != 0 {
		t.Fatalf("%d rows stored", count)
	}
}

func TestDeadlineChangeRearmsReminders(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	r := record("1", "Tugas", "A", 24*time.Hour)
	persist(t, db, user.ID, "moodle", "{}", r)
	db.Model(&models.Event{}).Where("user_id = ?", user.ID).
		Updates(map[string]interface{}{"reminders_sent": "[],24h", "reminder_24h_sent": true})

	persist(t, db, user.ID, "moodle", "{}", r)
	if e := eventByKey(t, db, user.ID, "moodle:1"); e.RemindersSent != "[],24h" {
		t.Fatalf("unchanged deadline must keep sent reminders, got %q", e.RemindersSent)
	}
	r.Deadline = r.Deadline.Add(72 * time.Hour)
	persist(t, db, user.ID, "moodle", "{}", r)
	if e := eventByKey(t, db, user.ID, "moodle:1"); e.RemindersSent != "[]" || e.Reminder24HSent {
		t.Fatalf("extended deadline must be reminded again, got %+v", e)
	}
}

func TestClassroomCompletionLifecycle(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	r := record("1", "Tugas", "A", 24*time.Hour)
	persist(t, db, user.ID, classroom, "{}", r)

	r.IsCompleted = true
	persist(t, db, user.ID, classroom, "{}", r)
	first := eventByKey(t, db, user.ID, classroom+":1")
	if !first.Completed || first.Status != "completed" || first.CompletedAt == nil {
		t.Fatalf("submitted task = %+v", first)
	}

	r.Title = "Tugas (diedit dosen)"
	persist(t, db, user.ID, classroom, "{}", r)
	edited := eventByKey(t, db, user.ID, classroom+":1")
	if edited.Title != r.Title || !edited.CompletedAt.Equal(*first.CompletedAt) {
		t.Fatalf("an edit moved completed_at from %v to %v", first.CompletedAt, edited.CompletedAt)
	}

	// The submissions call failed: the stored state must survive.
	r.IsCompleted, r.CompletionUnknown = false, true
	persist(t, db, user.ID, classroom, "{}", r)
	if e := eventByKey(t, db, user.ID, classroom+":1"); !e.Completed {
		t.Fatal("unknown completion reverted a submitted task")
	}

	r.CompletionUnknown = false
	persist(t, db, user.ID, classroom, "{}", r)
	if e := eventByKey(t, db, user.ID, classroom+":1"); e.Completed || e.CompletedAt != nil || e.Status != "pending" {
		t.Fatalf("reclaimed submission = %+v", e)
	}
}

func TestStaleMarking(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	other := testdb.User(t, db, nil)
	keep, gone, expired := record("keep", "A", "A", 24*time.Hour), record("gone", "B", "A", 24*time.Hour), record("expired", "C", "A", 24*time.Hour)

	for _, tc := range []struct{ provider, gone, expired string }{
		// Withdrawn before the deadline vs never handed in.
		{classroom, "completed", "missed"},
		{"moodle", "missed", "missed"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			persist(t, db, user.ID, tc.provider, "{}", keep, gone, expired)
			persist(t, db, other.ID, tc.provider, "{}", gone)
			db.Model(&models.Event{}).Where("user_id = ? AND sync_key = ?", user.ID, tc.provider+":expired").
				Update("deadline", time.Now().Add(-time.Hour))

			// An empty fetch is not evidence that everything is gone.
			persist(t, db, user.ID, tc.provider, "{}")
			if e := eventByKey(t, db, user.ID, tc.provider+":gone"); e.Status != "pending" {
				t.Fatalf("empty fetch changed status to %s", e.Status)
			}
			if _, err := NewSyncService(db).PersistAssignmentsWithoutStale(context.Background(), user.ID, tc.provider, []AssignmentRecord{keep}, "{}"); err != nil {
				t.Fatal(err)
			}
			if e := eventByKey(t, db, user.ID, tc.provider+":gone"); e.Status != "pending" {
				t.Fatalf("partial fetch changed status to %s", e.Status)
			}

			persist(t, db, user.ID, tc.provider, "{}", keep)
			for key, want := range map[string]string{"keep": "pending", "gone": tc.gone, "expired": tc.expired} {
				e := eventByKey(t, db, user.ID, tc.provider+":"+key)
				if e.Status != want || e.Completed != (want == "completed") {
					t.Errorf("%s = %s (completed=%v), want %s", key, e.Status, e.Completed, want)
				}
			}
			if e := eventByKey(t, db, other.ID, tc.provider+":gone"); e.Status != "pending" {
				t.Errorf("another user's task changed to %s", e.Status)
			}
		})
	}
}

func TestMoodleKeepsUserCompletionAndResurrectsMissed(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	a, b := record("a", "A", "X", 24*time.Hour), record("b", "B", "X", 24*time.Hour)
	persist(t, db, user.ID, "moodle", "{}", a, b)
	db.Model(&models.Event{}).Where("sync_key = ?", "moodle:a").Updates(map[string]interface{}{"completed": true, "status": "completed"})
	persist(t, db, user.ID, "moodle", "{}", a) // b disappears

	a.Title = "A2"
	persist(t, db, user.ID, "moodle", "{}", a, b)
	if e := eventByKey(t, db, user.ID, "moodle:a"); !e.Completed || e.Title != "A2" {
		t.Fatalf("a = %+v", e)
	}
	if e := eventByKey(t, db, user.ID, "moodle:b"); e.Status != "pending" {
		t.Fatalf("b = %s", e.Status)
	}
}

// Two users enrolling in the same brand-new courses at once must not collide
// on the shared courses table, whatever order their records arrive in.
func TestConcurrentPersistSharesCourses(t *testing.T) {
	db := testdb.New(t)
	const users, courses = 6, 15
	var wg gosync.WaitGroup
	errs := make(chan error, users)
	for u := 0; u < users; u++ {
		user := testdb.User(t, db, nil)
		records := make([]AssignmentRecord, 0, courses)
		for c := 0; c < courses; c++ {
			records = append(records, record(fmt.Sprintf("%d-%d", (c*7+u)%courses, u), "T", fmt.Sprintf("Matkul %02d", c), time.Hour))
		}
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, err := NewSyncService(db).PersistAssignments(context.Background(), id, "moodle", records, "{}")
			errs <- err
		}(user.ID)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("persist: %v", err)
		}
	}
	var got int64
	db.Model(&models.Course{}).Count(&got)
	if got != courses {
		t.Fatalf("%d courses, want %d", got, courses)
	}
}

func TestPersistRefusesADeletedUser(t *testing.T) {
	db := testdb.New(t)
	_, err := NewSyncService(db).PersistAssignments(context.Background(), "gone", "moodle", []AssignmentRecord{record("1", "T", "C", time.Hour)}, "{}")
	var events int64
	db.Model(&models.Event{}).Count(&events)
	if !errors.Is(err, ErrUserGone) || events != 0 {
		t.Errorf("err=%v events=%d", err, events)
	}
}
