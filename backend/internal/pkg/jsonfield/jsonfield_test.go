package jsonfield

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestStrings(t *testing.T) {
	tests := []struct {
		name, in string
		want     []string
	}{
		{"empty", "", []string{}},
		{"blank", "  \n", []string{}},
		{"empty array", "[]", []string{}},
		{"spaced empty array", " [ ] ", []string{}},
		{"null", "null", []string{}},
		{"object is not a list", `{"a":"b"}`, []string{}},
		{"boolean is not a list", "true", []string{}},
		{"simple", `["RA","RB"]`, []string{"RA", "RB"}},
		{"trims and drops empties", `[" RA ","",null,"  "]`, []string{"RA"}},
		{"numbers", `["A",12]`, []string{"A", "12"}},
		{"comma inside a value", `["Matematika, Dasar","Fisika"]`, []string{"Matematika, Dasar", "Fisika"}},
		{"bracket inside a value", `["Kalkulus [IF]"]`, []string{"Kalkulus [IF]"}},
		{"escapes", `["Kelas \"A\"","a\\b","C\u0026D"]`, []string{`Kelas "A"`, `a\b`, "C&D"}},
		{"single quoted value", `"RA"`, []string{"RA"}},
		{"legacy single code", "RA", []string{"RA"}},
		{"legacy comma list", "RA, RB,,", []string{"RA", "RB"}},
		{"legacy unquoted array", "[RA, RB]", []string{"RA", "RB"}},
		{"legacy go escape", `["Tab\x09Kelas","B, C"]`, []string{"Tab\tKelas", "B, C"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Strings(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Strings(%q) = %#v, want %#v", tc.in, got, tc.want)
			}
		})
	}
}

func TestStringMap(t *testing.T) {
	tests := []struct {
		name, in string
		want     map[string]string
	}{
		{"empty", "", map[string]string{}},
		{"empty object", "{}", map[string]string{}},
		{"null", "null", map[string]string{}},
		{"array is not a map", "[1]", map[string]string{}},
		{"simple", `{"Kalkulus":"RA"}`, map[string]string{"Kalkulus": "RA"}},
		{"colon in key", `{"IF2210: Algoritma":"RB"}`, map[string]string{"IF2210: Algoritma": "RB"}},
		{"comma and quote", `{"A, B":"C \"D\""}`, map[string]string{"A, B": `C "D"`}},
		{"drops empty and nested", `{"":"x","a":"","b":["RA"],"c":" ok "}`, map[string]string{"c": "ok"}},
		{"legacy unquoted", `{Kalkulus:RA, Fisika:RB}`, map[string]string{"Kalkulus": "RA", "Fisika": "RB"}},
		{"legacy go escape keeps colon", `{"A: \x41":"RA"}`, map[string]string{"A: A": "RA"}},
		{"garbage", "bukan json", map[string]string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := StringMap(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("StringMap(%q) = %#v, want %#v", tc.in, got, tc.want)
			}
		})
	}
}

func TestStringsMap(t *testing.T) {
	got := StringsMap(`{"A: x":["uts, 1","kuis"],"B":[],"C":"bukan list","":["z"]}`)
	want := map[string][]string{"A: x": {"uts, 1", "kuis"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for _, in := range []string{"", "{}", "null", "rusak", "[]"} {
		if got := StringsMap(in); got == nil || len(got) != 0 {
			t.Fatalf("StringsMap(%q) = %#v, want an empty map", in, got)
		}
	}
}

func TestMarshalIsValidStableJSON(t *testing.T) {
	in := map[string]string{"b": "2", "a": "R&D <x>", "c\x01": `"q"`}
	first := Marshal(in)
	for i := 0; i < 20; i++ {
		if again := Marshal(in); again != first {
			t.Fatalf("unstable output: %s vs %s", first, again)
		}
	}
	var back map[string]string
	if err := json.Unmarshal([]byte(first), &back); err != nil {
		t.Fatalf("invalid JSON %s: %v", first, err)
	}
	if !reflect.DeepEqual(back, in) {
		t.Fatalf("round trip = %#v", back)
	}
	if got := Marshal([]string{"R&D"}); got != `["R&D"]` {
		t.Fatalf("HTML escaped: %s", got)
	}
	if got := Marshal(make(chan int)); got != "null" {
		t.Fatalf("unsupported type = %q", got)
	}
}
