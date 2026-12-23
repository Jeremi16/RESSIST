package middleware

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type AccessClaims struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	// APIKey and Scopes describe the credential, never part of a JWT. Nil
	// scopes on an API key mean one from before scopes were enforced.
	APIKey bool     `json:"-"`
	Scopes []string `json:"-"`
	jwt.RegisteredClaims
}

type TokenParser interface {
	ParseAccessToken(raw string) (*AccessClaims, error)
}

type ApiKeyValidator interface {
	// ValidateApiKey wraps ErrInvalidAPIKey when the key is not usable.
	ValidateApiKey(ctx context.Context, raw string) (*AccessClaims, error)
}

const claimsContextKey = "access_claims"

func AccessToken(parser TokenParser) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
			return
		}
		rawToken := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		claims, err := parser.ParseAccessToken(rawToken)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid access token"})
			return
		}
		c.Set(claimsContextKey, claims)
		c.Next()
	}
}

func GetAccessClaims(c *gin.Context) (*AccessClaims, bool) {
	claimsValue, ok := c.Get(claimsContextKey)
	if !ok {
		return nil, false
	}
	claims, ok := claimsValue.(*AccessClaims)
	return claims, ok
}

// APIKeyOrJWT tries X-API-Key / Authorization: ApiKey first, then falls back to Bearer JWT.
// This allows external programmatic access without opening the website.
func APIKeyOrJWT(parser TokenParser, validator ApiKeyValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawApiKey := strings.TrimSpace(c.GetHeader("X-API-Key"))
		if rawApiKey == "" {
			auth := c.GetHeader("Authorization")
			if strings.HasPrefix(auth, "ApiKey ") {
				rawApiKey = strings.TrimSpace(strings.TrimPrefix(auth, "ApiKey "))
			} else if strings.HasPrefix(auth, "apikey ") {
				rawApiKey = strings.TrimSpace(strings.TrimPrefix(auth, "apikey "))
			}
		}
		if rawApiKey != "" {
			claims, err := validator.ValidateApiKey(c.Request.Context(), rawApiKey)
			if err != nil && !errors.Is(err, ErrInvalidAPIKey) {
				// A database failure says nothing about the key; 401 would
				// make clients throw a working one away.
				log.Printf("[apikey] validation failed: %v", err)
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "temporarily unavailable"})
				return
			}
			if err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid api key"})
				return
			}
			claims.APIKey = true
			c.Set(claimsContextKey, claims)
			c.Next()
			return
		}
		// fallback to JWT Bearer
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
			return
		}
		rawToken := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		claims, err := parser.ParseAccessToken(rawToken)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid access token"})
			return
		}
		c.Set(claimsContextKey, claims)
		c.Next()
	}
}

func AuthenticatedUserID(c *gin.Context) (string, bool) {
	claims, ok := GetAccessClaims(c)
	if !ok || strings.TrimSpace(claims.Subject) == "" {
		return "", false
	}
	return claims.Subject, true
}
