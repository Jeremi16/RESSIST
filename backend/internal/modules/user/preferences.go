package user

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jeremi16/ressist-api/internal/pkg/jsonfield"
)

// Limits on stored preferences. They are far above real use; without them one
// account could store megabytes that every later request has to parse.
const (
	maxPreferenceBytes = 32 << 10
	maxPreferenceItems = 300
	maxNameRunes       = 300
	maxReminderHours   = 10
	maxReminderHour    = 7 * 24
	maxWhatsAppLength  = 32
)

// validatePreferences checks the JSON documents sent as strings. The error is
// shown to the client.
func validatePreferences(req *userUpdateRequest) error {
	if req.ReminderHours != nil {
		hours := jsonfield.Strings(*req.ReminderHours)
		if len(hours) > maxReminderHours {
			return fmt.Errorf("reminder_hours accepts at most %d values", maxReminderHours)
		}
		for _, raw := range hours {
			if n, err := strconv.Atoi(raw); err != nil || n < 1 || n > maxReminderHour {
				return fmt.Errorf("reminder_hours must hold whole hours from 1 to %d", maxReminderHour)
			}
		}
	}
	for _, field := range []struct {
		name  string
		value *string
	}{{"muted_courses", req.MutedCourses}, {"available_class_codes", req.AvailableClassCodes}} {
		var items []string
		if err := checkJSON(field.name, field.value, &items, "a JSON array of strings"); err != nil {
			return err
		}
		if err := checkNames(field.name, len(items), items); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name  string
		value *string
	}{{"course_aliases", req.CourseAliases}, {"course_class_filters", req.CourseClassFilters}} {
		var items map[string]any
		if err := checkJSON(field.name, field.value, &items, "a JSON object"); err != nil {
			return err
		}
		names := make([]string, 0, len(items))
		for name := range items {
			names = append(names, name)
		}
		if err := checkNames(field.name, len(items), names); err != nil {
			return err
		}
	}
	if req.ClassCode != nil && len(*req.ClassCode) > maxPreferenceBytes {
		return fmt.Errorf("class_code is too long")
	}
	return nil
}

func checkJSON(name string, value *string, target any, kind string) error {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	if len(*value) > maxPreferenceBytes {
		return fmt.Errorf("%s is too long", name)
	}
	if err := json.Unmarshal([]byte(*value), target); err != nil {
		return fmt.Errorf("%s must be %s", name, kind)
	}
	return nil
}

func checkNames(field string, count int, names []string) error {
	if count > maxPreferenceItems {
		return fmt.Errorf("%s accepts at most %d entries", field, maxPreferenceItems)
	}
	for _, name := range names {
		if utf8.RuneCountInString(name) > maxNameRunes {
			return fmt.Errorf("%s holds a name longer than %d characters", field, maxNameRunes)
		}
	}
	return nil
}
