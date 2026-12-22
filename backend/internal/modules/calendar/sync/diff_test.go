package sync

import (
	"reflect"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
)

func p(s string) *string { return &s }

func TestNextStatus(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Hour)
	const m, g = "moodle", "google_classroom"
	tests := []struct {
		name, provider, current string
		deadline                time.Time
		completed, unknown      bool
		want                    string
	}{
		{"moodle stays pending", m, "pending", future, false, false, "pending"},
		{"moodle never reverts the user's mark", m, "completed", future, false, false, "completed"},
		{"moodle missed task reappears", m, "missed", future, false, false, "pending"},
		{"classroom submitted", g, "pending", future, true, false, "completed"},
		{"classroom unsubmitted again", g, "completed", future, false, false, "pending"},
		{"classroom late submission", g, "missed", past, true, false, "completed"},
		{"classroom deadline passed", g, "pending", past, false, false, "missed"},
		{"classroom deadline is exactly now", g, "pending", now, false, false, "missed"},
		{"classroom deadline extended", g, "missed", future, false, false, "pending"},
		{"unknown keeps completed", g, "completed", future, false, true, "completed"},
		{"unknown keeps pending past the deadline", g, "pending", past, false, true, "pending"},
		{"unknown but extended", g, "missed", future, false, true, "pending"},
		{"unknown wins over a bogus completed flag", g, "pending", future, true, true, "pending"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			record := AssignmentRecord{Deadline: tc.deadline, IsCompleted: tc.completed, CompletionUnknown: tc.unknown}
			if got := nextStatus(tc.current, record, tc.provider, now); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestDiffAssignment(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	deadline := now.Add(48 * time.Hour)
	base := func() models.Event {
		return models.Event{
			Title: "T", Course: p("C"), CourseID: p("cid"), ClassCode: p("RA"), Description: p("D"), URL: p("U"),
			SourceID: p("s"), Deadline: deadline, Status: "pending",
		}
	}
	record := AssignmentRecord{Title: "T", Course: "C", ClassCode: p("RA"), Description: p("D"), URL: p("U"), Deadline: deadline}
	diff := func(e models.Event, r AssignmentRecord) map[string]interface{} {
		return diffAssignment(&e, r, "google_classroom", p(r.Course), p("s"), p("cid"), now)
	}

	if got := diff(base(), record); len(got) != 0 {
		t.Fatalf("identical record produced changes: %v", got)
	}

	r := record
	r.Deadline = deadline.Add(300 * time.Millisecond).In(time.FixedZone("WIB", 7*3600))
	if got := diff(base(), r); len(got) != 0 {
		t.Fatalf("sub-second or zone difference is not a change: %v", got)
	}

	r = record
	r.Title, r.Description, r.ClassCode = "T2", nil, p("RB")
	got := diff(base(), r)
	if got["title"] != "T2" || got["class_code"].(*string) != r.ClassCode || got["description"].(*string) != nil || len(got) != 3 {
		t.Fatalf("got %v", got)
	}

	r = record
	r.Deadline = deadline.Add(24 * time.Hour)
	want := map[string]interface{}{"deadline": r.Deadline, "reminders_sent": "[]", "reminder_24h_sent": false}
	if got := diff(base(), r); !reflect.DeepEqual(got, want) {
		t.Fatalf("moved deadline must re-arm reminders: %v", got)
	}

	r = record
	r.IsCompleted = true
	got = diff(base(), r)
	if got["status"] != "completed" || got["completed"] != true || got["completed_at"] != now {
		t.Fatalf("completion: %v", got)
	}

	done := base()
	done.Status, done.Completed = "completed", true
	r.Title = "Judul baru"
	if got := diff(done, r); len(got) != 1 {
		t.Fatalf("editing a completed task must not touch completed_at: %v", got)
	}

	legacy := base()
	legacy.Status, legacy.Completed = "", true
	r = record
	r.IsCompleted = true
	if got := diff(legacy, r); len(got) != 0 {
		t.Fatalf("legacy row without status: %v", got)
	}

	inconsistent := base()
	inconsistent.Completed = true // status says pending
	if got := diff(inconsistent, record); got["completed"] != false || got["completed_at"] != nil {
		t.Fatalf("inconsistent row must be repaired: %v", got)
	}
}

func TestAssignmentKeysAreOrderedByCourse(t *testing.T) {
	byKey := map[string]AssignmentRecord{"k1": {Course: "B"}, "k3": {Course: "A"}, "k2": {Course: "A"}, "k0": {Course: "C"}}
	for i := 0; i < 20; i++ {
		if got := getAssignmentKeys(byKey); !reflect.DeepEqual(got, []string{"k2", "k3", "k1", "k0"}) {
			t.Fatalf("got %v", got)
		}
	}
}

func TestPartialFetchError(t *testing.T) {
	inner := errorString("boom")
	e := &PartialFetchError{Err: inner}
	if e.Error() != "boom" || e.Unwrap() != inner {
		t.Fatalf("got %q / %v", e.Error(), e.Unwrap())
	}
	if (&PartialFetchError{}).Error() == "" {
		t.Fatal("an error without a cause still needs a message")
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }
