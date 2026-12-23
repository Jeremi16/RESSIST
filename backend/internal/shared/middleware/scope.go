package middleware

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
)

// API key scopes.
const (
	// ScopeRead opens the GET endpoints.
	ScopeRead = "read"
	// ScopeSync opens the endpoints that make the server fetch from the LMS.
	ScopeSync = "sync"
	// ScopeAssignmentsWrite lets a key mark assignments as completed.
	ScopeAssignmentsWrite = "assignments:write"
)

// GrantableScopes are the scopes a key can be created with.
var GrantableScopes = []string{ScopeRead, ScopeSync, ScopeAssignmentsWrite}

// ErrInvalidAPIKey is wrapped by every error that means the key itself is not
// usable. Any other validator error is a server failure.
var ErrInvalidAPIKey = errors.New("invalid api key")

// ValidScope reports whether scope can be granted to an API key.
func ValidScope(scope string) bool { return slices.Contains(GrantableScopes, scope) }

// ParseScopes reads the stored JSON array. Keys created before scopes were
// enforced hold "[]" and keep the access they had, which is the nil result. A value
// that cannot be read grants nothing.
func ParseScopes(stored string) []string {
	var scopes []string
	if stored == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(stored), &scopes); err != nil {
		return []string{}
	}
	if len(scopes) == 0 {
		return nil
	}
	return scopes
}

// HasFullAccess reports whether the caller acts as the user without
// restriction: a JWT, the bot, or a legacy API key. False for a scoped key.
func HasFullAccess(c *gin.Context) bool {
	claims, ok := GetAccessClaims(c)
	return ok && claims.Scopes == nil
}

// allows reports whether the credential covers scope. A legacy key never could
// complete assignments, so it does not gain that now.
func (c *AccessClaims) allows(scope string) bool {
	if !c.APIKey {
		return true
	}
	if c.Scopes == nil {
		return scope != ScopeAssignmentsWrite
	}
	return slices.Contains(c.Scopes, scope)
}

// RequireScope rejects API keys that lack scope. A JWT and the bot pass.
func RequireScope(scope string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := GetAccessClaims(c)
		if ok && !claims.allows(scope) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient scope", "required_scope": scope})
			return
		}
		c.Next()
	}
}
