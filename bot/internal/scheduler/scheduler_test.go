package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jeremi16/ressist-bot/internal/client"
	"github.com/jeremi16/ressist-bot/internal/markdown"
)

type fixture struct {
	*Scheduler
	sent   map[int64][]string
	marked []string
	fail   int64 // chat whose deliveries fail
}

func setup(t *testing.T, replies map[string]string) *fixture {
	t.Helper()
	f := &fixture{sent: map[int64][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Path
		if h := r.URL.Query().Get("hours_before"); h != "" {
			key += "?" + h
		}
		if user := r.Header.Get("X-Act-As-User"); user != "" {
			key += "@" + user
		}
		if key == "/internal/scheduler/mark-sent" {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.marked = append(f.marked, body["assignment_id"]+":"+body["key"])
		}
		reply, ok := replies[key]
		if !ok {
			w.WriteHeader(500)
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	f.Scheduler = New(client.New(srv.URL, "t"), func(chatID int64, text string) error {
		if chatID == f.fail {
			return errors.New("blocked by user")
		}
		f.sent[chatID] = append(f.sent[chatID], text)
		return nil
	})
	return f
}

func TestReminders(t *testing.T) {
	due := time.Now().Add(6 * time.Hour).Format(time.RFC3339)
	row := func(id, chat, extra string) string {
		return fmt.Sprintf(`{"id":%q,"user_id":"u","title":%q,"course":"C","deadline":%q,"telegram_chat_id":%s%s}`, id, "T-"+id, due, chat, extra)
	}
	f := setup(t, map[string]string{
		"/internal/scheduler/due?6": "[" + strings.Join([]string{
			row("default", `"1"`, ``),
			row("selected", `"2"`, `,"reminder_hours":"[6]"`),
			row("notselected", `"3"`, `,"reminder_hours":"[24]"`),
			row("none", `"4"`, `,"reminder_hours":"[]"`),
			row("already", `"5"`, `,"reminders_sent":"24h,6h"`),
			row("done", `"6"`, `,"completed":true`),
			row("nochat", `null`, ``),
			row("badchat", `"abc"`, ``),
			row("blocked", `"9"`, ``),
			row("group", `"-100"`, ``),
		}, ",") + "]",
		"/internal/scheduler/mark-sent": `{}`,
	})
	f.fail = 9
	f.sendReminders(6)

	var chats []int
	for id := range f.sent {
		chats = append(chats, int(id))
	}
	sort.Ints(chats)
	if got := fmt.Sprint(chats); got != "[-100 1 2]" {
		t.Errorf("chats = %s", got)
	}
	// An undelivered reminder stays unmarked, so the next tick retries it.
	if got := fmt.Sprint(f.marked); got != "[default:6h selected:6h group:6h]" {
		t.Errorf("marked = %s", got)
	}

	f.sendReminders(24) // API error
	if len(f.sent) != 3 {
		t.Error("an API error must send nothing")
	}
}

func TestSendAllRemindersCoversEveryBucket(t *testing.T) {
	replies := map[string]string{"/internal/scheduler/mark-sent": `{}`}
	for _, h := range []int{24, 12, 6, 3, 1} {
		replies[fmt.Sprintf("/internal/scheduler/due?%d", h)] =
			fmt.Sprintf(`[{"id":"a%d","telegram_chat_id":"1","reminder_hours":"[24,12,6,3,1]","deadline":"2030-01-01T00:00:00Z"}]`, h)
	}
	f := setup(t, replies)
	f.sendAllReminders()
	if got := fmt.Sprint(f.marked); got != "[a24:24h a12:12h a6:6h a3:3h a1:1h]" {
		t.Errorf("marked = %s", got)
	}
}

func TestMorningBriefing(t *testing.T) {
	soon := time.Now().Add(time.Hour).Format(time.RFC3339)
	f := setup(t, map[string]string{
		"/internal/scheduler/briefing-candidates": `{"users":[{"id":"busy","name":"Ani_1","telegram_chat_id":"1"},{"id":"free","name":"Budi","telegram_chat_id":"2"},
			{"id":"nochat","name":"X"},{"id":"broken","name":"Y","telegram_chat_id":"3"}]}`,
		"/v1/assignments@busy": fmt.Sprintf(`[{"title":"Buka","course":"C","deadline":%q},{"title":"Lewat","status":"missed","deadline":%q}]`, soon, soon),
		"/v1/assignments@free": `[]`,
	})
	f.sendMorningBriefing()
	if len(f.sent) != 2 || len(f.sent[3]) != 0 {
		t.Fatalf("sent = %v", f.sent)
	}
	if text := f.sent[1][0]; !strings.Contains(text, "Buka") || strings.Contains(text, "Lewat") || !strings.Contains(text, "*Selamat Pagi, Ani_1!*") {
		t.Errorf("busy = %s", text)
	}
	if text := f.sent[2][0]; !strings.Contains(text, "Semua tugas sudah selesai") {
		t.Errorf("free = %s", text)
	}

	down := setup(t, nil)
	down.sendMorningBriefing()
	if len(down.sent) != 0 {
		t.Error("an API error must send nothing")
	}
}

func TestDueForBriefing(t *testing.T) {
	// 23:30 UTC on the 10th is 06:30 WIB on the 11th.
	now := time.Date(2030, 1, 10, 23, 30, 0, 0, time.UTC)
	at := func(day, hour, minute int) time.Time { return time.Date(2030, 1, day, hour, minute, 0, 0, wib) }
	got := ""
	for _, a := range dueForBriefing([]client.Assignment{
		{Title: "a", Deadline: at(11, 5, 45)},
		{Title: "b", Deadline: at(11, 5, 0)},
		{Title: "c", Deadline: at(12, 23, 59)},
		{Title: "d", Deadline: at(13, 0, 0)},
		{Title: "e", Deadline: at(11, 9, 0), Completed: true},
		{Title: "f", Deadline: at(11, 9, 0), Status: "missed"},
	}, now) {
		got += a.Title
	}
	if got != "ac" {
		t.Errorf("due = %s, want ac", got)
	}
}

func TestIsReminderHourSelected(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		hours int
		want  bool
	}{
		{"", 24, true}, {"", 1, true}, {"", 3, false},
		{"[24, 6]", 6, true}, {`["24","6"]`, 24, true}, {"[24]", 2, false}, {"[12]", 1, false},
		{"[]", 24, false}, {"24,6", 6, true}, {"garbage", 6, false},
	} {
		if got := isReminderHourSelected(tc.raw, tc.hours); got != tc.want {
			t.Errorf("%q %d = %v", tc.raw, tc.hours, got)
		}
	}
}

func TestContainsReminder(t *testing.T) {
	if !containsReminder("24h, 6h", "6h") || containsReminder("16h", "6h") || containsReminder("", "6h") {
		t.Error("keys must match exactly")
	}
}

func TestBuildBriefingFitsTelegram(t *testing.T) {
	course := strings.Repeat("_", 400)
	items := make([]client.Assignment, 60)
	for i := range items {
		items[i] = client.Assignment{Title: "Tugas *penting* [RA] 📚", Course: &course, Deadline: time.Now()}
	}
	text := buildBriefing("Ani", items, time.Now())
	if n := markdown.Units(text); n > 4096 {
		t.Errorf("%d units, Telegram allows 4096", n)
	}
	if !strings.Contains(text, "tugas lainnya") || !strings.HasSuffix(text, detailLink) {
		t.Error("a shortened list must say so and keep its footer")
	}
	if text := buildBriefing("A", []client.Assignment{{Title: "T"}}, time.Now()); !strings.Contains(text, "📖 N/A") {
		t.Errorf("missing course = %s", text)
	}
}

func TestBuildReminder(t *testing.T) {
	now := time.Date(2030, 1, 10, 10, 0, 0, 0, wib)
	text := buildReminder("Tugas_1 *x*", "K[1]", now.Add(6*time.Hour), now)
	for _, want := range []string{"⚠️", `Tugas\_1 \*x\*`, `K\[1]`, "Thursday, 10 Jan 2030 16:00 WIB\n", "6 jam"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	for in, emoji := range map[time.Duration]string{time.Hour: "🚨", 12 * time.Hour: "⚠️", 24 * time.Hour: "📌"} {
		if got := buildReminder("t", "c", now.Add(in), now); !strings.HasPrefix(got, emoji) {
			t.Errorf("%v = %.10s, want %s", in, got, emoji)
		}
	}
}

func TestReminderDayLabel(t *testing.T) {
	now := time.Date(2030, 1, 10, 10, 0, 0, 0, wib)
	for _, tc := range []struct {
		due  time.Time
		want string
	}{
		{time.Date(2030, 1, 12, 0, 0, 0, 0, wib), "Hari ini"},
		{time.Date(2030, 1, 11, 9, 0, 0, 0, wib), "besok"},
		{time.Date(2030, 1, 11, 0, 0, 0, 0, wib), "14 jam"},
		{now.Add(6 * time.Hour), "6 jam"},
		{now.Add(59 * time.Minute), "59 menit"},
		{now.Add(-time.Hour), "0 jam"},
		{now.Add(50 * time.Hour), "50 jam"},
	} {
		if got := reminderDayLabel(tc.due, now); got != tc.want {
			t.Errorf("%v = %q, want %q", tc.due, got, tc.want)
		}
	}
}

func TestStartStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := New(nil, nil).Start(ctx); err != nil {
		t.Error(err)
	}
}
