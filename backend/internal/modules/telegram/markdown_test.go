package telegram

import "testing"

// TestEscapeMarkdownPreventsParseFailure covers the four send sites where an
// unescaped underscore/asterisk/bracket in an LMS-provided title made Telegram
// reject the whole message, silently dropping the notification.
func TestEscapeMarkdownPreventsParseFailure(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"Tugas_1", `Tugas\_1`},
		{"UTS *Kalkulus*", `UTS \*Kalkulus\*`},
		{"pakai `code`", "pakai \\`code\\`"},
		{"[link]", `\[link]`}, // "]" cannot be escaped in legacy Markdown
		{"Judul normal", "Judul normal"},
		{"", ""},
	}

	for _, tc := range tests {
		if got := escapeMarkdown(tc.in); got != tc.want {
			t.Fatalf("escapeMarkdown(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
