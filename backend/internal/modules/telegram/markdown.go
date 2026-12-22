package telegram

import (
	"strings"
	"unicode/utf16"
)

const (
	// maxBriefingAssignments bounds the briefing query.
	maxBriefingAssignments = 50
	// maxMessageUnits is Telegram's 4096 limit, counted in UTF-16 units, with
	// room left for the closing lines.
	maxMessageUnits = 3800
	// maxFieldRunes caps one interpolated title or course name.
	maxFieldRunes = 300
)

// Telegram's legacy Markdown only accepts "\" before these four characters.
// "]" is not one of them: escaping it prints the backslash.
var markdownEscaper = strings.NewReplacer("_", "\\_", "*", "\\*", "`", "\\`", "[", "\\[")

// escapeMarkdown makes an arbitrary string safe to place OUTSIDE an entity.
//
// Titles, course names and display names come from the LMS or the user. One
// unbalanced marker makes Telegram reject the whole message with "400 can't
// parse entities", so the notification is never delivered.
func escapeMarkdown(s string) string {
	return markdownEscaper.Replace(s)
}

// boldMarkdown renders an arbitrary string in bold. Escapes do not work inside
// an entity, so each "*" is written between two bold runs.
func boldMarkdown(s string) string {
	parts := strings.Split(s, "*")
	for i, part := range parts {
		if part != "" {
			parts[i] = "*" + part + "*"
		}
	}
	return strings.Join(parts, "\\*")
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}

func messageUnits(s string) int {
	return len(utf16.Encode([]rune(s)))
}
