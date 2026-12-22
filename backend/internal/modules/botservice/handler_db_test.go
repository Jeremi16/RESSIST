package botservice

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
)

func ptr[T any](v T) *T { return &v }

func TestGetUser(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, func(u *models.User) { u.TelegramChatID, u.Name = ptr("77"), "Ani" })

	res := testhttp.Call(t, h.GetUserByTelegram, "/t/:chatID", "GET /t/77", "", "").Expect(t, 200)
	if res.JSON["id"] != user.ID || res.JSON["name"] != "Ani" {
		t.Errorf("body = %v", res.JSON)
	}
	testhttp.Call(t, h.GetUserByTelegram, "/t/:chatID", "GET /t/78", "", "").Expect(t, 404)
	testhttp.Call(t, h.GetUserByTelegram, "/t/:chatID", "GET /t/%20", "", "").Expect(t, 400)

	res = testhttp.Call(t, h.GetUser, "/u/:id", "GET /u/"+user.ID, "", "").Expect(t, 200)
	if res.JSON["reminder_hours"] != "[24,12,6,1]" {
		t.Errorf("body = %v", res.JSON)
	}
	if strings.Contains(res.Body.String(), user.Email) {
		t.Error("the bot does not need the email address")
	}
	testhttp.Call(t, h.GetUser, "/u/:id", "GET /u/none", "", "").Expect(t, 404)
	testhttp.Call(t, h.GetUser, "/u/:id", "GET /u/%20", "", "").Expect(t, 400)
}

func TestVerifyTelegram(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	verify := func(body string) testhttp.Response {
		return testhttp.Call(t, h.VerifyTelegram, "", "POST /v", "", body)
	}
	withCode := func(code string, expires time.Time) *models.User {
		return testdb.User(t, db, func(u *models.User) { u.TelegramVerifyCode, u.TelegramVerifyExpires = &code, &expires })
	}
	soon := time.Now().Add(time.Minute)

	verify(`{`).Expect(t, 400)
	verify(`{"code":"X"}`).Expect(t, 400)
	verify(`{"code":" ","chat_id":"1"}`).Expect(t, 400)

	user := withCode("ABCD2345", soon)
	res := verify(`{"code":" abcd2345 ","chat_id":"verify-1","telegram_username":" ani "}`).Expect(t, 200)
	if res.JSON["user_id"] != user.ID {
		t.Errorf("body = %v", res.JSON)
	}
	stored := testdb.Reload[models.User](t, db, user.ID)
	if *stored.TelegramChatID != "verify-1" || *stored.TelegramUsername != "ani" || !stored.TelegramEnabled ||
		stored.TelegramVerifyCode != nil || stored.TelegramVerifyExpires != nil {
		t.Errorf("stored = %+v", stored)
	}
	verify(`{"code":"ABCD2345","chat_id":"verify-2"}`).Expect(t, 404) // single use

	withCode("EXPIRED2", time.Now().Add(-time.Second))
	verify(`{"code":"EXPIRED2","chat_id":"verify-3"}`).Expect(t, 404)

	second := withCode("SECOND22", soon)
	verify(`{"code":"SECOND22","chat_id":"verify-1"}`).Expect(t, 409)
	if s := testdb.Reload[models.User](t, db, second.ID); s.TelegramChatID != nil || s.TelegramVerifyCode == nil {
		t.Error("a refused link must leave the code usable")
	}
	// The owner may link the same chat again.
	db.Model(&models.User{}).Where("id = ?", user.ID).
		Updates(map[string]any{"telegram_verify_code": "AGAIN222", "telegram_verify_expires": soon})
	verify(`{"code":"AGAIN222","chat_id":"verify-1"}`).Expect(t, 200)

	for i := 0; i < maxTelegramAttempts+1; i++ {
		if res := verify(`{"code":"WRONG222","chat_id":"verify-lock"}`); res.Code != 404 && i < maxTelegramAttempts {
			t.Fatalf("attempt %d: %d", i+1, res.Code)
		}
	}
	if res := verify(`{"code":"SECOND22","chat_id":"verify-lock"}`).Expect(t, 429); res.Header().Get("Retry-After") == "" {
		t.Error("Retry-After missing")
	}
}

func TestGetDueAssignments(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, func(u *models.User) {
		u.TelegramChatID, u.TelegramEnabled = ptr("1"), true
		u.CourseAliases = `{"Kalkulus":"Kalk"}`
		u.MutedCourses = `["Fisika"]`
		u.CourseClassFilters = `{"Kalkulus":"RA"}`
	})
	unlinked := testdb.User(t, db, nil)
	add := func(id, userID, title, course, status string, in time.Duration) {
		e := models.Event{ID: id, SyncKey: id, UserID: userID, Title: title, Course: &course, Status: status,
			Completed: status == "completed", Deadline: time.Now().Add(in), RemindersSent: "[]", Source: "moodle"}
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	day := 24 * time.Hour
	add("ok", user.ID, "Tugas [RA]", "Kalkulus", "pending", day)
	add("otherClass", user.ID, "Tugas [RB]", "Kalkulus", "pending", day)
	add("muted", user.ID, "Tugas", "Fisika", "pending", day)
	add("exam", user.ID, "UAS", "Kimia", "pending", day)
	add("done", user.ID, "Tugas", "Kimia", "completed", day)
	add("missed", user.ID, "Tugas", "Kimia", "missed", day)
	add("outside", user.ID, "Tugas", "Kimia", "pending", day+20*time.Minute)
	add("sixhours", user.ID, "Tugas", "Kimia", "pending", 6*time.Hour)
	add("unlinked", unlinked.ID, "Tugas", "Kimia", "pending", day)

	due := func(query string) []map[string]any {
		res := testhttp.Call(t, h.GetDueAssignments, "", "GET /due"+query, "", "").Expect(t, 200)
		var rows []map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &rows); err != nil || rows == nil {
			t.Fatalf("%v in %s", err, res.Body)
		}
		return rows
	}
	rows := due("")
	if len(rows) != 1 || rows[0]["id"] != "ok" || rows[0]["course"] != "Kalk" ||
		rows[0]["original_course"] != "Kalkulus" || rows[0]["telegram_chat_id"] != "1" {
		t.Fatalf("rows = %v", rows)
	}
	if rows := due("?hours_before=6&window_minutes=5"); len(rows) != 1 || rows[0]["id"] != "sixhours" {
		t.Errorf("rows = %v", rows)
	}
	if rows := due("?hours_before=6&window_minutes=0"); len(rows) != 0 {
		t.Errorf("rows = %v", rows)
	}
}

func TestMarkReminderSent(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, nil)
	db.Create(&models.Event{ID: "e", UserID: user.ID, SyncKey: "e", RemindersSent: "[]", Deadline: time.Now(), Source: "moodle"})
	mark := func(body string) testhttp.Response {
		return testhttp.Call(t, h.MarkReminderSent, "", "POST /m", "", body)
	}
	mark(`{`).Expect(t, 400)
	mark(`{"assignment_id":"e"}`).Expect(t, 400)
	mark(`{"assignment_id":"none","key":"24h"}`).Expect(t, 404)
	mark(`{"assignment_id":"e","key":"24h"}`).Expect(t, 200)
	if res := mark(`{"assignment_id":"e","key":"24h"}`).Expect(t, 200); res.JSON["already_sent"] != true {
		t.Errorf("body = %v", res.JSON)
	}
	mark(`{"assignment_id":"e","key":"1h"}`).Expect(t, 200)
	if e := testdb.Reload[models.Event](t, db, "e"); e.RemindersSent != "[],24h,1h" {
		t.Errorf("reminders_sent = %q", e.RemindersSent)
	}
}

func TestBriefingCandidatesPagination(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	for _, id := range []string{"a", "b", "c"} {
		testdb.User(t, db, func(u *models.User) {
			u.ID, u.TelegramChatID, u.TelegramEnabled, u.MorningBriefing = id, ptr("chat-"+id), true, true
		})
	}
	testdb.User(t, db, func(u *models.User) { u.TelegramChatID, u.TelegramEnabled = ptr("x"), true }) // briefing off
	testdb.User(t, db, func(u *models.User) { u.MorningBriefing = true })                             // no chat

	for query, want := range map[string][2]string{
		"":                    {"abc", ""},
		"?limit=2":            {"ab", "b"},
		"?limit=2&after_id=b": {"c", ""},
		"?after_id=c":         {"", ""},
		"?limit=0":            {"abc", ""},
		"?limit=99999":        {"abc", ""},
	} {
		res := testhttp.Call(t, h.GetBriefingCandidates, "", "GET /b"+query, "", "").Expect(t, 200)
		var ids string
		for _, u := range res.JSON["users"].([]any) {
			row := u.(map[string]any)
			id := row["id"].(string)
			ids += id
			if row["telegram_chat_id"] != "chat-"+id {
				t.Fatalf("candidate %s has chat %v; the bot skips users without one", id, row["telegram_chat_id"])
			}
		}
		if ids != want[0] || res.JSON["next_after"] != want[1] {
			t.Errorf("%q = %q next %q, want %v", query, ids, res.JSON["next_after"], want)
		}
	}
}

func TestAtoiDefault(t *testing.T) {
	for in, want := range map[string]int{"": 7, " ": 7, "x": 7, "1x": 7, "-3": 7, "0": 0, " 12 ": 12, "99999999999999999999": 7} {
		if got := atoiDefault(in, 7); got != want {
			t.Errorf("atoiDefault(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestContainsReminder(t *testing.T) {
	for _, tc := range []struct {
		sent, key string
		want      bool
	}{{"", "1h", false}, {"[],24h", "24h", true}, {"24h, 1h", "1h", true}, {"[],12h", "2h", false}} {
		if got := containsReminder(tc.sent, tc.key); got != tc.want {
			t.Errorf("containsReminder(%q, %q) = %v", tc.sent, tc.key, got)
		}
	}
}
