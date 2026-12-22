package ics

import (
	"sort"
	"strings"
	"time"
)

// MoodleCalendarEvent represents a parsed Moodle ICS calendar event.
type MoodleCalendarEvent struct {
	UID         string
	Title       string
	Course      string
	ClassCode   *string
	Description string
	URL         string
	Start       time.Time
	End         time.Time
}

// maxICSLineBytes caps a single unfolded logical line. RFC 5545 does not
// bound line length, and naive concatenation lets a crafted calendar make the
// parser do quadratic work and allocate without limit.
const maxICSLineBytes = 1 << 20 // 1 MiB

// ParseMoodleICS parses a Moodle ICS export into calendar events, sorted by
// deadline. Events without a title are dropped.
func ParseMoodleICS(raw string) []MoodleCalendarEvent {
	events := make([]MoodleCalendarEvent, 0, 32)
	var current *MoodleCalendarEvent
	// nested counts open components inside the event. A VALARM carries its own
	// UID and DESCRIPTION, which must not overwrite the event's.
	nested := 0

	for _, line := range unfoldLines(raw) {
		name, params, value, ok := splitProperty(line)
		if !ok {
			continue
		}
		component := strings.ToUpper(strings.TrimSpace(value))
		switch {
		case name == "BEGIN" && component == "VEVENT":
			current, nested = &MoodleCalendarEvent{}, 0
		case current == nil:
			// Calendar-level property, or another component such as VTIMEZONE.
		case name == "BEGIN":
			nested++
		case name == "END" && component == "VEVENT":
			if current.Title != "" {
				events = append(events, *current)
			}
			current = nil
		case name == "END":
			if nested > 0 {
				nested--
			}
		case nested == 0:
			applyProperty(current, name, params, value)
		}
	}

	sortEventsByDeadline(events)
	return events
}

// unfoldLines splits the document into logical lines. RFC 5545 3.1: a line
// break followed by one space or tab continues the previous line, and exactly
// that one character is removed. Whitespace before the break is content.
func unfoldLines(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	physical := strings.Split(strings.ReplaceAll(raw, "\r", "\n"), "\n")

	lines := make([]string, 0, len(physical))
	for i := 0; i < len(physical); i++ {
		line := physical[i]
		if i+1 < len(physical) && isContinuation(physical[i+1]) {
			// Build once: `line += ...` recopies the whole prefix on every
			// continuation, which is quadratic in the number of folds.
			var sb strings.Builder
			sb.Grow(len(line) + 64)
			sb.WriteString(line)
			for i+1 < len(physical) && isContinuation(physical[i+1]) {
				// Past the cap the remainder is dropped, not buffered.
				if sb.Len() < maxICSLineBytes {
					sb.WriteString(physical[i+1][1:])
				}
				i++
			}
			line = sb.String()
		}
		if len(line) > maxICSLineBytes {
			line = strings.ToValidUTF8(line[:maxICSLineBytes], "")
		}
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func isContinuation(line string) bool {
	return line != "" && (line[0] == ' ' || line[0] == '\t')
}

// splitProperty splits `NAME;PARAM="a:b":value`. Names are upper-cased because
// iCalendar names are case-insensitive, and a ":" or ";" inside a quoted
// parameter does not end the parameter.
func splitProperty(line string) (name string, params map[string]string, value string, ok bool) {
	inQuote := false
	colon := -1
	var cuts []int
scan:
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQuote = !inQuote
		case ';':
			if !inQuote {
				cuts = append(cuts, i)
			}
		case ':':
			if !inQuote {
				colon = i
				break scan
			}
		}
	}
	if colon <= 0 {
		return "", nil, "", false
	}

	cuts = append(cuts, colon)
	params = make(map[string]string, len(cuts)-1)
	for i := 0; i+1 < len(cuts); i++ {
		key, val, found := strings.Cut(line[cuts[i]+1:cuts[i+1]], "=")
		if found {
			params[strings.ToUpper(strings.TrimSpace(key))] = strings.Trim(strings.TrimSpace(val), `"`)
		}
	}
	return strings.ToUpper(strings.TrimSpace(line[:cuts[0]])), params, line[colon+1:], true
}

func applyProperty(event *MoodleCalendarEvent, name string, params map[string]string, value string) {
	switch name {
	case "UID":
		event.UID = strings.TrimSpace(value)
	case "SUMMARY":
		event.Title = cleanMoodleTitle(unescapeICS(value))
	case "CATEGORIES":
		event.Course = unescapeICS(value)
	case "DESCRIPTION":
		event.Description = unescapeICS(value)
	case "URL":
		event.URL = strings.TrimSpace(value)
	case "DTSTART":
		if t, ok := parseICalDate(value, params["TZID"]); ok {
			event.Start = t
		}
	case "DTEND":
		if t, ok := parseICalDate(value, params["TZID"]); ok {
			event.End = t
		}
	}
}

// sortEventsByDeadline sorts events by deadline (End time, fallback to Start).
func sortEventsByDeadline(events []MoodleCalendarEvent) {
	deadline := func(e MoodleCalendarEvent) time.Time {
		if e.End.IsZero() {
			return e.Start
		}
		return e.End
	}
	sort.SliceStable(events, func(i, j int) bool {
		return deadline(events[i]).Before(deadline(events[j]))
	})
}

// icsUnescaper resolves TEXT escapes in a single pass, so an escaped backslash
// followed by "n" stays a backslash and an "n".
var icsUnescaper = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";")

func unescapeICS(value string) string {
	return strings.TrimSpace(icsUnescaper.Replace(value))
}

// cleanMoodleTitle removes the 'is due' suffix from Moodle assignment titles.
func cleanMoodleTitle(title string) string {
	const suffix = " is due"
	if len(title) >= len(suffix) && strings.EqualFold(title[len(title)-len(suffix):], suffix) {
		title = title[:len(title)-len(suffix)]
	}
	return strings.TrimSpace(title)
}

// wib is the zone of the campus Moodle. It applies to times that carry neither
// a "Z" nor a usable TZID; the server's own zone is UTC in production, which
// would move those deadlines by seven hours.
var wib = time.FixedZone("WIB", 7*3600)

func parseICalDate(raw, tzid string) (time.Time, bool) {
	value := strings.TrimSpace(raw)
	if t, err := time.Parse("20060102T150405Z", value); err == nil {
		return t, true
	}

	loc := wib
	if tzid = strings.TrimSpace(tzid); tzid != "" {
		if zone, err := time.LoadLocation(tzid); err == nil {
			loc = zone
		}
	}
	for _, layout := range []string{"20060102T150405", "20060102"} {
		if t, err := time.ParseInLocation(layout, value, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
