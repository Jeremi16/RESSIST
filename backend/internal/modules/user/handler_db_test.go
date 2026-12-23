package user

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
)

func ptr[T any](v T) *T { return &v }

const moodleURL = "https://kuliah.itera.ac.id/calendar/export_execute.php?userid=1&authtoken=x"

func TestGetCurrentUser(t *testing.T) {
	db := testdb.New(t)
	h := NewHandlerWithConfig(db, " ")
	user := testdb.User(t, db, func(u *models.User) { u.GoogleAccessToken = ptr("secret-token") })
	res := testhttp.Call(t, h.GetCurrentUser, "", "GET /u", user.ID, "").Expect(t, 200)
	for key, want := range map[string]any{
		"id": user.ID, "email": user.Email, "google_connected": true, "telegram_bot_username": "ressist_bot",
		"reminder_hours": "[24,12,6,1]", "muted_courses": "[]", "moodle_enabled": false,
	} {
		if res.JSON[key] != want {
			t.Errorf("%s = %v, want %v", key, res.JSON[key], want)
		}
	}
	if strings.Contains(res.Body.String(), "secret-token") {
		t.Error("token leaked")
	}
	db.Exec("UPDATE users SET reminder_hours = '' WHERE id = ?", user.ID)
	if res := testhttp.Call(t, h.GetCurrentUser, "", "GET /u", user.ID, ""); res.JSON["reminder_hours"] != "[24,12,6,1]" {
		t.Errorf("fallback = %v", res.JSON["reminder_hours"])
	}
	testhttp.Call(t, h.GetCurrentUser, "", "GET /u", "ghost", "").Expect(t, 404)
	testhttp.Call(t, h.GetCurrentUser, "", "GET /u", "", "").Expect(t, 401)
}

func TestUpdateValidation(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, nil)
	for name, body := range map[string]string{
		"bad json":              `{`,
		"nothing":               `{}`,
		"chat id not writable":  `{"telegram_chat_id":"1"}`,
		"not a calendar url":    `{"moodle_calendar_url":"https://example.com"}`,
		"url with credentials":  `{"moodle_calendar_url":"` + strings.Replace(moodleURL, "https://", "https://a:b@", 1) + `"}`,
		"classroom unconnected": `{"google_classroom_enabled":true}`,
		"short phone":           `{"whatsapp_number":"08-12"}`,
	} {
		if res := testhttp.Call(t, h.UpdateCurrentUser, "", "PUT /u", user.ID, body); res.Code != 400 {
			t.Errorf("%s: %d %s", name, res.Code, res.Body)
		}
	}
	testhttp.Call(t, h.UpdateCurrentUser, "", "PUT /u", "", `{}`).Expect(t, 401)
	testhttp.Call(t, h.UpdateCurrentUser, "", "PUT /u", "ghost", `{"morning_briefing":true}`).Expect(t, 404)
}

func TestUpdate(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	synced := time.Now().Add(-time.Hour)
	user := testdb.User(t, db, func(u *models.User) {
		u.LMSLastSyncedAt, u.MoodleLastSyncedAt, u.GoogleLastSyncedAt = &synced, &synced, &synced
		u.GoogleAccessToken = ptr("t")
		u.ClassCode = ptr("RA")
	})
	put := func(body string) models.User {
		testhttp.Call(t, h.UpdateCurrentUser, "", "PUT /u", user.ID, body).Expect(t, 200)
		return testdb.Reload[models.User](t, db, user.ID)
	}

	u := put(`{"reminder_hours":" [24] ","muted_courses":"[\"A\"]","course_aliases":"{\"A\":\"B\"}","course_class_filters":"{\"A\":\"RA\"}",
		"available_class_codes":"[\"RA\"]","morning_briefing":true,"telegram_enabled":false,"whatsapp_enabled":false,
		"whatsapp_number":" 0812-3456-789 ","class_code":" "}`)
	if u.ReminderHours != "[24]" || u.MutedCourses != `["A"]` || u.CourseAliases != `{"A":"B"}` || u.CourseClassFilters != `{"A":"RA"}` ||
		u.AvailableClassCodes != `["RA"]` || !u.MorningBriefing || u.TelegramEnabled || u.WhatsAppEnabled ||
		*u.WhatsAppNumber != "0812-3456-789" || u.ClassCode != nil {
		t.Errorf("user = %+v", u)
	}
	if u.LMSLastSyncedAt == nil || u.MoodleLastSyncedAt == nil || u.GoogleLastSyncedAt == nil {
		t.Error("unrelated settings must not reset the sync state")
	}

	u = put(`{"moodle_calendar_url":"` + moodleURL + `","moodle_enabled":true}`)
	if u.LMSLastSyncedAt != nil || u.MoodleLastSyncedAt != nil || u.GoogleLastSyncedAt == nil || *u.MoodleCalendarURL != moodleURL {
		t.Errorf("a new Moodle URL must be due for sync: %+v", u)
	}
	if u = put(`{"google_classroom_enabled":true}`); u.GoogleLastSyncedAt != nil || !u.GoogleClassroomEnabled {
		t.Errorf("user = %+v", u)
	}
	if u = put(`{"moodle_calendar_url":"","moodle_enabled":false}`); u.MoodleCalendarURL != nil || u.MoodleEnabled {
		t.Errorf("user = %+v", u)
	}
}

func TestDisconnectGoogle(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	google := &revoker{}
	h.http = &http.Client{Transport: google}
	now := time.Now()
	user := testdb.User(t, db, func(u *models.User) {
		u.GoogleAccessToken, u.GoogleRefreshToken, u.GoogleTokenExpiry, u.GoogleClassroomEnabled = ptr("a"), ptr("r"), &now, true
		u.LMSLastSyncedAt, u.GoogleLastSyncedAt = &now, &now
	})
	for _, source := range []string{"moodle", "google_classroom"} {
		if err := db.Create(&models.Event{ID: source, SyncKey: source, UserID: user.ID, Source: source, Deadline: now}).Error; err != nil {
			t.Fatal(err)
		}
	}
	testhttp.Call(t, h.DisconnectGoogleClassroom, "", "POST /d", user.ID, "").Expect(t, 200)
	u := testdb.Reload[models.User](t, db, user.ID)
	if u.GoogleAccessToken != nil || u.GoogleRefreshToken != nil || u.GoogleTokenExpiry != nil || u.GoogleClassroomEnabled ||
		u.LMSLastSyncedAt != nil || u.GoogleLastSyncedAt != nil {
		t.Errorf("user = %+v", u)
	}
	var sources []string
	db.Model(&models.Event{}).Pluck("source", &sources)
	if len(sources) != 1 || sources[0] != "moodle" {
		t.Errorf("remaining = %v", sources)
	}
	if len(google.bodies) != 1 || google.bodies[0] != "token=r" {
		t.Errorf("revoke = %q", google.bodies)
	}
	testhttp.Call(t, h.DisconnectGoogleClassroom, "", "POST /d", "", "").Expect(t, 401)
}

func TestCourseAliases(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, nil)
	aliases := func(res testhttp.Response) map[string]any { return res.JSON["aliases"].(map[string]any) }

	for _, body := range []string{`{`, `{}`, `{"original_name":"A"}`, `{"original_name":"  ","alias":"x"}`, `{"original_name":"A","alias":"  "}`} {
		testhttp.Call(t, h.AddCourseAlias, "", "POST /a", user.ID, body).Expect(t, 400)
	}
	testhttp.Call(t, h.AddCourseAlias, "", "POST /a", user.ID, `{"original_name":" Kalkulus, \"I\" ","alias":" K:1 "}`).Expect(t, 200)
	got := aliases(testhttp.Call(t, h.GetCourseAliases, "", "GET /a", user.ID, "").Expect(t, 200))
	if len(got) != 1 || got[`Kalkulus, "I"`] != "K:1" {
		t.Errorf("aliases = %v", got)
	}
	testhttp.Call(t, h.DeleteCourseAlias, "", "DELETE /a", user.ID, `{}`).Expect(t, 400)
	got = aliases(testhttp.Call(t, h.DeleteCourseAlias, "", "DELETE /a", user.ID, `{"original_name":"Kalkulus, \"I\""}`).Expect(t, 200))
	if len(got) != 0 {
		t.Errorf("aliases = %v", got)
	}
	testhttp.Call(t, h.GetCourseAliases, "", "GET /a", "", "").Expect(t, 401)
}

func TestGenerateTelegramVerifyCode(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, nil)
	res := testhttp.Call(t, h.GenerateTelegramVerifyCode, "", "POST /v", user.ID, "").Expect(t, 200)
	u := testdb.Reload[models.User](t, db, user.ID)
	if code := res.JSON["code"].(string); len(code) != verifyCodeLength || *u.TelegramVerifyCode != code {
		t.Errorf("code = %q, stored %v", code, u.TelegramVerifyCode)
	}
	if left := time.Until(*u.TelegramVerifyExpires); left < 9*time.Minute || left > 10*time.Minute {
		t.Errorf("expires in %v", left)
	}
	testhttp.Call(t, h.GenerateTelegramVerifyCode, "", "POST /v", "ghost", "").Expect(t, 404)
}
