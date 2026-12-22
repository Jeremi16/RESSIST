package coursealias

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseAndToJSONRoundTrip(t *testing.T) {
	aliases := map[string]string{
		"IF2210: Algoritma, Dasar": `Algo "A"`,
		"Riset & Data":             "RnD",
	}
	encoded := ToJSON(aliases)
	if !json.Valid([]byte(encoded)) {
		t.Fatalf("invalid JSON: %s", encoded)
	}
	if got := Parse(encoded); !reflect.DeepEqual(got, aliases) {
		t.Fatalf("got %#v", got)
	}
	if ToJSON(nil) != "{}" {
		t.Fatal("empty map must encode as {}")
	}
}

func TestParseTolerance(t *testing.T) {
	for _, in := range []string{"", "{}", "null", "rusak", `{"A":""}`} {
		if got := Parse(in); got == nil || len(got) != 0 {
			t.Errorf("Parse(%q) = %#v, want an empty map", in, got)
		}
	}
}

func TestApply(t *testing.T) {
	aliases := map[string]string{"Kalkulus": "Kalk", "kalkulus": "kecil", "Fisika Dasar": "Fisdas", "Kimia": "  "}
	tests := []struct{ in, want string }{
		{"Kalkulus", "Kalk"},
		{" kalkulus ", "kecil"},
		{"FISIKA   dasar", "Fisdas"},
		{"Kimia", "Kimia"}, // an empty alias must not blank the course
		{" Biologi ", "Biologi"},
		{"  ", ""},
	}
	for _, tc := range tests {
		if got := Apply(tc.in, aliases); got != tc.want {
			t.Errorf("Apply(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := Apply("X", nil); got != "X" {
		t.Errorf("nil aliases = %q", got)
	}
}

func TestApplyPtr(t *testing.T) {
	if ApplyPtr(nil, nil) != nil {
		t.Fatal("nil course must stay nil")
	}
	blank, name := " ", "Kalkulus"
	if ApplyPtr(&blank, nil) != nil {
		t.Fatal("blank course must become nil")
	}
	if got := ApplyPtr(&name, map[string]string{"Kalkulus": "K"}); got == nil || *got != "K" {
		t.Fatalf("got %v", got)
	}
}
