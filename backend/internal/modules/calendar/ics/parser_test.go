package ics

import (
	"strings"
	"testing"
	"time"
)

// TestParseMoodleICSParameterisedSummary covers the bug where a SUMMARY with
// parameters did not match the raw "SUMMARY:" prefix, leaving Title empty —
// and an event with an empty title is dropped entirely.
func TestParseMoodleICSParameterisedSummary(t *testing.T) {
	raw := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT",
		"UID:abc-123",
		"SUMMARY;LANGUAGE=en:UTS Kalkulus",
		"CATEGORIES;LANGUAGE=en:MAT101",
		"DTSTART:20300101T090000Z",
		"DTEND:20300101T110000Z",
		"END:VEVENT",
		"END:VCALENDAR",
	}, "\r\n")

	events := ParseMoodleICS(raw)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d (parameterised SUMMARY was likely dropped)", len(events))
	}
	if events[0].Title != "UTS Kalkulus" {
		t.Fatalf("title = %q, want %q", events[0].Title, "UTS Kalkulus")
	}
	if events[0].Course != "MAT101" {
		t.Fatalf("course = %q, want %q", events[0].Course, "MAT101")
	}
	if events[0].UID != "abc-123" {
		t.Fatalf("uid = %q", events[0].UID)
	}
}

// TestParseMoodleICSPlainSummary ensures the parameterless form still works.
func TestParseMoodleICSPlainSummary(t *testing.T) {
	raw := strings.Join([]string{
		"BEGIN:VEVENT",
		"UID:x1",
		"SUMMARY:Tugas_1",
		"CATEGORIES:IF2233",
		"DTEND:20300101T110000Z",
		"END:VEVENT",
	}, "\r\n")

	events := ParseMoodleICS(raw)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Title != "Tugas_1" {
		t.Fatalf("title = %q", events[0].Title)
	}
}

// TestParseMoodleICSFoldedLine verifies RFC 5545 line unfolding.
func TestParseMoodleICSFoldedLine(t *testing.T) {
	raw := strings.Join([]string{
		"BEGIN:VEVENT",
		"UID:x2",
		"SUMMARY:Tugas yang sangat pan",
		" jang sekali",
		"DTEND:20300101T110000Z",
		"END:VEVENT",
	}, "\r\n")

	events := ParseMoodleICS(raw)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Title != "Tugas yang sangat panjang sekali" {
		t.Fatalf("unfolded title = %q", events[0].Title)
	}
}

// TestParseMoodleICSHugeFoldedLineIsBounded ensures a pathological folded line
// cannot grow without limit.
func TestParseMoodleICSHugeFoldedLineIsBounded(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("BEGIN:VEVENT\r\nUID:x3\r\nSUMMARY:")
	for i := 0; i < 200000; i++ {
		sb.WriteString("\r\n aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	}
	sb.WriteString("\r\nDTEND:20300101T110000Z\r\nEND:VEVENT\r\n")

	// Must terminate and stay within the cap rather than allocating unbounded.
	events := ParseMoodleICS(sb.String())
	for _, e := range events {
		if len(e.Title) > maxICSLineBytes {
			t.Fatalf("title length %d exceeds cap %d", len(e.Title), maxICSLineBytes)
		}
	}
}

// TestSplitProperty covers parameter handling: a property name that merely
// starts with the target name is not a match, and ":" or ";" inside a quoted
// parameter does not end it.
func TestSplitProperty(t *testing.T) {
	tests := []struct {
		line, name, tzid, value string
		ok                      bool
	}{
		{"SUMMARYX:value", "SUMMARYX", "", "value", true},
		{"summary;LANGUAGE=id:halo", "SUMMARY", "", "halo", true},
		{"SUMMARY:a:b;c", "SUMMARY", "", "a:b;c", true},
		{`DTSTART;X="a;b:c";TZID="Asia/Jakarta":2030`, "DTSTART", "Asia/Jakarta", "2030", true},
		{"SUMMARY:", "SUMMARY", "", "", true},
		{"tanpa titik dua", "", "", "", false},
		{":tanpa nama", "", "", "", false},
		{`X;P="tak ditutup:nilai`, "", "", "", false},
	}
	for _, tc := range tests {
		name, params, value, ok := splitProperty(tc.line)
		if name != tc.name || params["TZID"] != tc.tzid || value != tc.value || ok != tc.ok {
			t.Errorf("splitProperty(%q) = %q %v %q %v", tc.line, name, params, value, ok)
		}
	}
}

func parseOne(t *testing.T, lines ...string) MoodleCalendarEvent {
	t.Helper()
	doc := append(append([]string{"BEGIN:VCALENDAR", "BEGIN:VEVENT"}, lines...), "END:VEVENT", "END:VCALENDAR")
	events := ParseMoodleICS(strings.Join(doc, "\r\n"))
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	return events[0]
}

func TestUnfoldingKeepsSpaceAtTheBreak(t *testing.T) {
	if got := parseOne(t, "SUMMARY:Tugas ", " Besar").Title; got != "Tugas Besar" {
		t.Errorf("space before the break lost: %q", got)
	}
	if got := parseOne(t, "SUMMARY:Tugas", "  Besar").Title; got != "Tugas Besar" {
		t.Errorf("only one leading space may be removed: %q", got)
	}
	if got := parseOne(t, "SUMMARY:Tu", "\tgas").Title; got != "Tugas" {
		t.Errorf("tab continuation: %q", got)
	}
}

func TestNestedComponentDoesNotOverwriteEvent(t *testing.T) {
	e := parseOne(t,
		"UID:event-uid", "SUMMARY:Tugas", "DESCRIPTION:Isi tugas",
		"BEGIN:VALARM", "UID:alarm-uid", "DESCRIPTION:Reminder", "SUMMARY:Alarm", "END:VALARM",
		"URL:https://moodle.test/1",
	)
	if e.UID != "event-uid" || e.Description != "Isi tugas" || e.Title != "Tugas" {
		t.Errorf("alarm leaked into the event: %+v", e)
	}
	if e.URL != "https://moodle.test/1" {
		t.Errorf("property after the alarm lost: %q", e.URL)
	}
}

func TestPropertiesOutsideEventsAreIgnored(t *testing.T) {
	raw := "BEGIN:VCALENDAR\nSUMMARY:kalender\nBEGIN:VTIMEZONE\nDTSTART:19700101T000000\nEND:VTIMEZONE\nEND:VCALENDAR"
	if got := ParseMoodleICS(raw); got == nil || len(got) != 0 {
		t.Fatalf("got %#v", got)
	}
	if got := ParseMoodleICS(""); got == nil || len(got) != 0 {
		t.Fatalf("empty input = %#v", got)
	}
	// Events that are untitled or never closed are dropped.
	if got := ParseMoodleICS("BEGIN:VEVENT\nUID:1\nEND:VEVENT\nBEGIN:VEVENT\nSUMMARY:x"); len(got) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestUnescapeICS(t *testing.T) {
	tests := []struct{ in, want string }{
		{`a\, b\; c`, "a, b; c"},
		{`baris 1\nbaris 2\Nbaris 3`, "baris 1\nbaris 2\nbaris 3"},
		{`C:\\new`, `C:\new`},
		{` spasi `, "spasi"},
	}
	for _, tc := range tests {
		if got := unescapeICS(tc.in); got != tc.want {
			t.Errorf("unescapeICS(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCleanMoodleTitle(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Tugas 1 is due", "Tugas 1"},
		{"Tugas 1 IS DUE", "Tugas 1"},
		{"Tugas is due besok", "Tugas is due besok"},
		{"is due", "is due"},
		{" is due", ""},
		{"", ""},
	}
	for _, tc := range tests {
		if got := cleanMoodleTitle(tc.in); got != tc.want {
			t.Errorf("cleanMoodleTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDatesHonourTheirZone(t *testing.T) {
	// The server zone must not matter: production runs in UTC.
	previous := time.Local
	time.Local = time.FixedZone("elsewhere", -5*3600)
	defer func() { time.Local = previous }()

	tests := []struct{ line, want string }{
		{"DTEND:20300101T165900Z", "2030-01-01T16:59:00Z"},
		{"DTEND;TZID=Asia/Jakarta:20300101T235900", "2030-01-01T16:59:00Z"},
		{`DTEND;TZID="Asia/Makassar":20300101T235900`, "2030-01-01T15:59:00Z"},
		{"DTEND;TZID=SE Asia Standard Time:20300101T235900", "2030-01-01T16:59:00Z"},
		{"DTEND:20300101T235900", "2030-01-01T16:59:00Z"},
		{"DTEND;VALUE=DATE:20300102", "2030-01-01T17:00:00Z"},
	}
	for _, tc := range tests {
		got := parseOne(t, "SUMMARY:x", tc.line).End.UTC().Format(time.RFC3339)
		if got != tc.want {
			t.Errorf("%s = %s, want %s", tc.line, got, tc.want)
		}
	}
	for _, bad := range []string{"DTEND:", "DTEND:besok", "DTEND:20301301T000000Z"} {
		if e := parseOne(t, "SUMMARY:x", bad); !e.End.IsZero() {
			t.Errorf("%s parsed as %v", bad, e.End)
		}
	}
}

func TestEventsAreSortedByDeadline(t *testing.T) {
	raw := strings.Join([]string{
		"BEGIN:VEVENT", "SUMMARY:C", "DTSTART:20300101T000000Z", "DTEND:20300103T000000Z", "END:VEVENT",
		"BEGIN:VEVENT", "SUMMARY:B", "DTSTART:20300102T000000Z", "END:VEVENT",
		"BEGIN:VEVENT", "SUMMARY:A", "DTEND:20300101T000000Z", "END:VEVENT",
	}, "\n")
	var titles string
	for _, e := range ParseMoodleICS(raw) {
		titles += e.Title
	}
	if titles != "ABC" {
		t.Fatalf("order = %s, want ABC", titles)
	}
}
