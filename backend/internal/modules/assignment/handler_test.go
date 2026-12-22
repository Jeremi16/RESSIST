package assignment

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
	"gorm.io/gorm"
)

func seed(t *testing.T, db *gorm.DB, e models.Event) {
	t.Helper()
	e.SyncKey = e.ID
	if e.Source == "" {
		e.Source = "moodle"
	}
	if e.Deadline.IsZero() {
		e.Deadline = time.Now().Add(time.Hour)
	}
	if err := db.Create(&e).Error; err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, h *Handler, userID string) []map[string]any {
	t.Helper()
	res := testhttp.Call(t, h.GetAssignments, "", "GET /a", userID, "").Expect(t, 200)
	var rows []map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &rows); err != nil {
		t.Fatalf("%v in %s", err, res.Body)
	}
	return rows
}

func TestCompleteAssignment(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	owner, stranger := testdb.User(t, db, nil), testdb.User(t, db, nil)
	seed(t, db, models.Event{ID: "m", UserID: owner.ID})
	seed(t, db, models.Event{ID: "missed", UserID: owner.ID, Status: "missed"})
	seed(t, db, models.Event{ID: "g", UserID: owner.ID, Source: "google_classroom"})

	for _, tc := range []struct {
		name, user, body string
		want             int
	}{
		{"anonymous", "", `{"assignment_id":"m"}`, 401},
		{"bad json", owner.ID, `{`, 400},
		{"no id", owner.ID, `{}`, 400},
		{"unknown id", owner.ID, `{"assignment_id":"zzz"}`, 404},
		{"someone else's task", stranger.ID, `{"assignment_id":"m"}`, 404},
		{"classroom is read-only", owner.ID, `{"assignment_id":"g"}`, 400},
	} {
		if res := testhttp.Call(t, h.CompleteAssignment, "", "POST /c", tc.user, tc.body); res.Code != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, res.Code, tc.want)
		}
	}
	if testdb.Reload[models.Event](t, db, "m").Completed || testdb.Reload[models.Event](t, db, "g").Completed {
		t.Fatal("a rejected request completed the task")
	}

	complete := func(id string) models.Event {
		testhttp.Call(t, h.CompleteAssignment, "", "POST /c", owner.ID, `{"assignment_id":"`+id+`"}`).Expect(t, 200)
		return testdb.Reload[models.Event](t, db, id)
	}
	first := complete("m")
	if !first.Completed || first.Status != "completed" || first.CompletedAt == nil {
		t.Fatalf("event = %+v", first)
	}
	if e := complete("missed"); e.Status != "completed" {
		t.Errorf("missed task = %s", e.Status)
	}
	if again := complete("m"); !again.CompletedAt.Equal(*first.CompletedAt) {
		t.Errorf("repeat moved completed_at from %v to %v", first.CompletedAt, again.CompletedAt)
	}
}

func TestGetAssignmentsFiltersAndAliases(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	ra, rb, kalk, fisika := "RA", "RB", "Kalkulus", "Fisika"
	user := testdb.User(t, db, func(u *models.User) {
		u.CourseAliases = `{"Kalkulus":"Kalk"}`
		u.MutedCourses = `["fisika"]`
		u.CourseClassFilters = `{"Kalkulus":"RA"}`
	})
	other := testdb.User(t, db, nil)
	day := 24 * time.Hour
	now := time.Now()
	for _, e := range []models.Event{
		{ID: "2", UserID: user.ID, Title: "B", Course: &kalk, ClassCode: &ra, Deadline: now.Add(2 * day)},
		{ID: "1", UserID: user.ID, Title: "A", Course: &kalk, Deadline: now.Add(day)},
		{ID: "rb", UserID: user.ID, Title: "C", Course: &kalk, ClassCode: &rb},
		{ID: "muted", UserID: user.ID, Title: "D", Course: &fisika},
		{ID: "exam", UserID: user.ID, Title: "UTS Kalkulus", Course: &kalk},
		{ID: "oldDone", UserID: user.ID, Title: "E", Status: "completed", Completed: true, Deadline: now.Add(-100 * day)},
		{ID: "oldPending", UserID: user.ID, Title: "F", Deadline: now.Add(-100 * day)},
		{ID: "foreign", UserID: other.ID, Title: "G"},
		{ID: "legacy", UserID: user.ID, Title: "H", Deadline: now.Add(3 * day)},
		{ID: "legacyDone", UserID: user.ID, Title: "I", Completed: true, Deadline: now.Add(4 * day)},
	} {
		seed(t, db, e)
	}
	db.Exec("UPDATE events SET status = '' WHERE id LIKE 'legacy%'")

	var ids []string
	byID := map[string]map[string]any{}
	for _, r := range list(t, h, user.ID) {
		id := r["id"].(string)
		ids = append(ids, id)
		byID[id] = r
	}
	if got := fmt.Sprint(ids); got != "[oldPending 1 2 legacy legacyDone]" {
		t.Fatalf("ids = %s", got)
	}
	if r := byID["1"]; r["course"] != "Kalk" || r["original_course"] != "Kalkulus" {
		t.Errorf("course = %v / %v", r["course"], r["original_course"])
	}
	if byID["legacy"]["status"] != "pending" || byID["legacyDone"]["status"] != "completed" {
		t.Errorf("legacy status = %v / %v", byID["legacy"]["status"], byID["legacyDone"]["status"])
	}
	if got := list(t, h, testdb.User(t, db, nil).ID); got == nil || len(got) != 0 {
		t.Errorf("empty list = %v, want []", got)
	}
	testhttp.Call(t, h.GetAssignments, "", "GET /a", "", "").Expect(t, 401)
}

func TestGetAssignmentsKeepsUpcomingTasksWhenCapped(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	events := make([]models.Event, 0, maxAssignments+1)
	for i := 0; i <= maxAssignments; i++ {
		id := fmt.Sprintf("e%04d", i)
		events = append(events, models.Event{ID: id, UserID: user.ID, SyncKey: id, Title: id, Source: "moodle",
			Deadline: time.Now().Add(time.Duration(i-maxAssignments+1) * time.Hour)})
	}
	if err := db.CreateInBatches(events, 200).Error; err != nil {
		t.Fatal(err)
	}
	rows := list(t, NewHandler(db), user.ID)
	if len(rows) != maxAssignments || rows[0]["id"] != "e0001" || rows[len(rows)-1]["id"] != "e0500" {
		t.Fatalf("%d rows, %v .. %v", len(rows), rows[0]["id"], rows[len(rows)-1]["id"])
	}
}
