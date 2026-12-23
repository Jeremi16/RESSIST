package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

// credentials accepts the JWT "jwt" and the API key "key".
type credentials struct{}

func subject(id string) *AccessClaims {
	return &AccessClaims{RegisteredClaims: jwt.RegisteredClaims{Subject: id}}
}

func (credentials) ParseAccessToken(raw string) (*AccessClaims, error) {
	if raw == "jwt" {
		return subject("jwt-user"), nil
	}
	return nil, errors.New("bad token")
}

func (credentials) ValidateApiKey(_ context.Context, raw string) (*AccessClaims, error) {
	switch raw {
	case "key":
		return subject("key-user"), nil
	case "read-key":
		claims := subject("key-user")
		claims.Scopes = []string{ScopeRead}
		return claims, nil
	case "db-down":
		return nil, errors.New("connection refused")
	}
	return nil, fmt.Errorf("%w: unknown", ErrInvalidAPIKey)
}

// serve runs the middleware chain in front of a handler that prints the user.
func serve(headers string, chain ...gin.HandlerFunc) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/t", append(chain, func(c *gin.Context) {
		id, _ := AuthenticatedUserID(c)
		c.String(200, id)
	})...)
	req := httptest.NewRequest(http.MethodGet, "/t", nil)
	for _, line := range strings.Split(headers, "\n") {
		if name, value, ok := strings.Cut(line, ": "); ok {
			req.Header.Set(name, value)
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAuthenticationChains(t *testing.T) {
	var c credentials
	const bot = "bot-secret"
	chains := map[string]gin.HandlerFunc{
		"jwt":         AccessToken(c),
		"key|jwt":     APIKeyOrJWT(c, c),
		"bot|key|jwt": BotOrAPIKeyOrJWT(c, c, bot),
		"bot|jwt":     BotOrAccessToken(c, bot),
		"bot":         RequireBotService(bot),
		"bot off":     RequireBotService(" "),
		"bot|jwt off": BotOrAccessToken(c, ""),
	}
	for _, tc := range []struct{ chain, headers, want string }{
		{"jwt", "", "401"},
		{"jwt", "Authorization: Bearer jwt", "jwt-user"},
		{"jwt", "Authorization: Bearer nope", "401"},
		{"jwt", "Authorization: jwt", "401"},
		{"jwt", "X-API-Key: key", "401"},
		{"key|jwt", "X-API-Key: key", "key-user"},
		{"key|jwt", "Authorization: ApiKey key", "key-user"},
		{"key|jwt", "Authorization: apikey key", "key-user"},
		{"key|jwt", "Authorization: Bearer jwt", "jwt-user"},
		{"key|jwt", "Authorization: Bearer nope", "401"},
		// A wrong key is an error, not a reason to try the next credential.
		{"key|jwt", "X-API-Key: nope\nAuthorization: Bearer jwt", "401"},
		{"key|jwt", "", "401"},
		{"key|jwt", "X-API-Key: db-down", "503"},
		{"bot|key|jwt", "X-Bot-Token: bot-secret\nX-Act-As-User: u9", "u9"},
		{"bot|key|jwt", "X-Bot-Token: bot-secret", "401"},
		{"bot|key|jwt", "X-Bot-Token: nope\nX-Act-As-User: u9", "401"},
		{"bot|key|jwt", "X-Act-As-User: u9\nAuthorization: Bearer jwt", "jwt-user"},
		{"bot|jwt", "X-Bot-Token: bot-secret\nX-Act-As-User: u9", "u9"},
		{"bot|jwt", "X-Bot-Token: bot-secret", "401"},
		{"bot|jwt", "X-API-Key: key", "401"},
		{"bot", "X-Bot-Token: bot-secret", ""},
		{"bot", "X-Bot-Token: bot-secret\nX-Act-As-User: u9", "u9"},
		{"bot", "Authorization: Bearer jwt", "401"},
		{"bot off", "X-Bot-Token:  ", "503"},
		{"bot|jwt off", "X-Bot-Token: \nX-Act-As-User: u9", "401"},
	} {
		w := serve(tc.headers, chains[tc.chain])
		got := w.Body.String()
		if w.Code != 200 {
			got = fmt.Sprint(w.Code)
		}
		if got != tc.want {
			t.Errorf("%s with %q = %s, want %s", tc.chain, tc.headers, got, tc.want)
		}
	}
}

func TestScopes(t *testing.T) {
	var c credentials
	auth := BotOrAPIKeyOrJWT(c, c, "bot")
	full := func(c *gin.Context) { c.Header("X-Full", fmt.Sprint(HasFullAccess(c))) }
	for _, tc := range []struct {
		headers, scope string
		code           int
		full           string
	}{
		{"X-API-Key: read-key", ScopeRead, 200, "false"},
		{"X-API-Key: read-key", ScopeSync, 403, "false"},
		{"X-API-Key: key", ScopeSync, 200, "true"},
		{"X-API-Key: read-key", ScopeAssignmentsWrite, 403, "false"},
		{"X-API-Key: key", ScopeAssignmentsWrite, 403, "true"},
		{"Authorization: Bearer jwt", ScopeAssignmentsWrite, 200, "true"},
		{"X-Bot-Token: bot\nX-Act-As-User: u", ScopeAssignmentsWrite, 200, "true"},
		{"Authorization: Bearer jwt", ScopeSync, 200, "true"},
		{"X-Bot-Token: bot\nX-Act-As-User: u", ScopeSync, 200, "true"},
	} {
		w := serve(tc.headers, auth, full, RequireScope(tc.scope))
		if w.Code != tc.code || w.Header().Get("X-Full") != tc.full {
			t.Errorf("%+v = %d, full %s", tc, w.Code, w.Header().Get("X-Full"))
		}
	}
	for stored, want := range map[string]string{"": "[] true", "[]": "[] true", `["read"]`: "[read] false", "garbage": "[] false"} {
		scopes := ParseScopes(stored)
		if got := fmt.Sprint(scopes, scopes == nil); got != want {
			t.Errorf("%q = %s, want %s", stored, got, want)
		}
	}
}

func TestRefreshRateLimit(t *testing.T) {
	limit := RefreshRateLimit("refresh_token", 1, 1, AuthRateLimit(1, 1))
	for i, step := range []struct {
		headers string
		want    int
	}{
		{"X-Refresh-Token: a", 200},
		{"X-Refresh-Token: a", 429},
		{"Cookie: refresh_token=a", 429},
		// Another user behind the same address.
		{"Cookie: refresh_token=b", 200},
		{"", 200},
		{"", 429},
	} {
		w := serve(step.headers, limit)
		if w.Code != step.want {
			t.Errorf("step %d = %d, want %d", i, w.Code, step.want)
		}
		if after := w.Header().Get("Retry-After"); (w.Code == 429) != (after == "60") {
			t.Errorf("step %d: Retry-After = %q", i, after)
		}
	}
}

func TestLimiterSizeIsBounded(t *testing.T) {
	l := newIPRateLimiter(1, 1, time.Hour)
	for i := 0; i < maxVisitors+10; i++ {
		l.allow(fmt.Sprint(i))
	}
	if len(l.visitors) != maxVisitors {
		t.Errorf("visitors = %d", len(l.visitors))
	}
}

func TestApiKeyRateLimitBuckets(t *testing.T) {
	limit := ApiKeyRateLimit(1, 1)
	as := func(id string) gin.HandlerFunc {
		return func(c *gin.Context) { c.Set(claimsContextKey, subject(id)) }
	}
	for _, step := range []struct {
		user, headers string
		want          int
	}{
		{"a", "", 200},
		{"a", "", 429},
		// Same address (the BFF), different user.
		{"b", "", 200},
		{"a", "X-API-Key: rsk_12345678aaaa", 200},
		{"a", "Authorization: ApiKey rsk_12345678aaaa", 429},
		{"a", "X-API-Key: short", 200},
		{"", "", 200},
		{"", "", 429},
	} {
		chain := []gin.HandlerFunc{limit}
		if step.user != "" {
			chain = []gin.HandlerFunc{as(step.user), limit}
		}
		if w := serve(step.headers, chain...); w.Code != step.want {
			t.Errorf("%+v = %d", step, w.Code)
		}
	}
}

func TestExceptBot(t *testing.T) {
	limiter := ExceptBot("tok", IPRateLimit(1, 1))
	codes := ""
	for _, headers := range []string{"", "", "X-Bot-Token: nope", "X-Bot-Token: tok", "X-Bot-Token: tok"} {
		codes += fmt.Sprint(serve(headers, limiter).Code, " ")
	}
	if codes != "200 429 429 200 200 " {
		t.Errorf("codes = %s", codes)
	}
	disabled := ExceptBot("", IPRateLimit(1, 1))
	serve("", disabled)
	if w := serve("", disabled); w.Code != 429 {
		t.Error("without a bot token nobody is exempt")
	}
}

func TestLimiterDefaultsAndCleanup(t *testing.T) {
	for name, h := range map[string]gin.HandlerFunc{
		"auth": AuthRateLimit(0, 0), "key": ApiKeyRateLimit(0, 0), "ip": IPRateLimit(0, 0), "principal": PrincipalRateLimit(0, 0),
	} {
		if w := serve("", h); w.Code != 200 {
			t.Errorf("%s with defaults = %d", name, w.Code)
		}
	}
	one := AuthRateLimit(1, 1)
	serve("", one)
	if w := serve("", one); w.Code != 429 {
		t.Errorf("AuthRateLimit = %d", w.Code)
	}

	l := newIPRateLimiter(1, 1, time.Minute)
	l.allow("old")
	l.visitors["old"].lastSeen = time.Now().Add(-2 * time.Minute)
	l.lastCleanup = time.Now().Add(-2 * time.Minute)
	l.allow("new")
	if _, kept := l.visitors["old"]; kept || len(l.visitors) != 1 {
		t.Errorf("visitors = %v", l.visitors)
	}
}

func TestMaintenance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Maintenance())
	r.NoRoute(func(c *gin.Context) { c.Status(200) })
	get := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	for value, want := range map[string]bool{"": false, "false": false, "true": true, " ON ": true, "1": true} {
		t.Setenv("MAINTENANCE_MODE", value)
		if MaintenanceActive() != want {
			t.Errorf("%q active = %v", value, !want)
		}
	}
	t.Setenv("MAINTENANCE_MODE", "1")
	t.Setenv("MAINTENANCE_MESSAGE", "")
	if w := get("GET", "/v1/user"); w.Code != 503 || !strings.Contains(w.Body.String(), defaultMaintenanceMessage) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	t.Setenv("MAINTENANCE_MESSAGE", "sebentar")
	if w := get("GET", "/v1/user"); !strings.Contains(w.Body.String(), "sebentar") {
		t.Errorf("%s", w.Body)
	}
	for _, path := range []string{"/livez", "/healthz", "/readyz", "/metrics"} {
		if w := get("GET", path); w.Code == 503 {
			t.Errorf("%s must stay reachable", path)
		}
	}
	if w := get("OPTIONS", "/v1/user"); w.Code == 503 {
		t.Error("preflight must pass, or browsers hide the maintenance message")
	}
}

func TestTimeoutContext(t *testing.T) {
	var left time.Duration
	probe := func(c *gin.Context) {
		deadline, _ := c.Request.Context().Deadline()
		left = time.Until(deadline)
	}
	serve("", TimeoutContext(0), probe)
	if left < 14*time.Second || left > 15*time.Second {
		t.Errorf("default = %v", left)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(TimeoutContext(1))
	r.GET("/slow", func(c *gin.Context) { <-c.Request.Context().Done() })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/slow", nil).WithContext(context.Background()))
	if w.Code != 504 {
		t.Errorf("code = %d", w.Code)
	}
}

func TestMetricsLabelsAreBounded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(HTTPMetrics())
	r.GET("/u/:id", func(c *gin.Context) {})
	r.GET("/metrics", PrometheusHandler())
	for _, request := range [][2]string{{"GET", "/u/42"}, {"GET", "/secret-path"}, {"EVILMETHOD", "/x"}} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(request[0], request[1], nil))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	body := w.Body.String()
	for _, want := range []string{`path="/u/:id"`, `path="unmatched"`, `method="other"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, bad := range []string{"secret-path", "EVILMETHOD", "/u/42"} {
		if strings.Contains(body, bad) {
			t.Errorf("client input %q became a label", bad)
		}
	}
}

func TestLogLevelForStatus(t *testing.T) {
	for status, want := range map[int]string{200: "info", 399: "info", 400: "warn", 499: "warn", 500: "error"} {
		if got := logLevelForStatus(status); got != want {
			t.Errorf("%d = %s", status, got)
		}
	}
}
