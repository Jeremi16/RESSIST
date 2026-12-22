package coursealias

import (
	"strings"

	"github.com/jeremi16/ressist-api/internal/pkg/jsonfield"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
)

// Parse reads the stored original name -> alias map. Entries with an empty
// alias are dropped: they would blank out the course name.
func Parse(jsonStr string) map[string]string { return jsonfield.StringMap(jsonStr) }

// ToJSON encodes the alias map.
func ToJSON(aliases map[string]string) string {
	if len(aliases) == 0 {
		return "{}"
	}
	return jsonfield.Marshal(aliases)
}

// Apply returns the alias for a course, or the trimmed name when it has none.
// An exact match wins over a match that ignores case and repeated spaces.
func Apply(courseName string, aliases map[string]string) string {
	trimmed := strings.TrimSpace(courseName)
	if trimmed == "" {
		return ""
	}
	if alias := strings.TrimSpace(aliases[trimmed]); alias != "" {
		return alias
	}
	normalized := text.Normalize(trimmed)
	for original, alias := range aliases {
		if alias = strings.TrimSpace(alias); alias != "" && text.Normalize(original) == normalized {
			return alias
		}
	}
	return trimmed
}

// ApplyPtr is Apply for a nullable column.
func ApplyPtr(courseName *string, aliases map[string]string) *string {
	if courseName == nil {
		return nil
	}
	return text.NullableStringPointer(Apply(*courseName, aliases))
}
