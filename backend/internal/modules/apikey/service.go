package apikey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrTooManyKeys   = errors.New("too many api keys")
	ErrNotFound      = fmt.Errorf("%w: not found", middleware.ErrInvalidAPIKey)
	ErrExpired       = fmt.Errorf("%w: expired", middleware.ErrInvalidAPIKey)
	ErrRevoked       = fmt.Errorf("%w: revoked", middleware.ErrInvalidAPIKey)
	ErrInvalidName   = errors.New("invalid name")
	ErrInvalidExpiry = errors.New("invalid expiry")
	ErrInvalidScope  = errors.New("invalid scope")
)

type Service struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewService(db *gorm.DB, cfg *config.Config) *Service {
	return &Service{db: db, cfg: cfg}
}

func hashKey(raw string) string {
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}

func generateRawKey(cfg *config.Config) (raw string, prefix string, err error) {
	prefixStr := cfg.ApiKeyPrefix
	if prefixStr == "" {
		prefixStr = "rsk_"
	}
	// 32 random bytes -> ~43 chars base64url raw
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(b)
	raw = prefixStr + encoded
	if len(raw) > 12 {
		prefix = raw[:12]
	} else {
		prefix = raw
	}
	return raw, prefix, nil
}

// normalizeScopes returns the scopes as stored: known, unique and sorted.
// No scopes means read-only, never the unrestricted legacy "[]".
func normalizeScopes(scopes []string) (string, error) {
	if len(scopes) == 0 {
		scopes = []string{middleware.ScopeRead}
	}
	scopes = slices.Clone(scopes)
	for _, scope := range scopes {
		if !middleware.ValidScope(scope) {
			return "", ErrInvalidScope
		}
	}
	slices.Sort(scopes)
	encoded, err := json.Marshal(slices.Compact(scopes))
	return string(encoded), err
}

// Create creates a new API key for user, returns the raw key once.
func (s *Service) Create(ctx context.Context, userID string, name string, expiresInDays *int, scopes ...string) (*models.ApiKey, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return nil, "", ErrInvalidName
	}
	storedScopes, err := normalizeScopes(scopes)
	if err != nil {
		return nil, "", err
	}
	max := s.cfg.ApiKeyMaxPerUser
	if max <= 0 {
		max = 5
	}

	var expiresAt *time.Time
	defaultDays := s.cfg.ApiKeyDefaultExpiryDays
	if defaultDays <= 0 {
		defaultDays = 90
	}
	d := defaultDays
	if expiresInDays != nil {
		d = *expiresInDays
	}
	// Upper bound lowered from 3650: a decade-long credential is effectively
	// permanent, which is what the default expiry exists to prevent.
	if d <= 0 || d > 365 {
		return nil, "", ErrInvalidExpiry
	}
	t := time.Now().UTC().Add(time.Duration(d) * 24 * time.Hour)
	expiresAt = &t

	raw, prefix, err := generateRawKey(s.cfg)
	if err != nil {
		return nil, "", err
	}
	keyHash := hashKey(raw)

	record := &models.ApiKey{
		UserID:    userID,
		Name:      name,
		Prefix:    prefix,
		KeyHash:   keyHash,
		Scopes:    storedScopes,
		ExpiresAt: expiresAt,
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Locking the owner makes concurrent requests count one after the
		// other, so they cannot all pass the limit.
		var owner models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", userID).First(&owner).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&models.ApiKey{}).Where("user_id = ? AND revoked_at IS NULL", userID).Count(&count).Error; err != nil {
			return err
		}
		if int(count) >= max {
			return fmt.Errorf("%w: max %d", ErrTooManyKeys, max)
		}
		return tx.Create(record).Error
	})
	if err != nil {
		return nil, "", err
	}
	return record, raw, nil
}

func (s *Service) List(ctx context.Context, userID string) ([]models.ApiKey, error) {
	var keys []models.ApiKey
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("created_at DESC").Find(&keys).Error; err != nil {
		return nil, err
	}
	return keys, nil
}

func (s *Service) Revoke(ctx context.Context, userID, keyID string) error {
	var key models.ApiKey
	if err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", keyID, userID).First(&key).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if key.RevokedAt != nil {
		return nil // already revoked
	}
	now := time.Now().UTC()
	return s.db.WithContext(ctx).Model(&models.ApiKey{}).Where("id = ?", keyID).Update("revoked_at", now).Error
}

// lastUsedResolution limits last_used_at to one write per key per interval.
const lastUsedResolution = 5 * time.Minute

// ValidateApiKey implements middleware.ApiKeyValidator — returns AccessClaims for user.
func (s *Service) ValidateApiKey(ctx context.Context, raw string) (*middleware.AccessClaims, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrNotFound
	}
	h := hashKey(raw)
	var key models.ApiKey
	if err := s.db.WithContext(ctx).Where("key_hash = ?", h).First(&key).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if key.RevokedAt != nil {
		return nil, ErrRevoked
	}
	if key.ExpiresAt != nil && time.Now().UTC().After(*key.ExpiresAt) {
		return nil, ErrExpired
	}
	var user models.User
	if err := s.db.WithContext(ctx).Select("id", "email", "name").Where("id = ?", key.UserID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	// async update last_used_at (best effort, don't block)
	if now := time.Now().UTC(); key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) > lastUsedResolution {
		go func(id string) {
			// The request may be over before this runs.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = s.db.WithContext(ctx).Model(&models.ApiKey{}).Where("id = ?", id).Update("last_used_at", now).Error
		}(key.ID)
	}

	claims := &middleware.AccessClaims{
		Email:  user.Email,
		Name:   user.Name,
		Scopes: middleware.ParseScopes(key.Scopes),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: user.ID,
		},
	}
	return claims, nil
}
