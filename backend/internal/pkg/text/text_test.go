package text

import "testing"

func TestNullableStringPointer(t *testing.T) {
	for _, blank := range []string{"", " \t\n"} {
		if NullableStringPointer(blank) != nil {
			t.Errorf("%q must become nil", blank)
		}
	}
	if got := NullableStringPointer("  a b "); got == nil || *got != "a b" {
		t.Errorf("got %v", got)
	}
}

func TestDefaultString(t *testing.T) {
	tests := []struct{ value, fallback, want string }{
		{"", "x", "x"}, {"  ", "x", "x"}, {" a ", "x", " a "},
	}
	for _, tc := range tests {
		if got := DefaultString(tc.value, tc.fallback); got != tc.want {
			t.Errorf("DefaultString(%q) = %q, want %q", tc.value, got, tc.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""}, {"  Kalkulus \t II\n", "kalkulus ii"}, {"RA", "ra"},
	}
	for _, tc := range tests {
		if got := Normalize(tc.in); got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestOnlyDigits(t *testing.T) {
	if got := OnlyDigits("+62 812-3456 abc ٣"); got != "628123456" {
		t.Errorf("got %q", got)
	}
	if got := OnlyDigits("abc"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestDereference(t *testing.T) {
	value := ""
	if got := Dereference(&value, "x"); got != "" {
		t.Errorf("non-nil empty must be kept, got %q", got)
	}
	if got := Dereference(nil, "x"); got != "x" {
		t.Errorf("got %q", got)
	}
}
