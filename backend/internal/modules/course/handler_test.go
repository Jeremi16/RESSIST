package course

import (
	"fmt"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
)

func TestGetAllCourses(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, func(u *models.User) {
		u.CourseKeywordFilters = `{"kimia":["laporan"],"Biologi":["kuis"]}`
		u.CourseAliases = `{"Kalkulus":"Kalk"}`
	})
	other := testdb.User(t, db, nil)
	for i, e := range []struct{ user, title, course string }{
		{user.ID, "T1", "Kalkulus"}, {user.ID, "T2", "Kalkulus"}, {user.ID, "T3", "Fisika"}, {user.ID, "T4", ""},
		{user.ID, "LAPORAN 1", "Kimia"}, {user.ID, "Tugas", "Biologi"}, {other.ID, "T", "Rahasia"},
	} {
		id := fmt.Sprint(i)
		if err := db.Create(&models.Event{ID: id, SyncKey: id, UserID: e.user, Title: e.title, Course: &e.course, Deadline: time.Now(), Source: "moodle"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	res := testhttp.Call(t, h.GetAllCourses, "", "GET /c", user.ID, "").Expect(t, 200)
	// Original names: settings are keyed by them, not by the alias.
	want := `{"courses":[{"id":"Fisika","name":"Fisika"},{"id":"Kalkulus","name":"Kalkulus"},{"id":"Kimia","name":"Kimia"}]}`
	if res.Body.String() != want {
		t.Errorf("body = %s", res.Body)
	}
	empty := testhttp.Call(t, h.GetAllCourses, "", "GET /c", testdb.User(t, db, nil).ID, "").Expect(t, 200)
	if empty.Body.String() != `{"courses":[]}` {
		t.Errorf("empty = %s", empty.Body)
	}
	testhttp.Call(t, h.GetAllCourses, "", "GET /c", "", "").Expect(t, 401)
}
