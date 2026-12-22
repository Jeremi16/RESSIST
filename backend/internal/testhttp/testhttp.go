// Package testhttp calls one gin handler the way the router would.
package testhttp

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
)

// Response is a recorded reply with its JSON object decoded, if it was one.
type Response struct {
	*httptest.ResponseRecorder
	JSON map[string]any
}

// Call serves handler at route (such as "/users/:id"; "" means target's path)
// and requests "METHOD /target". A non-empty userID is the authenticated user.
func Call(t testing.TB, handler gin.HandlerFunc, route, request, userID, body string) Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	method, target, ok := strings.Cut(request, " ")
	if !ok {
		t.Fatalf("request %q must look like \"GET /path\"", request)
	}
	if route == "" {
		route, _, _ = strings.Cut(target, "?")
	}

	engine := gin.New()
	chain := []gin.HandlerFunc{handler}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if userID != "" {
		const token = "test"
		chain = append([]gin.HandlerFunc{middleware.BotOrAccessToken(nil, token)}, chain...)
		req.Header.Set("X-Bot-Token", token)
		req.Header.Set("X-Act-As-User", userID)
	}
	engine.Handle(method, route, chain...)

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	response := Response{ResponseRecorder: w}
	_ = json.Unmarshal(w.Body.Bytes(), &response.JSON)
	return response
}

// Expect fails the test unless the status matches.
func (r Response) Expect(t testing.TB, status int) Response {
	t.Helper()
	if r.Code != status {
		t.Fatalf("status = %d, want %d; body %s", r.Code, status, r.Body.String())
	}
	return r
}
