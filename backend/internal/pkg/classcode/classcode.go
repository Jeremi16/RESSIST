package classcode

import (
	"regexp"
	"strings"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/jsonfield"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
)

var (
	bracketedRe = regexp.MustCompile(`\[([A-Za-z0-9_-]{1,8})\]|\(([A-Za-z0-9_-]{1,8})\)`)
	// Jadwal UTS/UAS dari LMS bukan tugas yang dikumpulkan; jangan tampil sebagai tugas.
	examTitleRe = regexp.MustCompile(`(?i)\b(uts|uas)\b|ujian\s+(tengah|akhir)\s+semester|mid\s*-?\s*(term|semester)\s+exam|final\s+exam`)
	// Judul yang menyebut UTS/UAS tetapi berisi sesuatu yang dikumpulkan, misalnya
	// "Pengumpulan Laporan Proyek UAS". Menyembunyikannya membuat deadline terlewat.
	submissionTitleRe = regexp.MustCompile(`(?i)\b(tugas|penugasan|tubes|pengumpulan|kumpul(kan)?|submit|submission|upload|unggah|laporan|report|makalah|paper|proposal|esai|essay|proyek|project|presentasi|ppt|kuis|quiz)\b|take[\s-]*home`)
)

// IsExamTitle reports whether an event title is an exam (UTS/UAS), not an
// assignment. A title that also names something to hand in is an assignment.
func IsExamTitle(title string) bool {
	return examTitleRe.MatchString(title) && !submissionTitleRe.MatchString(title)
}

// ParseArray reads a stored JSON array of strings.
func ParseArray(jsonStr string) []string { return jsonfield.Strings(jsonStr) }

// ToJSON encodes codes as a JSON array.
func ToJSON(codes []string) string {
	if len(codes) == 0 {
		return "[]"
	}
	return jsonfield.Marshal(codes)
}

// ParseKeywordFilters reads course -> keywords.
func ParseKeywordFilters(jsonStr string) map[string][]string { return jsonfield.StringsMap(jsonStr) }

// ParseCourseClassFilters reads course -> class code.
func ParseCourseClassFilters(jsonStr string) map[string]string { return jsonfield.StringMap(jsonStr) }

// ToCourseClassFiltersJSON encodes course -> class code.
func ToCourseClassFiltersJSON(filters map[string]string) string {
	if len(filters) == 0 {
		return "{}"
	}
	return jsonfield.Marshal(filters)
}

// notClassCodes are words lecturers put in brackets that are not a class.
// Reading them as one hides the task from everybody who set a class filter.
var notClassCodes = map[string]bool{
	"REVISI": true, "REVISED": true, "FINAL": true, "DRAFT": true, "BARU": true, "NEW": true,
	"PDF": true, "DOCX": true, "PPT": true, "ZIP": true,
	"ONLINE": true, "OFFLINE": true, "DARING": true, "LURING": true,
	"KELOMPOK": true, "INDIVIDU": true, "GROUP": true, "TIM": true, "TEAM": true,
	"TUGAS": true, "KUIS": true, "QUIZ": true, "SUSULAN": true, "REMEDIAL": true,
	"WAJIB": true, "OPSIONAL": true, "BONUS": true,
}

// normalizeClassCode returns the upper-cased code, or "" when the bracketed text
// is not a class code: 1-8 characters of [A-Za-z0-9_-], not a plain number
// longer than two digits (years, task numbers) and not a known ordinary word.
func normalizeClassCode(raw string) string {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if len(code) == 0 || len(code) > 8 || notClassCodes[code] {
		return ""
	}
	alnum, allDigits := false, true
	for _, r := range code {
		switch {
		case r >= '0' && r <= '9':
			alnum = true
		case r >= 'A' && r <= 'Z':
			alnum, allDigits = true, false
		case r == '-' || r == '_':
			allDigits = false
		default:
			return ""
		}
	}
	if !alnum || (allDigits && len(code) > 2) {
		return ""
	}
	return code
}

// Extract finds the class code in a task title.
//
// A [CODE] prefix wins. Otherwise the rightmost [CODE] or (CODE) is used, so
// "Worksheet (RA) (RC) closes" is RC and "Tugas (RA) - Metodologi" is RA.
func Extract(title string) *string {
	trimmed := strings.TrimSpace(title)

	if strings.HasPrefix(trimmed, "[") {
		if end := strings.Index(trimmed, "]"); end > 0 {
			if code := normalizeClassCode(trimmed[1:end]); code != "" {
				return &code
			}
		}
	}

	matches := bracketedRe.FindAllStringSubmatch(trimmed, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		if code := normalizeClassCode(matches[i][1] + matches[i][2]); code != "" {
			return &code
		}
	}
	return nil
}

func Filter(events []models.Event, mutedCoursesJSON string, selectedClassCodesJSON *string, keywordFiltersJSON string) []models.Event {
	return FilterWithCourseClass(events, mutedCoursesJSON, selectedClassCodesJSON, keywordFiltersJSON, "{}")
}

func FilterWithCourseClass(events []models.Event, mutedCoursesJSON string, selectedClassCodesJSON *string, keywordFiltersJSON string, courseClassFiltersJSON string) []models.Event {
	mutedList := ParseArray(mutedCoursesJSON)
	mutedMap := make(map[string]bool)
	for _, m := range mutedList {
		mutedMap[text.Normalize(m)] = true
	}
	var selectedCodes []string
	if selectedClassCodesJSON != nil {
		selectedCodes = ParseArray(*selectedClassCodesJSON)
	}
	hasCodeFilter := len(selectedCodes) > 0
	codeMap := make(map[string]bool)
	for _, c := range selectedCodes {
		codeMap[text.Normalize(c)] = true
	}
	// Per-matkul single filter: course -> classCode
	rawPerCourse := ParseCourseClassFilters(courseClassFiltersJSON)
	normPerCourse := make(map[string]string)
	for course, code := range rawPerCourse {
		norm := text.Normalize(code)
		if norm != "" {
			normPerCourse[text.Normalize(course)] = norm
		}
	}
	hasPerCourse := len(normPerCourse) > 0

	keywordFilters := ParseKeywordFilters(keywordFiltersJSON)
	normKeywordFilters := make(map[string][]string)
	for course, keywords := range keywordFilters {
		normKeywordFilters[text.Normalize(course)] = keywords
	}
	filtered := make([]models.Event, 0, len(events))
	for _, event := range events {
		if IsExamTitle(event.Title) {
			continue
		}
		courseName := ""
		if event.Course != nil {
			courseName = *event.Course
		}
		normCourse := text.Normalize(courseName)
		if mutedMap[normCourse] {
			continue
		}
		// Effective class code: pakai ClassCode jika ada, fallback ke Extract(title) agar filter manual langsung work tanpa harus sinkron
		effectiveCode := ""
		if event.ClassCode != nil && strings.TrimSpace(*event.ClassCode) != "" {
			effectiveCode = strings.TrimSpace(*event.ClassCode)
		} else {
			if extracted := Extract(event.Title); extracted != nil {
				effectiveCode = *extracted
			}
		}
		normEffective := text.Normalize(effectiveCode)
		hasEffective := effectiveCode != ""
		// Per-matkul takes precedence over global. Empty per-course entry = tampil semua (no filter) for that course.
		if perCode, ok := normPerCourse[normCourse]; ok && perCode != "" {
			if hasEffective && normEffective != perCode {
				continue
			}
			// Tugas umum (tanpa kode) tetap tampil — fallback tampil semua untuk kode umum
		} else if hasPerCourse {
			// Ada per-course map tapi course ini tidak diset -> tampil semua (no global fallback)
			// Sengaja tidak cek global agar per-matkul Opsi A murni per-matkul
		} else if hasCodeFilter && hasEffective {
			if !codeMap[normEffective] {
				continue
			}
		}
		if keywords, ok := normKeywordFilters[normCourse]; ok && len(keywords) > 0 {
			found := false
			titleLower := strings.ToLower(event.Title)
			for _, k := range keywords {
				if strings.Contains(titleLower, strings.ToLower(k)) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		filtered = append(filtered, event)
	}
	return filtered
}
