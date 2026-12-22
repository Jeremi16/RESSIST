package telegram

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"gorm.io/gorm"
)

func TestBoldMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"":        "",
		"Tugas_1": "*Tugas_1*", // no nesting, so "_" is literal in bold
		"a*b":     `*a*\**b*`,
		"*wajib*": `\**wajib*\*`,
		"**":      `\*\*`,
	} {
		if got := boldMarkdown(in); got != want {
			t.Errorf("boldMarkdown(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("héllo", 5); got != "héllo" {
		t.Errorf("got %q", got)
	}
	if got := truncate("héllo dunia", 7); got != "héllo…" {
		t.Errorf("got %q", got)
	}
}

func at(value string) time.Time {
	parsed, err := time.ParseInLocation("2006-01-02 15:04", value, wib)
	if err != nil {
		panic(err)
	}
	return parsed
}

func TestReminderDayLabel(t *testing.T) {
	now := at("2030-01-10 10:00")
	for due, want := range map[string]string{
		"2030-01-10 10:00": "0 jam",
		"2030-01-10 09:00": "0 jam",
		"2030-01-10 10:45": "45 menit",
		"2030-01-10 15:30": "5 jam",
		"2030-01-11 09:00": "besok",
		"2030-01-11 00:00": "14 jam",
		"2030-01-12 00:00": "Hari ini",
		"2030-01-11 11:00": "25 jam",
	} {
		if got := reminderDayLabel(at(due), now); got != want {
			t.Errorf("due %s = %q, want %q", due, got, want)
		}
	}
	if got := reminderDayLabel(at("2030-01-01 05:00"), at("2029-12-31 20:00")); got != "besok" {
		t.Errorf("year change = %q", got)
	}
}

func TestBuildReminderMessage(t *testing.T) {
	now := at("2030-01-10 10:00")
	msg := buildReminderMessage("Tugas_1 [A]", "Basis*Data", now.Add(2*time.Hour).UTC(), now)
	for _, want := range []string{"🚨", `Tugas\_1 \[A]`, `Basis\*Data`, "Thursday, 10 Jan 2030 12:00 WIB\n", "2 jam"} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in %s", want, msg)
		}
	}
	if strings.Contains(msg, "WIB WIB") {
		t.Error("zone printed twice")
	}
	for in, emoji := range map[time.Duration]string{3 * time.Hour: "🚨", 4 * time.Hour: "⚠️", 12 * time.Hour: "⚠️", 13 * time.Hour: "📌"} {
		if msg := buildReminderMessage("a", "b", now.Add(in), now); !strings.HasPrefix(msg, emoji) {
			t.Errorf("%v: %s", in, msg[:8])
		}
	}
}

func TestBuildMorningBriefing(t *testing.T) {
	now := at("2030-01-10 07:00")
	course := "IF101"
	one := []models.Event{{Title: "Laporan*", Course: &course, Deadline: now.Add(5 * time.Hour)}}

	msg := buildMorningBriefingMessage("Ani_*", one, map[string]string{"IF101": "Basis Data"}, false, now)
	for _, want := range []string{`*Selamat Pagi, Ani_*\**!*`, `1. *Laporan*\*`, "📖 Basis Data", "Thursday, 10 Jan 12:00"} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in %s", want, msg)
		}
	}
	if strings.Contains(msg, "tugas lainnya") {
		t.Error("complete list must not claim there is more")
	}
	if msg := buildMorningBriefingMessage("A", nil, nil, false, now); !strings.Contains(msg, "Semua tugas sudah selesai") {
		t.Error(msg)
	}
	// Everything visible was filtered but more exists: not "all done".
	if msg := buildMorningBriefingMessage("A", nil, nil, true, now); strings.Contains(msg, "Semua tugas sudah selesai") || !strings.Contains(msg, "tugas lainnya") {
		t.Error(msg)
	}

	many := make([]models.Event, 50)
	for i := range many {
		many[i] = models.Event{Title: strings.Repeat("📚", 200), Deadline: now}
	}
	msg = buildMorningBriefingMessage("A", many, nil, false, now)
	if n := messageUnits(msg); n > 4096 {
		t.Errorf("message has %d units, Telegram allows 4096", n)
	}
	if !strings.Contains(msg, "tugas lainnya") || !strings.Contains(msg, "N/A") {
		t.Error("truncated list must say so")
	}
}

// fakeTelegram records the messages sent to it.
func fakeTelegram(t *testing.T) (*Bot, *[]url.Values, *int) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	sent, status := &[]url.Values{}, new(int)
	*status = 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path != "/botSECRET/sendMessage" {
			t.Errorf("unexpected call %s", r.URL.Path)
		}
		if *status != 200 {
			fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":"Forbidden: bot was blocked"}`, *status)
			return
		}
		*sent = append(*sent, r.PostForm)
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":1,"chat":{"id":1}}}`)
	}))
	t.Cleanup(srv.Close)
	bot, err := newBot(&config.Config{TelegramBotToken: "SECRET"}, srv.URL+"/bot%s/%s")
	if err != nil {
		t.Fatal(err)
	}
	return bot, sent, status
}

func call(h gin.HandlerFunc, userID string) (int, map[string]any) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	if userID != "" {
		c.Set("access_claims", &middleware.AccessClaims{RegisteredClaims: jwt.RegisteredClaims{Subject: userID}})
	}
	h(c)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body
}

func TestSendMessageNeverLeaksTheToken(t *testing.T) {
	bot, err := newBot(&config.Config{TelegramBotToken: "SECRET"}, "http://127.0.0.1:1/bot%s/%s")
	if err != nil {
		t.Fatal(err)
	}
	if err := bot.SendMessage(1, "x"); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("err = %v", err)
	}
}

func TestModuleWithoutToken(t *testing.T) {
	m, err := New(&config.Config{}, nil)
	if err != nil || m.Bot != nil {
		t.Fatalf("m=%+v err=%v", m, err)
	}
	if code, _ := call(m.Handler.SendTestReminder, "u"); code != 503 {
		t.Errorf("code = %d", code)
	}
	if code, _ := call(m.Handler.SendMorningBriefing, ""); code != 401 {
		t.Errorf("code = %d", code)
	}
	if m, err := New(&config.Config{TelegramBotToken: "x"}, nil); err != nil || m.Bot == nil {
		t.Errorf("creating a sender must not need the network: %v", err)
	}
}

func addEvent(t *testing.T, db *gorm.DB, userID, title, course, status string, in time.Duration) {
	t.Helper()
	e := models.Event{ID: title, UserID: userID, Title: title, Course: &course, Status: status, Completed: status == "completed",
		Deadline: time.Now().Add(in), SyncKey: title, RemindersSent: "[]", Source: "moodle"}
	if err := db.Create(&e).Error; err != nil {
		t.Fatal(err)
	}
}

func TestHandlers(t *testing.T) {
	db := testdb.New(t)
	bot, sent, status := fakeTelegram(t)
	h := NewHandler(db, bot)
	chat := func(id string) func(*models.User) {
		return func(u *models.User) { u.TelegramChatID, u.TelegramEnabled = &id, true }
	}
	last := func() string { return (*sent)[len(*sent)-1].Get("text") }

	if code, _ := call(h.SendTestReminder, testdb.User(t, db, nil).ID); code != 400 {
		t.Errorf("unlinked user: %d", code)
	}
	if code, _ := call(h.SendTestReminder, testdb.User(t, db, chat("not-a-number")).ID); code != 400 {
		t.Errorf("broken chat id: %d", code)
	}

	user := testdb.User(t, db, func(u *models.User) {
		chat("42")(u)
		u.CourseAliases = `{"Kalkulus":"Kalk"}`
		u.MutedCourses = `["Fisika"]`
	})
	if code, body := call(h.SendTestReminder, user.ID); code != 200 || body["filtered"] != nil || !strings.Contains(last(), "DUMMY") {
		t.Errorf("no tasks: %d %v", code, body)
	}
	if v := (*sent)[0]; v.Get("chat_id") != "42" || v.Get("parse_mode") != "Markdown" {
		t.Errorf("sent %v", v)
	}

	addEvent(t, db, user.ID, "Praktikum", "Fisika", "pending", time.Hour)
	addEvent(t, db, user.ID, "Selesai", "Kalkulus", "completed", time.Hour)
	addEvent(t, db, user.ID, "Terlewat", "Kalkulus", "missed", time.Hour)
	if code, body := call(h.SendTestReminder, user.ID); code != 200 || body["filtered"] != true || !strings.Contains(last(), "DUMMY") {
		t.Errorf("only muted or finished tasks: %d %v", code, body)
	}

	addEvent(t, db, user.ID, "Latihan", "Kalkulus", "pending", 2*time.Hour)
	if code, body := call(h.SendTestReminder, user.ID); code != 200 || body["filtered"] != nil || !strings.Contains(last(), "Latihan") || !strings.Contains(last(), "Kalk\n") {
		t.Errorf("real task: %d %v %s", code, body, last())
	}

	addEvent(t, db, user.ID, "Jauh", "Kalkulus", "pending", 96*time.Hour)
	if code, _ := call(h.SendMorningBriefing, user.ID); code != 200 {
		t.Errorf("briefing: %d", code)
	}
	for title, want := range map[string]bool{"Latihan": true, "Praktikum": false, "Selesai": false, "Terlewat": false, "Jauh": false} {
		if strings.Contains(last(), "*"+title+"*") != want {
			t.Errorf("briefing contains %s = %v, want %v", title, !want, want)
		}
	}

	*status = 403
	for _, handler := range []gin.HandlerFunc{h.SendTestReminder, h.SendMorningBriefing} {
		if code, body := call(handler, user.ID); code != 500 || !strings.Contains(fmt.Sprint(body["message"]), "blocked") {
			t.Errorf("upstream refusal: %d %v", code, body)
		}
	}
}
