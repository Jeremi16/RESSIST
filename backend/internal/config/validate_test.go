package config

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	strong := strings.Repeat("a1", 32)
	for name, tc := range map[string]struct {
		cfg Config
		ok  bool
	}{
		"development example": {Config{Env: "development", JWTAccessSecret: "replace-with-strong-random-secret"}, true},
		"strong":              {Config{Env: "production", JWTAccessSecret: strong, BotServiceToken: strong}, true},
		"short only warns":    {Config{Env: "production", JWTAccessSecret: "short-but-private"}, true},
		"example jwt":         {Config{Env: "production", JWTAccessSecret: "replace-with-strong-random-secret"}, false},
		"example bot token":   {Config{Env: "production", JWTAccessSecret: strong, BotServiceToken: "replace-with-random-32-byte-hex"}, false},
	} {
		if err := tc.cfg.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
