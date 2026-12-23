package config

import (
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Env string

	Port string

	DatabaseURL string
	AutoMigrate bool

	RequestTimeoutSeconds  int
	ShutdownTimeoutSeconds int

	AuthRateLimitPerMinute int
	AuthRateLimitBurst     int

	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	AllowedEmailDomain string

	// DataEncryptionKey encrypts stored LMS credentials (32 bytes, hex or
	// base64). Empty = stored as plain text.
	DataEncryptionKey string

	JWTAccessSecret      string
	AccessTokenTTLMinute int
	RefreshTokenTTLHour  int
	// MobileRefreshTokenTTLHour is used for native Android (KMP)
	// refresh tokens issued via POST /v1/auth/google/native.
	// Web keeps RefreshTokenTTLHour (72h), mobile defaults to 720h (30 days).
	MobileRefreshTokenTTLHour int
	// RefreshTokenAbsoluteMaxDays caps sliding refresh forever.
	// Even with sliding rotation, a token chain older than this forces re-login.
	RefreshTokenAbsoluteMaxDays int
	// RefreshReuseGraceSeconds adalah toleransi pemakaian ulang refresh token
	// yang baru saja dirotasi (race antar BFF instance / tab paralel).
	// Default 30s. Grace hanya berlaku untuk rotasi; token yang sudah
	// di-revoke karena logout atau terdeteksi dicuri TIDAK mendapat grace
	// (lihat auth/service.go revoked_reason).
	RefreshReuseGraceSeconds int

	FrontendURL         string
	FrontendSuccessPath string
	FrontendErrorPath   string

	CookieDomain string
	CookieSecure bool

	TelegramBotToken    string
	TelegramBotUsername string

	AllowedOrigins []string
	// AllowedCustomOrigins holds non-http(s) origins (e.g. native WebView
	// schemes) matched via cors AllowOriginFunc. gin-contrib/cors
	// panics if such schemes are put in AllowOrigins, so they must be split.
	AllowedCustomOrigins []string

	// BotServiceToken authenticates the standalone ressist-bot service.
	// Bot calls /internal/* with X-Bot-Token and /v1/* with
	// X-Bot-Token + X-Act-As-User. Empty = bot integration disabled.
	BotServiceToken string

	ApiKeyPrefix             string
	ApiKeyMaxPerUser         int
	ApiKeyRateLimitPerMinute int
	ApiKeyRateLimitBurst     int
	// ApiKeyDefaultExpiryDays is applied when a caller creates a key without
	// specifying expires_in_days. 0 or less falls back to 90; every key expires.
	ApiKeyDefaultExpiryDays int

	// TrustedProxies lists CIDRs whose X-Forwarded-For / X-Real-IP headers are
	// believed. Empty means no proxy is trusted, so c.ClientIP() returns the
	// TCP peer address. Leaving this unset behind a reverse proxy makes every
	// client look like the proxy; setting it too broadly lets clients forge
	// their own IP and dodge per-IP rate limits.
	TrustedProxies []string

	// PreAuthRateLimit* bound requests per client IP before any credential is
	// verified, so unauthenticated floods cannot force a sha256 + DB lookup
	// per request.
	PreAuthRateLimitPerMinute int
	PreAuthRateLimitBurst     int

	// TelegramTestRateLimit* bound the dashboard "test notification" buttons,
	// which spend a shared operator quota.
	TelegramTestRateLimitPerMinute int
	TelegramTestRateLimitBurst     int

	// SyncRateLimit* bound per-user full LMS syncs. These fan out to every
	// enrolled course upstream, so the cost is per-principal, not per-IP.
	SyncRateLimitPerMinute int
	SyncRateLimitBurst     int

	LMSSyncEnabled bool
	LMSSyncCron    string
	// LMSSyncIntervalHours is how old a sync may get before the next tick
	// refreshes that user.
	LMSSyncIntervalHours  int
	LMSSyncBatchSize      int
	LMSSyncConcurrency    int
	LMSSyncTimeoutSeconds int

	// EventRetention* prune old completed/missed events so the events table
	// does not grow without bound.
	EventRetentionEnabled bool
	EventRetentionDays    int
	EventRetentionCron    string
}

func Load() (*Config, error) {
	_ = godotenv.Load()
	env := getEnv("ENV", "development")

	cfg := &Config{
		Env: env,

		Port: getEnv("PORT", "8080"),

		DatabaseURL:       getEnv("DATABASE_URL", ""),
		DataEncryptionKey: getEnv("DATA_ENCRYPTION_KEY", ""),
		AutoMigrate:       getEnvAsBool("AUTO_MIGRATE", env != "production"),

		RequestTimeoutSeconds:  getEnvAsInt("REQUEST_TIMEOUT_SECONDS", 15),
		ShutdownTimeoutSeconds: getEnvAsInt("SHUTDOWN_TIMEOUT_SECONDS", 20),

		AuthRateLimitPerMinute: getEnvAsInt("AUTH_RATE_LIMIT_PER_MINUTE", 30),
		AuthRateLimitBurst:     getEnvAsInt("AUTH_RATE_LIMIT_BURST", 10),

		GoogleClientID:     getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret: getEnv("GOOGLE_CLIENT_SECRET", ""),
		GoogleRedirectURL:  getEnv("GOOGLE_REDIRECT_URL", ""),
		AllowedEmailDomain: getEnv("ALLOWED_EMAIL_DOMAIN", "student.itera.ac.id"),

		JWTAccessSecret: getEnv("JWT_ACCESS_SECRET", ""),
		// Access token 60 menit: BFF me-refresh otomatis, user tidak merasakan.
		// Refresh token 72 jam (3 hari) + sliding: tiap rotasi expiry diperpanjang.
		AccessTokenTTLMinute:        getEnvAsInt("ACCESS_TOKEN_TTL_MINUTES", 60),
		RefreshTokenTTLHour:         getEnvAsInt("REFRESH_TOKEN_TTL_HOURS", 72),
		MobileRefreshTokenTTLHour:   getEnvAsInt("MOBILE_REFRESH_TOKEN_TTL_HOURS", 720),
		RefreshTokenAbsoluteMaxDays: getEnvAsInt("REFRESH_TOKEN_ABSOLUTE_MAX_DAYS", 90),
		RefreshReuseGraceSeconds:    getEnvAsInt("REFRESH_REUSE_GRACE_SECONDS", 30),

		FrontendURL:         getEnv("FRONTEND_URL", "http://localhost:3000"),
		FrontendSuccessPath: getEnv("FRONTEND_SUCCESS_PATH", "/login?auth=success"),
		FrontendErrorPath:   getEnv("FRONTEND_ERROR_PATH", "/login"),

		CookieDomain: getEnv("COOKIE_DOMAIN", ""),
		CookieSecure: getEnvAsBool("COOKIE_SECURE", env == "production"),

		TelegramBotToken:    getEnv("TELEGRAM_BOT_TOKEN", ""),
		TelegramBotUsername: getEnv("TELEGRAM_BOT_USERNAME", "ressist_bot"),

		// ALLOWED_ORIGINS is comma-separated and may mix http(s) origins with
		// custom-scheme origins. Split them so gin-contrib/cors
		// never receives a non-http(s) entry in AllowOrigins (it panics).
		// Invalid entries (bare domain, path, "*") are skipped with a warning.
		// httpOrigins and customOrigins are assigned below after cfg is built.

		BotServiceToken: getEnv("BOT_SERVICE_TOKEN", ""),

		ApiKeyPrefix:             getEnv("API_KEY_PREFIX", "rsk_"),
		ApiKeyMaxPerUser:         getEnvAsInt("API_KEY_MAX_PER_USER", 5),
		ApiKeyRateLimitPerMinute: getEnvAsInt("API_KEY_RATE_LIMIT_PER_MINUTE", 60),
		ApiKeyRateLimitBurst:     getEnvAsInt("API_KEY_RATE_LIMIT_BURST", 20),
		ApiKeyDefaultExpiryDays:  getEnvAsInt("API_KEY_DEFAULT_EXPIRY_DAYS", 90),

		TrustedProxies: getEnvAsList("TRUSTED_PROXIES", ""),

		PreAuthRateLimitPerMinute: getEnvAsInt("PREAUTH_RATE_LIMIT_PER_MINUTE", 300),
		PreAuthRateLimitBurst:     getEnvAsInt("PREAUTH_RATE_LIMIT_BURST", 120),

		TelegramTestRateLimitPerMinute: getEnvAsInt("TELEGRAM_TEST_RATE_LIMIT_PER_MINUTE", 5),
		TelegramTestRateLimitBurst:     getEnvAsInt("TELEGRAM_TEST_RATE_LIMIT_BURST", 2),

		SyncRateLimitPerMinute: getEnvAsInt("SYNC_RATE_LIMIT_PER_MINUTE", 6),
		SyncRateLimitBurst:     getEnvAsInt("SYNC_RATE_LIMIT_BURST", 3),

		LMSSyncEnabled:        getEnvAsBool("LMS_SYNC_ENABLED", true),
		LMSSyncCron:           getEnv("LMS_SYNC_CRON", "*/15 * * * *"),
		LMSSyncIntervalHours:  getEnvAsInt("LMS_SYNC_INTERVAL_HOURS", 6),
		LMSSyncBatchSize:      getEnvAsInt("LMS_SYNC_BATCH_SIZE", 200),
		LMSSyncConcurrency:    getEnvAsInt("LMS_SYNC_CONCURRENCY", 2),
		LMSSyncTimeoutSeconds: getEnvAsInt("LMS_SYNC_TIMEOUT_SECONDS", 90),

		EventRetentionEnabled: getEnvAsBool("EVENT_RETENTION_ENABLED", true),
		EventRetentionDays:    getEnvAsInt("EVENT_RETENTION_DAYS", 90),
		EventRetentionCron:    getEnv("EVENT_RETENTION_CRON", "30 3 * * *"),
	}

	httpOrigins, customOrigins := SplitCorsOrigins(getEnvAsList("ALLOWED_ORIGINS", "http://localhost:3000"))
	cfg.AllowedOrigins = httpOrigins
	cfg.AllowedCustomOrigins = customOrigins

	// Fail fast: a typo in TRUSTED_PROXIES silently degrades to "trust
	// nobody" (all clients look like the proxy) or, worse, gets loosened at
	// the call site. Validate here where we can still return an error.
	for _, entry := range cfg.TrustedProxies {
		if _, _, err := net.ParseCIDR(entry); err != nil {
			return nil, fmt.Errorf("invalid TRUSTED_PROXIES entry %q: %w", entry, err)
		}
	}

	return cfg, nil
}

// Validate rejects a production configuration that still uses the published
// example secrets: anyone can read those and sign their own tokens.
func (c *Config) Validate() error {
	if c.Env != "production" {
		return nil
	}
	for _, secret := range []struct{ name, value string }{
		{"JWT_ACCESS_SECRET", c.JWTAccessSecret},
		{"BOT_SERVICE_TOKEN", c.BotServiceToken},
	} {
		lower := strings.ToLower(secret.value)
		if strings.HasPrefix(lower, "replace-with") || strings.HasPrefix(lower, "your-") || lower == "secret" || lower == "changeme" {
			return fmt.Errorf("%s still has its example value; generate one with: openssl rand -hex 32", secret.name)
		}
		if secret.value != "" && len(secret.value) < 32 {
			log.Printf("warn: %s is shorter than 32 characters; generate a longer one with: openssl rand -hex 32", secret.name)
		}
	}
	if c.DataEncryptionKey == "" {
		log.Printf("warn: DATA_ENCRYPTION_KEY is not set; Google tokens and Moodle URLs are stored as plain text")
	}
	return nil
}

// SplitCorsOrigins separates raw ALLOWED_ORIGINS entries into http(s) origins
// (safe for cors AllowOrigins) and custom-scheme origins (for AllowOriginFunc).
// Invalid entries are skipped with a warning instead of panicking at startup.
func SplitCorsOrigins(raw []string) (httpOrigins []string, customOrigins []string) {
	httpOrigins = make([]string, 0, len(raw))
	customOrigins = make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))

	for _, entry := range raw {
		v := strings.TrimSpace(entry)
		v = strings.TrimSuffix(v, "/")
		if v == "" {
			continue
		}
		if v == "*" {
			// "*" cannot be combined with AllowCredentials:true, skip loudly.
			log.Printf("warn: skip cors origin %q: wildcard not allowed with credentials", entry)
			continue
		}
		u, err := url.Parse(v)
		if err != nil || u.Scheme == "" || u.Host == "" {
			log.Printf("warn: skip invalid cors origin %q: must be like https://example.com", entry)
			continue
		}
		if u.Path != "" && u.Path != "/" {
			log.Printf("warn: skip invalid cors origin %q: origin must not contain path", entry)
			continue
		}
		canonical := u.Scheme + "://" + u.Host
		if _, ok := seen[canonical]; ok {
			continue
		}
		seen[canonical] = struct{}{}

		switch u.Scheme {
		case "http", "https":
			httpOrigins = append(httpOrigins, canonical)
		default:
			customOrigins = append(customOrigins, canonical)
		}
	}

	if len(httpOrigins) == 0 && len(customOrigins) == 0 {
		httpOrigins = []string{"http://localhost:3000"}
	}
	return httpOrigins, customOrigins
}

func getEnv(key string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func getEnvAsInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	num, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return num
}

func getEnvAsBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	ok, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return ok
}

func getEnvAsList(key string, fallback string) []string {
	value := getEnv(key, fallback)
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v != "" {
			result = append(result, v)
		}
	}
	return result
}
