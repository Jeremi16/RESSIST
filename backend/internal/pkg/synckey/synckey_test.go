package synckey

import "testing"

func TestBuild(t *testing.T) {
	tests := []struct{ provider, id, course, title, want string }{
		{"moodle", " 123@itera ", "A", "B", "moodle:123@itera"},
		{"moodle", "", " Kalkulus  I ", "Tugas  1", "moodle:kalkulus i:tugas 1"},
		{"google_classroom", "  ", "", "", "google_classroom::"},
	}
	for _, tc := range tests {
		if got := Build(tc.provider, tc.id, tc.course, tc.title); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	if Build("moodle", "1", "", "") == Build("google_classroom", "1", "", "") {
		t.Error("providers must not share keys")
	}
}
