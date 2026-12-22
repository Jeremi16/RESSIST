package classcode

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jeremi16/ressist-api/internal/models"
)

func str(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func TestExtract(t *testing.T) {
	tests := []struct{ title, want string }{
		{"", "<nil>"},
		{"   ", "<nil>"},
		{"Tugas biasa", "<nil>"},
		{"[RA] Tugas 1", "RA"},
		{"  [ rb ] Tugas 1", "RB"},
		{"[RA] Tugas (RB)", "RA"},
		{"Tugas (ra) - Metodologi", "RA"},
		{"Worksheet (RA) (RC) closes", "RC"},
		{"Worksheet (RA) [RC] closes", "RC"},
		{"Worksheet [RC] (RA) closes", "RA"},
		{"Tugas (IF-A) bab 2", "IF-A"},
		{"Tugas [IF_B] bab 2", "IF_B"},
		{"Kelas (1)", "1"},
		{"Kelas (12)", "12"},
		// Numbers with more than two digits are years or task numbers.
		{"Tugas (2024)", "<nil>"},
		{"[2024] Tugas", "<nil>"},
		{"Tugas [101]", "<nil>"},
		{"Tugas (RA) (2024)", "RA"},
		// Ordinary words must not hide the task or shadow the real code.
		{"Tugas 1 (Revisi)", "<nil>"},
		{"Tugas 1 (RA) (Revisi)", "RA"},
		{"[Kelompok] Laporan (RB)", "RB"},
		{"Kumpulkan (PDF)", "<nil>"},
		// Not code shaped.
		{"Tugas (terlalu panjang)", "<nil>"},
		{"Tugas (ABCDEFGHI)", "<nil>"},
		{"Tugas (--)", "<nil>"},
		{"[] kosong", "<nil>"},
		{"[belum ditutup", "<nil>"},
	}
	for _, tc := range tests {
		if got := deref(Extract(tc.title)); got != tc.want {
			t.Errorf("Extract(%q) = %s, want %s", tc.title, got, tc.want)
		}
	}
}

func TestIsExamTitleIgnoresLookalikes(t *testing.T) {
	for _, s := range []string{"Mid-Term Exam", "mid semester exam", "[RA] uts"} {
		if !IsExamTitle(s) {
			t.Errorf("expected exam: %q", s)
		}
	}
	for _, s := range []string{"Puasa", "Final project", "Ujian praktikum", ""} {
		if IsExamTitle(s) {
			t.Errorf("unexpected exam: %q", s)
		}
	}
}

func TestToJSON(t *testing.T) {
	if got := ToJSON(nil); got != "[]" {
		t.Fatalf("nil = %s", got)
	}
	if got := ToCourseClassFiltersJSON(nil); got != "{}" {
		t.Fatalf("nil map = %s", got)
	}
	codes := []string{"RA", "R&D", "A, \"B\""}
	encoded := ToJSON(codes)
	if !json.Valid([]byte(encoded)) || !reflect.DeepEqual(ParseArray(encoded), codes) {
		t.Fatalf("round trip failed: %s", encoded)
	}
	filters := map[string]string{"IF: Algo, Dasar": "RA", "B": "RB"}
	encoded = ToCourseClassFiltersJSON(filters)
	if !json.Valid([]byte(encoded)) || !reflect.DeepEqual(ParseCourseClassFilters(encoded), filters) {
		t.Fatalf("round trip failed: %s", encoded)
	}
}

func event(id, title, course string, class *string) models.Event {
	e := models.Event{ID: id, Title: title, ClassCode: class}
	if course != "" {
		e.Course = &course
	}
	return e
}

func ids(events []models.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.ID)
	}
	return out
}

func TestFilterWithCourseClass(t *testing.T) {
	events := []models.Event{
		event("ra", "Tugas 1", "Kalkulus", str("RA")),
		event("rb", "Tugas 1 (RB)", "Kalkulus", nil),
		event("umum", "Tugas umum", "Kalkulus", nil),
		event("fis", "Laporan", "Fisika, Dasar", str("RB")),
		event("uts", "UTS Kalkulus", "Kalkulus", nil),
		event("tanpa", "Tanpa matkul", "", nil),
	}
	tests := []struct {
		name, muted      string
		class            *string
		keywords, course string
		want             []string
	}{
		{"exams are always dropped", "[]", nil, "{}", "{}", []string{"ra", "rb", "umum", "fis", "tanpa"}},
		{"empty prefs", "", nil, "", "", []string{"ra", "rb", "umum", "fis", "tanpa"}},
		{"muted ignores case and spacing", `["  kalkulus "]`, nil, "{}", "{}", []string{"fis", "tanpa"}},
		{"muted name containing a comma", `["Fisika, Dasar"]`, nil, "{}", "{}", []string{"ra", "rb", "umum", "tanpa"}},
		{"global class keeps tasks without a code", "[]", str(`["ra"]`), "{}", "{}", []string{"ra", "umum", "tanpa"}},
		{"global class as legacy single value", "[]", str("RB"), "{}", "{}", []string{"rb", "umum", "fis", "tanpa"}},
		{"empty global selection", "[]", str("[]"), "{}", "{}", []string{"ra", "rb", "umum", "fis", "tanpa"}},
		{"per course overrides global everywhere", "[]", str(`["RA"]`), "{}", `{"KALKULUS":"rb"}`, []string{"rb", "umum", "fis", "tanpa"}},
		{"keywords", "[]", nil, `{"kalkulus":["UMUM","nihil"]}`, "{}", []string{"umum", "fis", "tanpa"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ids(FilterWithCourseClass(events, tc.muted, tc.class, tc.keywords, tc.course))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFilterDelegatesWithoutCourseFilter(t *testing.T) {
	events := []models.Event{event("a", "Tugas", "X", str("RA")), event("b", "Tugas", "X", str("RB"))}
	if got := ids(Filter(events, "[]", str(`["RB"]`), "{}")); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("got %v", got)
	}
	if got := Filter(nil, "[]", nil, "{}"); got == nil || len(got) != 0 {
		t.Fatalf("nil input must give an empty, non-nil slice, got %#v", got)
	}
}
