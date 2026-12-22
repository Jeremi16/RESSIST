package urlutil

import "testing"

func TestJoin(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"https://a.test/", "/login"}:      "https://a.test/login",
		{"https://a.test", "login?x=1"}:    "https://a.test/login?x=1",
		{" https://a.test// ", " /login "}: "https://a.test/login",
		{"https://a.test/", " "}:           "https://a.test",
	} {
		if got := Join(in[0], in[1]); got != want {
			t.Errorf("Join(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestIsLikelyMoodleCalendarURL(t *testing.T) {
	for in, want := range map[string]bool{
		"https://m.test/calendar/export_execute.php?userid=1": true,
		"https://m.test/CALENDAR/Export":                      true,
		"https://m.test/x.ICS":                                true,
		"https://m.test/?authtoken=a&userid=1":                true,
		"https://m.test/?authtoken=a":                         false,
		"https://m.test/course":                               false,
		"https://m.test/?file=.ics":                           false,
		"://":                                                 false,
	} {
		if got := IsLikelyMoodleCalendarURL(in); got != want {
			t.Errorf("%q = %v", in, got)
		}
	}
}
