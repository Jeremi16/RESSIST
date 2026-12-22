// Package markdown builds text for Telegram's legacy "Markdown" parse mode.
//
// One unbalanced marker makes Telegram reject the whole message, so every
// value from the LMS or a user has to pass through this package.
package markdown

import (
	"strings"
	"unicode/utf16"
)

// MaxUnits is Telegram's 4096-unit message limit with room for closing lines.
const MaxUnits = 3800

// MaxField caps one title, course or name, in characters.
const MaxField = 300

// "]" is not escapable in this mode: "\]" prints the backslash.
var escaper = strings.NewReplacer("_", "\\_", "*", "\\*", "`", "\\`", "[", "\\[")

// Escape makes s safe outside an entity.
func Escape(s string) string { return escaper.Replace(Truncate(s, MaxField)) }

// Bold renders s in bold. Escapes do not work inside an entity, so each "*"
// is written between two bold runs.
func Bold(s string) string {
	parts := strings.Split(Truncate(s, MaxField), "*")
	for i, part := range parts {
		if part != "" {
			parts[i] = "*" + part + "*"
		}
	}
	return strings.Join(parts, "\\*")
}

// Code renders s as inline code, which cannot contain a backtick.
func Code(s string) string {
	s = strings.ReplaceAll(s, "`", "'")
	if s == "" {
		return ""
	}
	return "`" + s + "`"
}

// Truncate shortens s to at most max characters.
func Truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}

// Units is the length Telegram counts.
func Units(s string) int { return len(utf16.Encode([]rune(s))) }
