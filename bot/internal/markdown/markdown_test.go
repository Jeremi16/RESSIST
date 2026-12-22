package markdown

import (
	"strings"
	"testing"
)

func TestFormatting(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"escape", Escape("a_b*c`d[e]"), "a\\_b\\*c\\`d\\[e]"},
		{"bold plain", Bold("Tugas_1 [x]"), "*Tugas_1 [x]*"},
		{"bold star", Bold("a*b"), `*a*\**b*`},
		{"bold only star", Bold("*"), `\*`},
		{"bold empty", Bold(""), ""},
		{"code", Code("a`b_c"), "`a'b_c`"},
		{"code empty", Code(""), ""},
		{"truncate short", Truncate("héllo", 5), "héllo"},
		{"truncate long", Truncate("héllo dunia", 7), "héllo…"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	if got := len([]rune(Escape(strings.Repeat("a", 1000)))); got != MaxField {
		t.Errorf("escaped length = %d", got)
	}
	if got := Units("a📚"); got != 3 {
		t.Errorf("units = %d", got)
	}
}
