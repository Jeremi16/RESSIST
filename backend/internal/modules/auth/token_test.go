package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jeremi16/ressist-api/internal/models"
)

func TestTokenRoundTrip(t *testing.T) {
	svc, err := NewTokenService("secret", 0, "iss", "aud")
	if err != nil {
		t.Fatal(err)
	}
	raw, expires, err := svc.GenerateAccessToken(models.User{ID: "u1", Email: "a@b", Name: "Ani"})
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(expires); left < 14*time.Minute || left > 15*time.Minute {
		t.Errorf("default ttl = %v", left)
	}
	claims, err := svc.ParseAccessToken(raw)
	if err != nil || claims.Subject != "u1" || claims.Email != "a@b" || claims.Name != "Ani" {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
	if _, err := NewTokenService("", 1, "", ""); err == nil {
		t.Error("an empty secret must be refused")
	}
}

func TestParseRejectsForeignTokens(t *testing.T) {
	svc, _ := NewTokenService("secret", 15, "iss", "aud")
	sign := func(secret, iss, aud string, expires time.Time) string {
		raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
			Subject: "u", Issuer: iss, Audience: jwt.ClaimStrings{aud}, ExpiresAt: jwt.NewNumericDate(expires),
		}).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	later := time.Now().Add(time.Hour)
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{Subject: "u", Issuer: "iss", Audience: jwt.ClaimStrings{"aud"}}).
		SignedString(jwt.UnsafeAllowNoneSignatureType)
	for name, raw := range map[string]string{
		"garbage":        "x.y.z",
		"empty":          "",
		"alg none":       none,
		"other secret":   sign("other", "iss", "aud", later),
		"other issuer":   sign("secret", "x", "aud", later),
		"other audience": sign("secret", "iss", "x", later),
		"expired":        sign("secret", "iss", "aud", time.Now().Add(-time.Minute)),
	} {
		if _, err := svc.ParseAccessToken(raw); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := svc.ParseAccessToken(sign("secret", "iss", "aud", time.Now().Add(-10*time.Second))); err != nil {
		t.Errorf("10s of clock skew must be tolerated: %v", err)
	}
}
