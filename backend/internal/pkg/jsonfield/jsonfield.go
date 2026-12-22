// Package jsonfield reads and writes the small JSON documents that user
// preferences are stored as (muted courses, aliases, class filters, ...).
//
// Reading is lenient on purpose: old rows may hold hand-built strings that are
// not valid JSON ("RA,RB", or Go-quoted escapes), and a preference that cannot
// be parsed must degrade to "not set" instead of failing the request.
package jsonfield

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// Strings parses a JSON array of strings. Values are trimmed and empty ones
// dropped. Input that is not a JSON array falls back to comma separation.
func Strings(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var decoded interface{}
	if decode(raw, &decoded) {
		switch v := decoded.(type) {
		case []interface{}:
			return cleanStrings(v)
		case nil:
			return []string{}
		case string, json.Number:
			return cleanStrings([]interface{}{v})
		}
		return []string{}
	}

	trimmed := strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	out := make([]string, 0)
	for _, part := range splitOutsideQuotes(trimmed) {
		if v := strings.TrimSpace(unquote(part)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// StringMap parses a JSON object whose values are strings. Keys and values are
// trimmed; entries with an empty key or value, or a non-scalar value, are
// dropped.
func StringMap(raw string) map[string]string {
	out := make(map[string]string)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return out
	}
	var decoded map[string]interface{}
	if decode(raw, &decoded) {
		for k, v := range decoded {
			value, ok := scalar(v)
			if key := strings.TrimSpace(k); ok && key != "" && value != "" {
				out[key] = value
			}
		}
		return out
	}

	trimmed := strings.TrimSuffix(strings.TrimPrefix(raw, "{"), "}")
	for _, pair := range splitOutsideQuotes(trimmed) {
		k, v, ok := cutOutsideQuotes(pair, ':')
		if !ok {
			continue
		}
		key, value := strings.TrimSpace(unquote(k)), strings.TrimSpace(unquote(v))
		if key != "" && value != "" {
			out[key] = value
		}
	}
	return out
}

// StringsMap parses a JSON object whose values are arrays of strings. Entries
// without any usable value are dropped.
func StringsMap(raw string) map[string][]string {
	out := make(map[string][]string)
	var decoded map[string]interface{}
	if !decode(strings.TrimSpace(raw), &decoded) {
		return out
	}
	for k, v := range decoded {
		list, ok := v.([]interface{})
		if !ok {
			continue
		}
		if key, values := strings.TrimSpace(k), cleanStrings(list); key != "" && len(values) > 0 {
			out[key] = values
		}
	}
	return out
}

// Marshal encodes v as compact JSON without HTML escaping. Map keys are sorted,
// so equal maps always produce equal text.
func Marshal(v interface{}) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return strings.TrimSpace(buf.String())
}

func decode(raw string, target interface{}) bool {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(target) == nil && !dec.More()
}

func scalar(v interface{}) (string, bool) {
	switch s := v.(type) {
	case string:
		return strings.TrimSpace(s), true
	case json.Number:
		return s.String(), true
	}
	return "", false
}

func cleanStrings(values []interface{}) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if s, ok := scalar(v); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// unquote strips surrounding double quotes, resolving escapes when possible.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' {
		if v, err := strconv.Unquote(s); err == nil {
			return v
		}
	}
	return strings.Trim(s, `"`)
}

func splitOutsideQuotes(s string) []string {
	var parts []string
	for {
		head, tail, ok := cutOutsideQuotes(s, ',')
		parts = append(parts, head)
		if !ok {
			return parts
		}
		s = tail
	}
}

func cutOutsideQuotes(s string, sep byte) (head, tail string, found bool) {
	inQuote := false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && inQuote:
			i++
		case s[i] == '"':
			inQuote = !inQuote
		case s[i] == sep && !inQuote:
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}
