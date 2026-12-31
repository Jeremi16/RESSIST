package classcode

import (
	"testing"

	"github.com/jeremi16/ressist-api/internal/models"
)

func TestIsExamTitle(t *testing.T) {
	for _, s := range []string{"UTS Kalkulus", "Ujian Tengah Semester", "UAS - Fisika", "ujian akhir semester [RA]", "Final Exam", "UTS Praktikum Basis Data", "Kisi-kisi UAS"} {
		if !IsExamTitle(s) {
			t.Errorf("expected exam: %q", s)
		}
	}
	for _, s := range []string{"Tugas Struktur Data", "Kuis 3", "Status laporan", "Utsawa",
		"Pengumpulan Laporan Proyek UAS", "Tugas Besar (UAS) - Upload PPT", "UAS Take Home Basis Data", "UAS Take-Home", "Final Exam Project"} {
		if IsExamTitle(s) {
			t.Errorf("unexpected exam: %q", s)
		}
	}
}

func TestFilterKeepsExamSubmissions(t *testing.T) {
	events := []models.Event{{Title: "UAS Kalkulus"}, {Title: "Pengumpulan Laporan Proyek UAS"}}
	got := Filter(events, "[]", nil, "{}")
	if len(got) != 1 || got[0].Title != "Pengumpulan Laporan Proyek UAS" {
		t.Fatalf("got %+v, want only the submission", got)
	}
}
