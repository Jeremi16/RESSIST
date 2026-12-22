package moodle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
)

func str(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func icsEvent(uid, title string, deadline time.Time, extra ...string) string {
	lines := append([]string{"BEGIN:VEVENT", "UID:" + uid, "SUMMARY:" + title, "DTEND:" + deadline.UTC().Format("20060102T150405Z")}, extra...)
	return strings.Join(append(lines, "END:VEVENT"), "\r\n") + "\r\n"
}

func TestParseMoodleEvents(t *testing.T) {
	now := time.Now()
	raw := icsEvent("2", "Tugas 2 is due", now.Add(48*time.Hour), "CATEGORIES:Kalkulus", "URL:https://moodle.test/2") +
		icsEvent("1", "[RA] Tugas 1", now.Add(24*time.Hour), `DESCRIPTION:lihat (https://moodle.test/1)\nok`, "URL:javascript:alert(1)") +
		icsEvent("past", "Lewat", now.Add(-time.Hour)) +
		icsEvent("far", "Jauh", now.Add(61*24*time.Hour)) +
		"BEGIN:VEVENT\r\nSUMMARY:Tanpa tanggal\r\nEND:VEVENT\r\n"

	got := New().ParseMoodleEvents(raw, &models.User{})
	if len(got) != 2 || got[0].ExternalID != "1" || got[1].ExternalID != "2" {
		t.Fatalf("records = %+v", got)
	}
	if got[0].Course != "Umum" || deref(got[0].ClassCode) != "RA" || got[0].URL != nil {
		t.Errorf("first = %+v (url %s)", got[0], deref(got[0].URL))
	}
	if got[1].Title != "Tugas 2" || got[1].Course != "Kalkulus" || deref(got[1].URL) != "https://moodle.test/2" || got[1].Description != nil {
		t.Errorf("second = %+v", got[1])
	}
}

func TestParseMoodleEventsUsesURLFromDescription(t *testing.T) {
	raw := icsEvent("1", "T", time.Now().Add(time.Hour), `DESCRIPTION:Kumpul di <https://moodle.test/a?id=1>\, ya`)
	got := New().ParseMoodleEvents(raw, &models.User{})
	if len(got) != 1 || deref(got[0].URL) != "https://moodle.test/a?id=1" {
		t.Fatalf("records = %+v", got)
	}
}

func TestParseMoodleEventsClassPrecedence(t *testing.T) {
	at := time.Now().Add(time.Hour)
	raw := icsEvent("a", "Tugas (RA)", at) + icsEvent("b", "Tugas (RB)", at) + icsEvent("umum", "Tugas", at)
	count := func(u models.User) int { return len(New().ParseMoodleEvents(raw, &u)) }

	if got := count(models.User{ClassCode: str(`["RA"]`)}); got != 2 {
		t.Errorf("global class: %d events, want 2", got)
	}
	// With a per-course filter the global class no longer applies, so the
	// class it asks for has to be stored.
	if got := count(models.User{ClassCode: str(`["RA"]`), CourseClassFilters: `{"Umum":"RB"}`}); got != 3 {
		t.Errorf("per-course filter: %d events, want 3", got)
	}
}

func TestShouldIncludeForUserClass(t *testing.T) {
	tests := []struct {
		assignment, user *string
		want             bool
	}{
		{str("RA"), nil, true},
		{str("RA"), str(""), true},
		{str("RA"), str("[]"), true},
		{nil, str(`["RB"]`), true},
		{str("ra"), str(`["RA","RB"]`), true},
		{str("RC"), str(`["RA","RB"]`), false},
		{str("RA"), str("RA"), true},
		{str("RB"), str("RA"), false},
	}
	for _, tc := range tests {
		if got := ShouldIncludeForUserClass(tc.assignment, tc.user); got != tc.want {
			t.Errorf("(%s, %s) = %v, want %v", deref(tc.assignment), deref(tc.user), got, tc.want)
		}
	}
}

func TestGetEventDeadline(t *testing.T) {
	start, end := time.Unix(100, 0), time.Unix(200, 0)
	if got := GetEventDeadline(MoodleCalendarEvent{Start: start, End: end}); !got.Equal(end) {
		t.Errorf("got %v", got)
	}
	if got := GetEventDeadline(MoodleCalendarEvent{Start: start}); !got.Equal(start) {
		t.Errorf("got %v", got)
	}
}

func TestIsValidDeadlineBounds(t *testing.T) {
	now := time.Unix(1000, 0)
	cutoff := time.Unix(2000, 0)
	for at, want := range map[time.Time]bool{
		{}: false, now: false, now.Add(1): true, cutoff.Add(-1): true, cutoff: false,
	} {
		if got := IsValidDeadline(at, now, cutoff); got != want {
			t.Errorf("%v = %v, want %v", at, got, want)
		}
	}
}

func TestExtractMoodleURLFromDescription(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "tanpa tautan": "", "www.moodle.test": "",
		`buka "HTTPS://Moodle.test/a", lalu http://b.test`: "HTTPS://Moodle.test/a",
	} {
		if got := ExtractMoodleURLFromDescription(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func TestFetchMoodleAssignments(t *testing.T) {
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "ressist-api/1.0" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := NewWithHTTPClient(srv.Client())
	ctx := context.Background()
	calendarURL := " " + srv.URL + "/calendar/export.ics "
	user := &models.User{MoodleCalendarURL: &calendarURL}

	status, body = 200, icsEvent("1", "T", time.Now().Add(time.Hour))
	if got, err := c.FetchMoodleAssignments(ctx, user); err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	status, body = 403, "Invalid authentication"
	if _, err := c.FetchMoodleAssignments(ctx, user); err == nil || !strings.Contains(err.Error(), "status=403") {
		t.Fatalf("err = %v", err)
	}
	status, body = 200, strings.Repeat("x", maxCalendarBytes+1)
	if _, err := c.FetchMoodleAssignments(ctx, user); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("err = %v", err)
	}
	if _, err := c.FetchMoodleAssignments(ctx, &models.User{}); err == nil {
		t.Fatal("missing URL must fail")
	}
	// The production client must refuse the same loopback address.
	if _, err := New().FetchMoodleCalendar(ctx, srv.URL); err == nil || !strings.Contains(err.Error(), "egress blocked") {
		t.Fatalf("loopback reached: %v", err)
	}
}

func TestRedirectPolicy(t *testing.T) {
	req := func(raw string) *http.Request {
		r, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if err := outboundClient.CheckRedirect(req("https://moodle.test/a"), nil); err != nil {
		t.Errorf("plain redirect refused: %v", err)
	}
	if err := outboundClient.CheckRedirect(req("https://a@moodle.test/a"), nil); err == nil {
		t.Error("userinfo in a redirect must be refused")
	}
	if err := outboundClient.CheckRedirect(req("https://moodle.test/a"), make([]*http.Request, 3)); err == nil {
		t.Error("redirect chain must be capped")
	}
}
