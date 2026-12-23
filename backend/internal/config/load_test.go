package config

import (
	"fmt"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	for _, key := range []string{"ENV", "PORT", "AUTO_MIGRATE", "COOKIE_SECURE", "LMS_SYNC_CRON", "ALLOWED_EMAIL_DOMAIN", "REFRESH_REUSE_GRACE_SECONDS"} {
		t.Setenv(key, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8080" || !cfg.AutoMigrate || cfg.CookieSecure || cfg.LMSSyncCron != "*/15 * * * *" || cfg.LMSSyncIntervalHours != 6 ||
		cfg.AllowedEmailDomain != "student.itera.ac.id" || cfg.RefreshReuseGraceSeconds != 30 {
		t.Errorf("cfg = %+v", cfg)
	}
	t.Setenv("ENV", "production")
	if cfg, _ = Load(); cfg.AutoMigrate || !cfg.CookieSecure {
		t.Error("production must not auto-migrate and must use secure cookies")
	}
}

func TestEnvHelpers(t *testing.T) {
	const key = "RESSIST_TEST_VALUE"
	for value, want := range map[string]int{"": 7, "x": 7, " 12 ": 12, "-1": -1, "1.5": 7} {
		t.Setenv(key, value)
		if got := getEnvAsInt(key, 7); got != want {
			t.Errorf("int %q = %d, want %d", value, got, want)
		}
	}
	for value, want := range map[string]bool{"": true, "false": false, "0": false, "yes": true, " true ": true} {
		t.Setenv(key, value)
		if got := getEnvAsBool(key, true); got != want {
			t.Errorf("bool %q = %v, want %v", value, got, want)
		}
	}
	t.Setenv(key, " a, ,b ,")
	if got := fmt.Sprint(getEnvAsList(key, "")); got != "[a b]" {
		t.Errorf("list = %s", got)
	}
}
