package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"gorm.io/gorm"
)

var (
	ErrInvalidRefreshToken   = errors.New("invalid refresh token")
	ErrExpiredRefreshToken   = errors.New("refresh token expired")
	ErrRefreshTokenReuse     = errors.New("refresh token reuse detected")
	ErrEmailDomainNotAllowed = errors.New("email domain is not allowed")
	ErrInvalidGoogleUserInfo = errors.New("invalid google user info")
	ErrUserIdentityConflict  = errors.New("google account conflicts with existing user")
)

// Revocation reasons. These decide whether the reuse-grace window applies:
// grace exists to absorb the benign concurrent-refresh race, where two
// requests present the same token and one loses. A token revoked because the
// user logged out, or because reuse was already detected, must never be
// honoured — otherwise an attacker holding a stolen token gets a fresh session
// simply by racing the legitimate client.
const (
	// RevokeReasonRotated is set when a token is superseded by its rotation.
	// This is the only reason eligible for grace.
	RevokeReasonRotated = "rotated"
	// RevokeReasonLogout is set on explicit logout.
	RevokeReasonLogout = "logout"
	// RevokeReasonReuse is set on the whole chain when reuse is detected.
	RevokeReasonReuse = "reuse"
	// RevokeReasonExpired is set when a token aged out.
	RevokeReasonExpired = "expired"
)

// graceEligible reports whether a revoked token may still be honoured.
//
// Rows written before RevokedReason existed have an empty reason. They are
// treated as NOT eligible: we cannot prove they were benign rotations, and the
// safe failure mode is a re-login, not a session minted for a revoked token.
func graceEligible(token *models.RefreshToken) bool {
	return token.RevokedReason == RevokeReasonRotated
}

// reuseGrace adalah toleransi pemakaian ulang refresh token yang baru
// saja dirotasi. BFF (khususnya di serverless seperti Vercel) dan mobile
// (UI + SyncWorker) menembak beberapa request paralel dengan token lama
// yang sama, sehingga request yang kalah race TIDAK boleh dianggap
// pencurian token. Configurable via REFRESH_REUSE_GRACE_SECONDS (default 30).
func (s *Service) reuseGrace() time.Duration {
	if s.cfg != nil && s.cfg.RefreshReuseGraceSeconds > 0 {
		return time.Duration(s.cfg.RefreshReuseGraceSeconds) * time.Second
	}
	return 30 * time.Second
}

// RefreshTTLForClient exposes the sliding TTL for handlers so cookie maxAge
// never diverges from the DB expiry.
func (s *Service) RefreshTTLForClient(client string) time.Duration {
	return s.refreshTTLForClient(client)
}

func normalizeClient(client string) string {
	if client == "mobile" {
		return "mobile"
	}
	return "web"
}

type GoogleUserInfo struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

type Service struct {
	db       *gorm.DB
	cfg      *config.Config
	tokens   *TokenService
	oauthCfg *oauth2.Config
	// oauthNative exchanges serverAuthCode from Android native sign-in.
	// Same client ID/secret, but no web redirect URL.
	oauthNative *oauth2.Config
	client      *http.Client
}

func NewService(db *gorm.DB, cfg *config.Config, tokens *TokenService) (*Service, error) {
	if cfg.GoogleClientID == "" || cfg.GoogleClientSecret == "" || cfg.GoogleRedirectURL == "" {
		return nil, fmt.Errorf("GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET and GOOGLE_REDIRECT_URL are required")
	}
	oauthCfg := &oauth2.Config{
		ClientID:     cfg.GoogleClientID,
		ClientSecret: cfg.GoogleClientSecret,
		RedirectURL:  cfg.GoogleRedirectURL,
		Endpoint:     google.Endpoint,
		Scopes: []string{
			"openid",
			"https://www.googleapis.com/auth/userinfo.email",
			"https://www.googleapis.com/auth/userinfo.profile",
			"https://www.googleapis.com/auth/classroom.course-work.readonly",
			"https://www.googleapis.com/auth/classroom.courses.readonly",
			"https://www.googleapis.com/auth/classroom.coursework.me.readonly",
		},
	}
	oauthNative := &oauth2.Config{
		ClientID:     cfg.GoogleClientID,
		ClientSecret: cfg.GoogleClientSecret,
		RedirectURL:  "",
		Endpoint:     google.Endpoint,
		Scopes: []string{
			"openid",
			"https://www.googleapis.com/auth/userinfo.email",
			"https://www.googleapis.com/auth/userinfo.profile",
			"https://www.googleapis.com/auth/classroom.course-work.readonly",
			"https://www.googleapis.com/auth/classroom.courses.readonly",
			"https://www.googleapis.com/auth/classroom.coursework.me.readonly",
		},
	}
	return &Service{
		db:          db,
		cfg:         cfg,
		tokens:      tokens,
		oauthCfg:    oauthCfg,
		oauthNative: oauthNative,
		client:      &http.Client{Timeout: 15 * time.Second},
	}, nil
}

func (s *Service) BuildGoogleLoginURL(state string) string {
	opts := []oauth2.AuthCodeOption{
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("include_granted_scopes", "true"),
	}
	return s.oauthCfg.AuthCodeURL(state, opts...)
}

// withClient makes oauth2 use our client; its default one has no timeout.
func (s *Service) withClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.client)
}

func (s *Service) ExchangeGoogleCode(ctx context.Context, code string) (*oauth2.Token, error) {
	return s.oauthCfg.Exchange(s.withClient(ctx), code)
}

// ExchangeNativeCode exchanges a serverAuthCode obtained from Android
// native Google sign-in (no web redirect URL, no state cookie).
func (s *Service) ExchangeNativeCode(ctx context.Context, code string) (*oauth2.Token, error) {
	return s.oauthNative.Exchange(s.withClient(ctx), code)
}

// refreshTTLForClient returns the sliding TTL for a refresh token chain.
func (s *Service) refreshTTLForClient(client string) time.Duration {
	if client == "mobile" {
		hours := s.cfg.MobileRefreshTokenTTLHour
		if hours <= 0 {
			hours = 720
		}
		return time.Duration(hours) * time.Hour
	}
	hours := s.cfg.RefreshTokenTTLHour
	if hours <= 0 {
		hours = 72
	}
	return time.Duration(hours) * time.Hour
}

func (s *Service) FetchGoogleUser(ctx context.Context, accessToken string) (*GoogleUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/oauth2/v3/userinfo", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("google userinfo failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	var info GoogleUserInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (s *Service) UpsertGoogleUser(ctx context.Context, info *GoogleUserInfo) (*models.User, error) {
	if info == nil {
		return nil, ErrInvalidGoogleUserInfo
	}
	email := strings.TrimSpace(info.Email)
	googleID := strings.TrimSpace(info.Sub)
	if email == "" || googleID == "" {
		return nil, ErrInvalidGoogleUserInfo
	}
	// The domain gate below trusts the address, and an existing account is
	// matched by it, so an address Google has not verified proves nothing.
	if !info.EmailVerified {
		return nil, ErrInvalidGoogleUserInfo
	}
	if s.cfg.AllowedEmailDomain != "" {
		domain := "@" + strings.ToLower(strings.TrimSpace(s.cfg.AllowedEmailDomain))
		if !strings.HasSuffix(strings.ToLower(email), domain) {
			return nil, ErrEmailDomainNotAllowed
		}
	}
	var user models.User
	err := s.db.WithContext(ctx).Where("google_id = ?", googleID).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil {
		user.Email = email
		user.Name = info.Name
		user.AvatarURL = info.Picture
		user.GoogleID = googleID
		user.EmailVerified = info.EmailVerified
		if err := s.saveProfile(ctx, &user); err != nil {
			if isUniqueConstraintError(err) {
				return nil, ErrUserIdentityConflict
			}
			return nil, err
		}
		return &user, nil
	}
	err = s.db.WithContext(ctx).Where("email = ?", email).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil {
		existingGoogleID := strings.TrimSpace(user.GoogleID)
		if existingGoogleID != "" && existingGoogleID != googleID {
			return nil, ErrUserIdentityConflict
		}
		user.Email = email
		user.Name = info.Name
		user.AvatarURL = info.Picture
		user.GoogleID = googleID
		user.EmailVerified = info.EmailVerified
		if err := s.saveProfile(ctx, &user); err != nil {
			if isUniqueConstraintError(err) {
				return nil, ErrUserIdentityConflict
			}
			return nil, err
		}
		return &user, nil
	}
	user = models.User{
		Email:         email,
		Name:          info.Name,
		AvatarURL:     info.Picture,
		GoogleID:      googleID,
		EmailVerified: info.EmailVerified,
	}
	if err := s.db.WithContext(ctx).Create(&user).Error; err != nil {
		if isUniqueConstraintError(err) {
			return nil, ErrUserIdentityConflict
		}
		return nil, err
	}
	return &user, nil
}

// saveProfile writes only the identity columns. Save would write the whole row
// and undo settings or tokens changed since it was read.
func (s *Service) saveProfile(ctx context.Context, user *models.User) error {
	return s.db.WithContext(ctx).Model(user).
		Select("email", "name", "avatar_url", "google_id", "email_verified").
		Updates(user).Error
}

func (s *Service) UpsertGoogleTokens(ctx context.Context, userID string, token *oauth2.Token) error {
	if token == nil || strings.TrimSpace(token.AccessToken) == "" {
		return fmt.Errorf("google access token is missing")
	}
	// Map updates skip the GORM serializer, so the values are sealed here.
	accessToken, err := secretbox.Seal(token.AccessToken)
	if err != nil {
		return err
	}
	updates := map[string]interface{}{
		"google_access_token":      accessToken,
		"google_classroom_enabled": true,
		"lms_last_synced_at":       nil,
		"google_sync_error":        "",
		"google_sync_failed_at":    nil,
		"google_sync_failures":     0,
	}
	if strings.TrimSpace(token.RefreshToken) != "" {
		refreshToken, err := secretbox.Seal(token.RefreshToken)
		if err != nil {
			return err
		}
		updates["google_refresh_token"] = refreshToken
	}
	if token.Expiry.IsZero() {
		updates["google_token_expiry"] = nil
	} else {
		updates["google_token_expiry"] = token.Expiry.UTC()
	}
	return s.db.WithContext(ctx).
		Model(&models.User{}).
		Where("id = ?", userID).
		Updates(updates).Error
}

func (s *Service) GenerateAccessToken(user models.User) (string, time.Time, error) {
	return s.tokens.GenerateAccessToken(user)
}

func (s *Service) ParseAccessToken(raw string) (*middleware.AccessClaims, error) {
	return s.tokens.ParseAccessToken(raw)
}

func (s *Service) CreateRefreshToken(ctx context.Context, userID string, userAgent string, ipAddress string) (string, error) {
	return s.CreateRefreshTokenForClient(ctx, userID, userAgent, ipAddress, "web")
}

func (s *Service) CreateRefreshTokenForClient(ctx context.Context, userID string, userAgent string, ipAddress string, client string) (string, error) {
	if client != "mobile" {
		client = "web"
	}
	raw, err := generateSecureToken(48)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	record := models.RefreshToken{
		UserID:           userID,
		TokenHash:        hashToken(raw),
		ExpiresAt:        s.capExpiry(now.Add(s.refreshTTLForClient(client)), now),
		Client:           client,
		UserAgent:        userAgent,
		IPAddress:        ipAddress,
		SessionStartedAt: &now,
	}
	if err := s.db.WithContext(ctx).Create(&record).Error; err != nil {
		return "", err
	}
	return raw, nil
}

// RotateResult carries the outcome of a refresh-token rotation.
// NewRefresh is always non-empty on success: on a normal rotation it is the
// fresh token; on a grace-hit (lost rotation race) it is a compensating
// fresh token minted for the caller. Raw tokens are stored hashed, so the
// winner's token cannot be recovered — minting a new one is the only way to
// hand every racer a valid cookie/body token. The tradeoff (an attacker
// replaying a stolen token inside the short grace window also gets a fresh
// token) already existed — grace-hits previously got a valid access token.
// Reuse outside the grace window still revokes and returns ErrRefreshTokenReuse.
type RotateResult struct {
	User       *models.User
	NewRefresh string
	Client     string
	// Rotated is true for a normal single-use rotation, false when the
	// presented token was already revoked inside the grace window and a
	// compensating token was minted instead.
	Rotated bool
	// RefreshExpiresAt = expiry DB token baru (sudah dipotong batas absolut),
	// dipakai handler untuk maxAge cookie.
	RefreshExpiresAt time.Time
}

// RotateRefreshTokenEx is the preferred entry point: it also reports the
// token client (web/mobile, taken from the DB record — never inferred from
// cookies/headers) and whether a normal rotation happened.
func (s *Service) RotateRefreshTokenEx(ctx context.Context, rawToken string, userAgent string, ipAddress string) (*RotateResult, error) {
	return s.rotate(ctx, rawToken, userAgent, ipAddress)
}

// mintFreshToken creates a new valid refresh-token record for user+client.
// Used for normal rotations and for compensating grace-hit racers.
func (s *Service) mintFreshToken(ctx context.Context, user *models.User, client string, sessionStart time.Time, userAgent string, ipAddress string, now time.Time) (string, time.Time, error) {
	raw, err := generateSecureToken(48)
	if err != nil {
		return "", time.Time{}, err
	}
	record := models.RefreshToken{
		UserID:           user.ID,
		TokenHash:        hashToken(raw),
		ExpiresAt:        s.capExpiry(now.Add(s.refreshTTLForClient(client)), sessionStart),
		Client:           client,
		UserAgent:        userAgent,
		IPAddress:        ipAddress,
		SessionStartedAt: &sessionStart,
	}
	if err := s.db.WithContext(ctx).Create(&record).Error; err != nil {
		return "", time.Time{}, err
	}
	return raw, record.ExpiresAt, nil
}

// sessionStartOf mengembalikan awal sesi; baris lama tanpa kolom ini
// memakai CreatedAt (batas absolut dihitung mulai dari token itu).
func sessionStartOf(t *models.RefreshToken) time.Time {
	if t.SessionStartedAt != nil && !t.SessionStartedAt.IsZero() {
		return t.SessionStartedAt.UTC()
	}
	return t.CreatedAt.UTC()
}

// capExpiry memotong expiry agar tidak melewati batas umur absolut sesi.
func (s *Service) capExpiry(expiresAt, sessionStart time.Time) time.Time {
	if maxDays := s.cfg.RefreshTokenAbsoluteMaxDays; maxDays > 0 {
		if limit := sessionStart.Add(time.Duration(maxDays) * 24 * time.Hour); expiresAt.After(limit) {
			return limit
		}
	}
	return expiresAt
}

func (s *Service) rotate(ctx context.Context, rawToken string, userAgent string, ipAddress string) (*RotateResult, error) {
	hashed := hashToken(rawToken)
	now := time.Now().UTC()
	var existing models.RefreshToken
	err := s.db.WithContext(ctx).
		Where("token_hash = ?", hashed).
		First(&existing).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidRefreshToken
		}
		return nil, err
	}
	if existing.RevokedAt != nil {
		// Grace only for tokens revoked by rotation. A logout or a prior
		// reuse detection must never be papered over by the grace window.
		if graceEligible(&existing) && now.Sub(*existing.RevokedAt) < s.reuseGrace() {
			var user models.User
			err := s.db.WithContext(ctx).Where("id = ?", existing.UserID).First(&user).Error
			if err == nil {
				client := normalizeClient(existing.Client)
				comp, compExp, cerr := s.mintFreshToken(ctx, &user, client, sessionStartOf(&existing), userAgent, ipAddress, now)
				if cerr != nil {
					// Gagal DB: kembalikan error server (5xx), BUKAN sukses access-only.
					// Access-only membuat klien menyimpan token yang sudah revoked,
					// lalu refresh berikutnya (di luar grace) dianggap reuse → logout massal.
					return nil, cerr
				}
				return &RotateResult{User: &user, NewRefresh: comp, Client: client, Rotated: false, RefreshExpiresAt: compExp}, nil
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			}
		}
		_ = s.RevokeAllUserRefreshTokens(ctx, existing.UserID, RevokeReasonReuse)
		return nil, ErrRefreshTokenReuse
	}
	if existing.ExpiresAt.Before(now) {
		_ = s.db.WithContext(ctx).
			Model(&models.RefreshToken{}).
			Where("id = ? AND revoked_at IS NULL", existing.ID).
			Updates(map[string]interface{}{"revoked_at": &now, "revoked_reason": RevokeReasonExpired}).Error
		return nil, ErrExpiredRefreshToken
	}
	// Absolute max lifetime: even with sliding rotation, force re-login.
	if maxDays := s.cfg.RefreshTokenAbsoluteMaxDays; maxDays > 0 {
		if now.Sub(sessionStartOf(&existing)) > time.Duration(maxDays)*24*time.Hour {
			_ = s.db.WithContext(ctx).
				Model(&models.RefreshToken{}).
				Where("id = ? AND revoked_at IS NULL", existing.ID).
				Updates(map[string]interface{}{"revoked_at": &now, "revoked_reason": RevokeReasonExpired}).Error
			return nil, ErrExpiredRefreshToken
		}
	}
	var user models.User
	if err := s.db.WithContext(ctx).Where("id = ?", existing.UserID).First(&user).Error; err != nil {
		return nil, err
	}
	newRaw, err := generateSecureToken(48)
	if err != nil {
		return nil, err
	}
	client := normalizeClient(existing.Client)
	sessionStart := sessionStartOf(&existing)
	newRecord := models.RefreshToken{
		UserID:           user.ID,
		TokenHash:        hashToken(newRaw),
		ExpiresAt:        s.capExpiry(now.Add(s.refreshTTLForClient(client)), sessionStart),
		Client:           client,
		UserAgent:        userAgent,
		IPAddress:        ipAddress,
		SessionStartedAt: &sessionStart,
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		revokeResult := tx.Model(&models.RefreshToken{}).
			Where("id = ? AND revoked_at IS NULL", existing.ID).
			Updates(map[string]interface{}{"revoked_at": &now, "revoked_reason": RevokeReasonRotated})
		if revokeResult.Error != nil {
			return revokeResult.Error
		}
		if revokeResult.RowsAffected == 0 {
			return ErrRefreshTokenReuse
		}
		if err := tx.Create(&newRecord).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrRefreshTokenReuse) {
			// Kalah race rotasi concurrent (dua request baca token yang sama
			// sebagai valid, satu menang commit). Perlakukan sebagai benign:
			// mint token kompensasi agar penelepon juga dapat token valid.
			// RevokeAll HANYA untuk pemakaian ulang di luar grace window
			// (indikasi pencurian).
			var current models.RefreshToken
			if rerr := s.db.WithContext(ctx).Where("token_hash = ?", hashed).First(&current).Error; rerr != nil {
				// Gagal baca ulang = gangguan DB, bukan bukti pencurian.
				// Jangan RevokeAll; kembalikan error server (5xx).
				return nil, rerr
			}
			if graceEligible(&current) && current.RevokedAt != nil && now.Sub(*current.RevokedAt) < s.reuseGrace() {
				graceClient := normalizeClient(current.Client)
				comp, compExp, cerr := s.mintFreshToken(ctx, &user, graceClient, sessionStartOf(&current), userAgent, ipAddress, now)
				if cerr != nil {
					return nil, cerr
				}
				return &RotateResult{User: &user, NewRefresh: comp, Client: graceClient, Rotated: false, RefreshExpiresAt: compExp}, nil
			}
			_ = s.RevokeAllUserRefreshTokens(ctx, user.ID, RevokeReasonReuse)
		}
		return nil, err
	}
	return &RotateResult{User: &user, NewRefresh: newRaw, Client: client, Rotated: true, RefreshExpiresAt: newRecord.ExpiresAt}, nil
}

func (s *Service) RevokeAllUserRefreshTokens(ctx context.Context, userID string, reason string) error {
	now := time.Now().UTC()
	return s.db.WithContext(ctx).
		Model(&models.RefreshToken{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Updates(map[string]interface{}{"revoked_at": &now, "revoked_reason": reason}).Error
}

func (s *Service) RevokeRefreshToken(ctx context.Context, rawToken string) error {
	hash := hashToken(rawToken)
	now := time.Now().UTC()
	// Logout: explicitly NOT eligible for reuse grace, so a stolen token
	// cannot be revived by presenting it right after the user signs out.
	return s.db.WithContext(ctx).
		Model(&models.RefreshToken{}).
		Where("token_hash = ? AND revoked_at IS NULL", hash).
		Updates(map[string]interface{}{"revoked_at": &now, "revoked_reason": RevokeReasonLogout}).Error
}

func (s *Service) GetUserByID(ctx context.Context, userID string) (*models.User, error) {
	var user models.User
	if err := s.db.WithContext(ctx).Where("id = ?", userID).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func generateSecureToken(bytesLen int) (string, error) {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "unique violation") ||
		strings.Contains(msg, "constraint failed")
}
