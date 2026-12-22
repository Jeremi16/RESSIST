package telegram

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/jeremi16/ressist-bot/internal/client"
)

func TestListCommands(t *testing.T) {
	w := setup(t)
	done, missed := task("done", time.Hour), task("missed", time.Hour)
	done.Completed, missed.Status = true, "missed"
	w.tasks(task("far", 30*24*time.Hour), task("days", 5*24*time.Hour), task("soon", 30*time.Minute), done, missed)
	for command, want := range map[string]string{
		"/tugas": "soon days far", "/list": "soon days far", "/hariini": "soon", "/today": "soon", "/minggu": "soon days", "/week": "soon days",
	} {
		text := w.say(t, command).text
		var shown []string
		for _, line := range strings.Split(text, "\n") {
			if _, title, ok := strings.Cut(line, ". T-"); ok {
				shown = append(shown, strings.TrimSuffix(title, "*"))
			}
		}
		if got := strings.Join(shown, " "); got != want {
			t.Errorf("%s = %s, want %s", command, got, want)
		}
	}
	w.tasks()
	if c := w.say(t, "/tugas"); !strings.Contains(c.text, "Tidak ada tugas") || c.markup != "" {
		t.Errorf("empty = %+v", c)
	}
	w.status["/v1/assignments"] = 500
	if c := w.say(t, "/tugas"); !strings.Contains(c.text, "Gagal mengambil") {
		t.Errorf("api down = %s", c.text)
	}
}

func TestUnlinkedAndOutageAreDifferent(t *testing.T) {
	w := setup(t)
	for status, want := range map[int]string{404: "belum terhubung", 500: "Server sedang bermasalah"} {
		w.status["/internal/users/by-telegram/7"] = status
		for _, command := range []string{"/tugas", "/status", "/selesai a"} {
			if c := w.say(t, command); !strings.Contains(c.text, want) {
				t.Errorf("%d %s = %s", status, command, c.text)
			}
		}
		for _, data := range []string{"filter:all", "detail:a", "done:a"} {
			calls := w.tap(data, "")
			if last := calls[len(calls)-1]; !strings.Contains(last.text, want) {
				t.Errorf("%d %s = %+v", status, data, calls)
			}
		}
	}
}

func TestCompleteCommand(t *testing.T) {
	w := setup(t)
	if c := w.say(t, "/selesai"); !strings.Contains(c.text, "Pakai:") {
		t.Errorf("no id = %s", c.text)
	}
	if c := w.say(t, "/selesai a1"); !strings.Contains(c.text, "ditandai selesai") || w.posted[0] != `{"assignment_id":"a1"}` {
		t.Errorf("reply = %s, posted = %v", c.text, w.posted)
	}
	for status, want := range map[int]string{404: "tidak ditemukan", 400: "Classroom", 503: "bermasalah"} {
		w.status["/v1/assignments/complete"] = status
		if c := w.say(t, "/selesai a1"); !strings.Contains(c.text, want) {
			t.Errorf("%d = %s", status, c.text)
		}
	}
}

func TestStatusCommand(t *testing.T) {
	w := setup(t)
	w.replies["/internal/users/u1"] = `{"name":"A_b","telegram_enabled":true,"morning_briefing":true,"muted_courses":"[\"X*\"]"}`
	c := w.say(t, "/status")
	for _, want := range []string{`Nama: A\_b`, "terhubung ✅", `\[24,12,6,1]`, `\["X\*"]`, "Class code: -"} {
		if !strings.Contains(c.text, want) {
			t.Errorf("missing %q in %s", want, c.text)
		}
	}
	w.replies["/internal/users/u1"] = `{"class_code":"RA"}`
	if c := w.say(t, "/status"); !strings.Contains(c.text, "nonaktif ❌") || !strings.Contains(c.text, "Class code: RA") {
		t.Errorf("status = %s", c.text)
	}
	w.status["/internal/users/u1"] = 500
	if c := w.say(t, "/status"); !strings.Contains(c.text, "Gagal mengambil status") {
		t.Errorf("api down = %s", c.text)
	}
}

func TestCallbackNavigation(t *testing.T) {
	w := setup(t)
	var items []client.Assignment
	for i := 0; i < 12; i++ {
		items = append(items, task(fmt.Sprintf("n%02d", i), time.Duration(i+1)*time.Hour))
	}
	w.tasks(items...)
	for data, want := range map[string]string{"page:1:all": "hal 2/3", "page:99:all": "hal 3/3", "page:-4:": "hal 1/3", "filter:": "hal 1/3", "filter:week": "7 Hari"} {
		calls := w.tap(data, "")
		if len(calls) != 2 || calls[0].method != "answerCallbackQuery" || calls[1].method != "editMessageText" || !strings.Contains(calls[1].text, want) {
			t.Errorf("%s = %+v", data, calls)
		}
	}
	for _, data := range []string{"noop", "", "page:x:all"} {
		if calls := w.tap(data, ""); len(calls) != 1 || calls[0].method != "answerCallbackQuery" {
			t.Errorf("%q = %+v", data, calls)
		}
	}
	w.bot.handleCallback(&tgbotapi.CallbackQuery{ID: "q", Data: "filter:all"})
	if calls := w.take(); len(calls) != 1 {
		t.Errorf("a callback without a message = %+v", calls)
	}
}

func TestDetailCallback(t *testing.T) {
	w := setup(t)
	moodle, classroom := task("m", time.Hour), task("g", time.Hour)
	moodle.URL, classroom.Source = ptr("https://m.test/x"), "google_classroom"
	w.tasks(moodle, classroom)
	calls := w.tap("detail:m", "")
	if c := calls[1]; !strings.Contains(c.text, "Detail Tugas") || !strings.Contains(c.markup, "done:m") || !strings.Contains(c.markup, "https://m.test/x") {
		t.Errorf("moodle = %+v", c)
	}
	if c := w.tap("detail:g", "")[1]; strings.Contains(c.markup, "done:") || !strings.Contains(c.text, "read-only") {
		t.Errorf("classroom = %+v", c)
	}
	if c := w.tap("detail:gone", "")[1]; !strings.Contains(c.text, "tidak ditemukan") {
		t.Errorf("gone = %+v", c)
	}
	w.bot.sendDetail(7, 0, "m")
	if c := w.take(); len(c) != 1 || c[0].method != "sendMessage" {
		t.Errorf("without a message to edit = %+v", c)
	}
	w.status["/v1/assignments"] = 500
	if c := w.tap("detail:m", "")[1]; !strings.Contains(c.text, "bermasalah") {
		t.Errorf("api down = %+v", c)
	}
}

func TestDoneCallback(t *testing.T) {
	w := setup(t)
	classroom := task("g", time.Hour)
	classroom.Source = "google_classroom"
	items := []client.Assignment{classroom}
	for i := 0; i < 7; i++ {
		items = append(items, task(fmt.Sprintf("m%d", i), time.Duration(i+1)*time.Minute))
	}
	w.tasks(items...)

	if calls := w.tap("done:g", "Daftar Tugas"); len(calls) != 1 || !strings.Contains(calls[0].text, "read-only") || len(w.posted) != 0 {
		t.Errorf("classroom = %+v, posted %v", calls, w.posted)
	}
	// The list stays on the page and filter the user was looking at.
	for text, want := range map[string]string{
		"📚 Daftar Tugas\n — hal 2/2": "hal 2/2", "📅 Tugas Hari Ini s/d Besok\n — hal 1/2": "Hari Ini", "🗓️ Tugas 7 Hari ke Depan": "7 Hari",
	} {
		calls := w.tap("done:m1", text)
		if len(calls) != 2 || calls[1].method != "editMessageText" || !strings.Contains(calls[1].text, want) {
			t.Errorf("%q = %+v", text, calls)
		}
	}
	if calls := w.tap("done:m1", "Detail"); len(calls) != 2 || calls[1].method != "sendMessage" {
		t.Errorf("from the detail view = %+v", calls)
	}
	w.status["/v1/assignments/complete"] = 500
	if calls := w.tap("done:m1", "Daftar Tugas"); len(calls) != 1 || !strings.Contains(calls[0].text, "Gagal") {
		t.Errorf("api down = %+v", calls)
	}
}

func TestEditFallbacks(t *testing.T) {
	w := setup(t)
	markup := tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(tgbotapi.NewInlineKeyboardButtonData("a", "b")))
	methods := func(m *tgbotapi.InlineKeyboardMarkup) string {
		w.bot.editMessage(7, 5, "x", m)
		out := ""
		for _, c := range w.take() {
			out += c.method + " "
		}
		return out
	}
	w.refuse["editMessageText"] = "Bad Request: message is not modified"
	if got := methods(&markup); got != "editMessageText editMessageReplyMarkup " {
		t.Errorf("unchanged = %s", got)
	}
	if got := methods(nil); got != "editMessageText " {
		t.Errorf("unchanged without buttons = %s", got)
	}
	w.refuse["editMessageText"] = "Bad Request: message can't be edited"
	if got := methods(&markup); got != "editMessageText sendMessage " {
		t.Errorf("too old = %s", got)
	}
}

func TestKeyboard(t *testing.T) {
	if buildAssignmentsKeyboard(nil, 0, 0, "all") != nil {
		t.Error("no tasks, no buttons")
	}
	var items []client.Assignment
	for i := 0; i < 11; i++ {
		items = append(items, task(fmt.Sprint("i", i), time.Hour))
	}
	items[5].Source = "google_classroom"
	items[6].URL = ptr("javascript:alert(1)")
	flat := func(page int, filter string) string {
		var sb strings.Builder
		for _, row := range buildAssignmentsKeyboard(items, page, 3, filter).InlineKeyboard {
			for _, b := range row {
				sb.WriteString(b.Text)
				if b.CallbackData != nil {
					sb.WriteString("=" + *b.CallbackData)
				}
				sb.WriteString(";")
			}
		}
		return sb.String()
	}
	middle := flat(1, "week")
	for _, want := range []string{"• 🗓️ Minggu •", "page:0:week", "page:2:week", "2/3=noop", "🔍 6. Detail=detail:i5", "✅ 7=done:i6"} {
		if !strings.Contains(middle, want) {
			t.Errorf("missing %q in %s", want, middle)
		}
	}
	if strings.Contains(middle, "done:i5") || strings.Contains(middle, "Buka") {
		t.Errorf("Classroom tasks have no done button, bad links no button: %s", middle)
	}
	if first := flat(0, "all"); strings.Contains(first, "Prev") || !strings.Contains(first, "• 📚 Semua •") {
		t.Errorf("first = %s", first)
	}
	if last := flat(2, "today"); strings.Contains(last, "Next") || !strings.Contains(last, "• 📅 Hari Ini •") {
		t.Errorf("last = %s", last)
	}
}
