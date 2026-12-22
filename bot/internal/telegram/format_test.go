package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/jeremi16/ressist-bot/internal/client"
)

func TestFormatting(t *testing.T) {
	now := time.Date(2030, 1, 10, 10, 0, 0, 0, wib)
	a := client.Assignment{ID: "id_1", Title: "A*b_c", Course: ptr("K_1"), ClassCode: ptr(" R`A "), Source: "moodle", Deadline: now.Add(2 * time.Hour)}
	list := formatAssignmentListPaged("X", []client.Assignment{a}, 9, now)
	for _, want := range []string{`🚨 *1. A*\**b_c*`, `📖 K\_1 · ` + "`R'A`", "`id_1`", "Thursday, 10 Jan 12:00 (2 jam)", "hal 1/1"} {
		if !strings.Contains(list, want) {
			t.Errorf("missing %q in %s", want, list)
		}
	}
	a.Completed = true
	detail := formatDetail(a, now)
	for _, want := range []string{`*A*\**b_c*`, "12:00 WIB", "Sudah selesai", `*Kelas:* K\_1`} {
		if !strings.Contains(detail, want) {
			t.Errorf("missing %q in %s", want, detail)
		}
	}
}

func TestLongestPageFitsTelegram(t *testing.T) {
	long := strings.Repeat("x", 1000)
	items := make([]client.Assignment, 12)
	for i := range items {
		items[i] = client.Assignment{ID: strings.Repeat("a", 36), Title: long, Course: ptr(long), ClassCode: ptr("RA"), Source: "moodle"}
	}
	// Telegram counts characters after parsing, so markers are not included.
	if n := len([]rune(formatAssignmentListPaged("X", items, 1, time.Now()))); n > 4096 {
		t.Errorf("page has %d characters", n)
	}
}

func TestTimeRemaining(t *testing.T) {
	now := time.Date(2030, 1, 10, 10, 0, 0, 0, wib)
	for _, tc := range []struct {
		due  time.Time
		want string
	}{
		{now.Add(-time.Second), "terlewat"},
		{now.Add(30 * time.Minute), "30 menit"},
		{now.Add(5 * time.Hour), "5 jam"},
		{now.Add(24 * time.Hour), "besok"},
		{now.Add(24*time.Hour + time.Minute), "1 hari"},
		{now.Add(48 * time.Hour), "2 hari"},
		{now.Add(51 * time.Hour), "2 hari 3 jam"},
	} {
		if got := timeRemaining(tc.due, now); got != tc.want {
			t.Errorf("%v = %q, want %q", tc.due.Sub(now), got, tc.want)
		}
	}
	night := time.Date(2030, 1, 10, 23, 30, 0, 0, wib)
	if got := timeRemaining(time.Date(2030, 1, 12, 0, 0, 0, 0, wib), night); got != "Hari ini" {
		t.Errorf("midnight = %q", got)
	}
}

func TestUrgencyEmoji(t *testing.T) {
	now := time.Now()
	for hours, want := range map[int]string{-1: "🚨", 3: "🚨", 4: "⚠️", 12: "⚠️", 24: "⏰", 25: "📌"} {
		if got := urgencyEmoji(now.Add(time.Duration(hours)*time.Hour), now); got != want {
			t.Errorf("%dh = %s", hours, got)
		}
	}
}

func TestEndOfNextDayUsesWIB(t *testing.T) {
	now := time.Date(2030, 1, 31, 20, 0, 0, 0, time.UTC) // 03:00 WIB on 1 Feb
	if got, want := endOfNextDay(now), time.Date(2030, 2, 2, 23, 59, 59, 0, wib); !got.Equal(want) {
		t.Errorf("end = %v, want %v", got, want)
	}
}

func TestWebLink(t *testing.T) {
	for in, want := range map[string]string{" https://a.test/x ": "https://a.test/x", "http://a.test": "http://a.test", "": "", "a.test": "", "ftp://a.test": "", "https://": "", "://": ""} {
		if got := webLink(client.Assignment{URL: &in}); got != want {
			t.Errorf("%q = %q", in, got)
		}
	}
	if webLink(client.Assignment{}) != "" {
		t.Error("nil URL")
	}
}
