package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type RefreshToken struct {
	ID        string     `gorm:"primaryKey;size:36"`
	UserID    string     `gorm:"index;not null"`
	TokenHash string     `gorm:"uniqueIndex;not null"`
	ExpiresAt time.Time  `gorm:"index;not null"`
	RevokedAt *time.Time `gorm:"index"`
	// RevokedReason explains why the row was revoked, which determines whether
	// the reuse-grace window may apply. Only "rotated" (the benign
	// concurrent-refresh race) earns grace; "logout", "reuse" and "expired"
	// never do. Empty for rows written before this column existed, which are
	// treated as non-grace to stay on the safe side.
	RevokedReason string `gorm:"column:revoked_reason;size:16;index"`
	// Client distinguishes web (cookie/BFF) vs mobile (native/KMP).
	// Values: "web" (default) or "mobile". Used to apply per-client TTL on rotation.
	Client    string `gorm:"size:16;not null;default:web;index"`
	UserAgent string
	IPAddress string
	// SessionStartedAt = waktu login awal; disalin ke setiap token hasil
	// rotasi agar batas umur absolut sesi bisa ditegakkan. Nullable untuk
	// baris lama (fallback ke CreatedAt).
	SessionStartedAt *time.Time `gorm:"index"`
	CreatedAt        time.Time
	UpdatedAt        time.Time

	User User `gorm:"foreignKey:UserID"`
}

func (t *RefreshToken) BeforeCreate(_ *gorm.DB) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	if t.Client == "" {
		t.Client = "web"
	}
	return nil
}
