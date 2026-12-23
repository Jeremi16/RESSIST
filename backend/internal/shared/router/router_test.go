package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jeremi16/ressist-api/internal/app"
	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"github.com/jeremi16/ressist-api/internal/shared/router"
	"github.com/jeremi16/ressist-api/internal/testdb"
)

const botToken = "bot-secret"

type api struct {
	engine *gin.Engine
	app    *app.Container
	user   *models.User
	jwt    string
	key    string
}

func setup(t *testing.T) *api {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := testdb.New(t)
	cfg := &config.Config{
		GoogleClientID: "id", GoogleClientSecret: "s", GoogleRedirectURL: "https://api.test/cb", JWTAccessSecret: "jwt",
		BotServiceToken: botToken, AllowedOrigins: []string{"https://web.test"}, AllowedCustomOrigins: []string{"app://localhost"},
		FrontendURL: "https://web.test", PreAuthRateLimitPerMinute: 1, PreAuthRateLimitBurst: 40,
	}
	c, err := app.New(cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	a := &api{app: c, user: testdb.User(t, db, nil)}
	a.engine = router.New(cfg, db, c.Auth, c.User, c.Calendar, c.Course, c.Internal, c.Assignment, c.ApiKey, c.TelegramSender)
	if a.jwt, _, err = c.Auth.Service.GenerateAccessToken(*a.user); err != nil {
		t.Fatal(err)
	}
	if _, a.key, err = c.ApiKey.Service.Create(context.Background(), a.user.ID, "k", nil); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *api) do(request, body string, headers ...string) *httptest.ResponseRecorder {
	method, path, _ := strings.Cut(request, " ")
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	a.engine.ServeHTTP(w, req)
	return w
}

// TestAccessMatrix pins which credential opens which route.
func TestAccessMatrix(t *testing.T) {
	a := setup(t)
	credentials := []struct {
		name    string
		headers []string
	}{
		{"none", nil},
		{"jwt", []string{"Authorization", "Bearer " + a.jwt}},
		{"key", []string{"X-API-Key", a.key}},
		{"bot", []string{"X-Bot-Token", botToken, "X-Act-As-User", a.user.ID}},
	}
	for route, want := range map[string]string{ // none jwt key bot
		"GET /v1/user":                        "401 200 200 401",
		"PUT /v1/user":                        "401 400 401 401",
		"POST /v1/calendar/test":              "401 400 403 401",
		"GET /v1/calendar/preview?force=true": "401 200 403 401",
		"GET /v1/user/course-aliases":         "401 200 401 401",
		"POST /v1/user/telegram/verify-code":  "401 200 401 401",
		"GET /v1/calendar/preview":            "401 200 200 401",
		"GET /v1/courses":                     "401 200 200 401",
		"GET /v1/assignments":                 "401 200 200 200",
		"POST /v1/assignments/complete":       "401 400 403 400",
		"GET /v1/api-keys":                    "401 200 401 401",
		"POST /v1/telegram/test-reminder":     "401 503 401 401",
		"GET /v1/auth/me":                     "401 200 401 401",
		"GET /auth/me":                        "401 200 401 401",
		"POST /v1/auth/sync":                  "401 200 401 401",
		"GET /internal/scheduler/due":         "401 401 401 200",
		"GET /internal/users/by-telegram/1":   "401 401 401 404",
		"GET /metrics":                        "401 401 401 200",
		"GET /livez":                          "200 200 200 200",
		"GET /readyz":                         "200 200 200 200",
		"GET /healthz":                        "200 200 200 200",
		"GET /openapi.json":                   "200 200 200 200",
		"GET /v1/openapi.json":                "200 200 200 200",
		"GET /nope":                           "404 404 404 404",
	} {
		got := make([]string, len(credentials))
		for i, c := range credentials {
			got[i] = fmt.Sprint(a.do(route, "", c.headers...).Code)
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s = %s, want %s (none jwt key bot)", route, s, want)
		}
	}
}

// Only a key created with assignments:write completes tasks, only its owner's,
// and the scope opens nothing else.
func TestWriteScope(t *testing.T) {
	a := setup(t)
	newKey := func(scopes ...string) string {
		_, raw, err := a.app.ApiKey.Service.Create(context.Background(), a.user.ID, "w", nil, scopes...)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	writeKey, legacyKey := newKey(middleware.ScopeAssignmentsWrite), newKey()
	if err := a.app.DB.Model(&models.ApiKey{}).Where("prefix = ?", legacyKey[:12]).Update("scopes", "[]").Error; err != nil {
		t.Fatal(err)
	}
	other := testdb.User(t, a.app.DB, nil)
	add := func(userID string) string {
		e := models.Event{ID: uuid.NewString(), UserID: userID, Title: "Tugas", Deadline: time.Now().Add(time.Hour), Source: "moodle"}
		if err := a.app.DB.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	mine, theirs := add(a.user.ID), add(other.ID)
	complete := func(key, id string) int {
		return a.do("POST /v1/assignments/complete", `{"assignment_id":"`+id+`"}`, "X-API-Key", key).Code
	}
	if code := a.do("GET /v1/calendar/preview?force=true", "", "X-API-Key", legacyKey).Code; code != 200 {
		t.Errorf("legacy key sync = %d", code)
	}
	for name, key := range map[string]string{"read-only": a.key, "legacy": legacyKey} {
		if code := complete(key, mine); code != 403 {
			t.Errorf("%s key = %d", name, code)
		}
	}
	if testdb.Reload[models.Event](t, a.app.DB, mine).Completed {
		t.Error("a key without the scope completed a task")
	}
	if code := complete(writeKey, theirs); code != 404 {
		t.Errorf("someone else's task = %d", code)
	}
	if code := complete(writeKey, mine); code != 200 || !testdb.Reload[models.Event](t, a.app.DB, mine).Completed {
		t.Errorf("write key = %d", code)
	}
	for route, want := range map[string]int{"GET /v1/assignments": 403, "PUT /v1/user": 401, "DELETE /v1/user": 401, "POST /v1/api-keys": 401, "POST /v1/auth/sync": 401} {
		if w := a.do(route, `{"name":"x"}`, "X-API-Key", writeKey); w.Code != want {
			t.Errorf("%s = %d", route, w.Code)
		}
	}
}

func TestBotIsNotThrottledByAddress(t *testing.T) {
	a := setup(t)
	limited := false
	for i := 0; i < 45 && !limited; i++ {
		limited = a.do("GET /v1/assignments", "").Code == 429
	}
	if !limited {
		t.Fatal("anonymous requests are never limited")
	}
	for i := 0; i < 5; i++ {
		user := testdb.User(t, a.app.DB, nil)
		if w := a.do("GET /v1/assignments", "", "X-Bot-Token", botToken, "X-Act-As-User", user.ID); w.Code != 200 {
			t.Fatalf("bot call %d = %d", i, w.Code)
		}
	}
}

// The web BFF refreshes for every user from one address.
func TestRefreshIsNotSharedPerAddress(t *testing.T) {
	a := setup(t)
	for i := 0; i < 20; i++ {
		if w := a.do("POST /v1/auth/refresh", "", "X-Refresh-Token", fmt.Sprint("t", i)); w.Code != 401 {
			t.Fatalf("user %d = %d", i, w.Code)
		}
	}
	codes := map[int]int{}
	for i := 0; i < 15; i++ {
		codes[a.do("POST /v1/auth/refresh", "", "X-Refresh-Token", "same").Code]++
	}
	if codes[401] < 10 || codes[429] == 0 {
		t.Errorf("one token: %v", codes)
	}
}

func TestPanicIsCounted(t *testing.T) {
	a := setup(t)
	a.engine.GET("/boom", func(*gin.Context) { panic("boom") })
	if w := a.do("GET /boom", ""); w.Code != 500 {
		t.Fatalf("panic = %d", w.Code)
	}
	if body := a.do("GET /metrics", "", "X-Bot-Token", botToken).Body.String(); !strings.Contains(body, `path="/boom",status="500"`) {
		t.Error("the panic is missing from the metrics")
	}
}

func TestHeadersCorsAndBodyLimit(t *testing.T) {
	a := setup(t)
	w := a.do("GET /v1/user", "", "Authorization", "Bearer "+a.jwt)
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Request-ID") == "" {
		t.Errorf("headers = %v", w.Header())
	}
	for origin, want := range map[string]string{"https://web.test": "https://web.test", "app://localhost": "app://localhost", "https://evil.test": ""} {
		w := a.do("OPTIONS /v1/user", "", "Origin", origin, "Access-Control-Request-Method", "PUT")
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
			t.Errorf("%s allowed as %q, want %q", origin, got, want)
		}
	}
	huge := `{"class_code":"` + strings.Repeat("a", 1<<20) + `"}`
	if w := a.do("PUT /v1/user", huge, "Authorization", "Bearer "+a.jwt); w.Code != 400 {
		t.Errorf("oversized body = %d", w.Code)
	}
}

func TestReadyzReportsADeadDatabase(t *testing.T) {
	a := setup(t)
	db, _ := a.app.DB.DB()
	db.Close()
	if w := a.do("GET /readyz", ""); w.Code != http.StatusServiceUnavailable {
		t.Errorf("readyz = %d", w.Code)
	}
	if w := a.do("GET /livez", ""); w.Code != 200 {
		t.Errorf("livez = %d", w.Code)
	}
}

// TestOpenAPIPathsExist fails when the published document names a route the
// server does not have.
func TestOpenAPIPathsExist(t *testing.T) {
	a := setup(t)
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(a.do("GET /openapi.json", "").Body.Bytes(), &doc); err != nil || len(doc.Paths) == 0 {
		t.Fatalf("%d paths, err %v", len(doc.Paths), err)
	}
	routes := map[string]bool{}
	for _, r := range a.engine.Routes() {
		parts := strings.Split(r.Path, "/")
		for i, p := range parts {
			if strings.HasPrefix(p, ":") {
				parts[i] = "{}"
			}
		}
		routes[r.Method+" "+strings.Join(parts, "/")] = true
	}
	for path, methods := range doc.Paths {
		parts := strings.Split(path, "/")
		for i, p := range parts {
			if strings.HasPrefix(p, "{") {
				parts[i] = "{}"
			}
		}
		for method := range methods {
			if m := strings.ToUpper(method); m == "GET" || m == "POST" || m == "PUT" || m == "DELETE" {
				if key := m + " " + strings.Join(parts, "/"); !routes[key] {
					t.Errorf("documented but missing: %s", key)
				}
			}
		}
	}
}
