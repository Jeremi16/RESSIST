package models

import (
	"time"

	"github.com/google/uuid"
	_ "github.com/jeremi16/ressist-api/internal/pkg/secretbox" // registers the "secret" serializer
	"gorm.io/gorm"
)

type User struct {
	ID               string `gorm:"primaryKey;size:36"`
	Email            string `gorm:"uniqueIndex;not null"`
	Name             string
	AvatarURL        string  `gorm:"column:avatar_url"`
	GoogleID         string  `gorm:"column:google_id;uniqueIndex"`
	EmailVerified    bool    `gorm:"column:email_verified"`
	WhatsAppNumber   *string `gorm:"column:whatsapp_number"`
	WhatsAppEnabled  bool    `gorm:"column:whatsapp_enabled;default:true"`
	TelegramUsername *string
	// Unique per user: two rows must never share a chat id, otherwise
	// resolving a chat back to a user is ambiguous. Partial index so the many
	// NULL rows (unbound users) do not collide.
	TelegramChatID         *string    `gorm:"column:telegram_chat_id;uniqueIndex:idx_users_telegram_chat_id,where:telegram_chat_id IS NOT NULL"`
	TelegramEnabled        bool       `gorm:"column:telegram_enabled;default:true"`
	TelegramVerifyCode     *string    `gorm:"column:telegram_verify_code;index"`
	TelegramVerifyExpires  *time.Time `gorm:"column:telegram_verify_expires"`
	MoodleEnabled          bool       `gorm:"column:moodle_enabled;default:false"`
	MoodleCalendarURL      *string    `gorm:"column:moodle_calendar_url;serializer:secret"`
	GoogleClassroomEnabled bool       `gorm:"column:google_classroom_enabled;default:false"`
	GoogleAccessToken      *string    `gorm:"column:google_access_token;serializer:secret"`
	GoogleRefreshToken     *string    `gorm:"column:google_refresh_token;serializer:secret"`
	GoogleTokenExpiry      *time.Time `gorm:"column:google_token_expiry"`
	ReminderHours          string     `gorm:"column:reminder_hours;default:'[24,12,6,1]'"`
	MorningBriefing        bool       `gorm:"column:morning_briefing;default:false"`
	MutedCourses           string     `gorm:"column:muted_courses;default:'[]'"`
	CourseAliases          string     `gorm:"column:course_aliases;default:'{}'"`
	CourseKeywordFilters   string     `gorm:"column:course_keyword_filters;default:'{}'"`
	CourseClassFilters     string     `gorm:"column:course_class_filters;default:'{}'"`
	ClassCode              *string    `gorm:"column:class_code"`
	AvailableClassCodes    string     `gorm:"column:available_class_codes;default:'[]'"`
	LMSLastSyncedAt        *time.Time `gorm:"column:lms_last_synced_at"`
	MoodleLastSyncedAt     *time.Time `gorm:"column:moodle_last_synced_at;index"`
	GoogleLastSyncedAt     *time.Time `gorm:"column:google_classroom_last_synced_at;index"`
	// Outcome of the last sync per provider. The error is one of the SyncError
	// codes, empty after a success. Failures counts consecutive failures and
	// spaces out the retries.
	MoodleSyncError    string     `gorm:"column:moodle_sync_error;size:32;not null;default:''"`
	MoodleSyncFailedAt *time.Time `gorm:"column:moodle_sync_failed_at"`
	MoodleSyncFailures int        `gorm:"column:moodle_sync_failures;not null;default:0"`
	GoogleSyncError    string     `gorm:"column:google_sync_error;size:32;not null;default:''"`
	GoogleSyncFailedAt *time.Time `gorm:"column:google_sync_failed_at"`
	GoogleSyncFailures int        `gorm:"column:google_sync_failures;not null;default:0"`
	// SyncClaimedUntil marks a user as being synced by one replica. A claimed
	// user is skipped by other replicas until the claim expires. Needed because
	// SELECT ... FOR UPDATE SKIP LOCKED releases its locks when the statement
	// ends, while the actual sync work happens afterwards.
	SyncClaimedUntil *time.Time `gorm:"column:sync_claimed_until;index"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Values of MoodleSyncError and GoogleSyncError.
const (
	// SyncErrorReauth means the user has to connect the provider again.
	SyncErrorReauth = "reauth_required"
	// SyncErrorFetch is any other failure; the next sync may succeed.
	SyncErrorFetch = "fetch_failed"
)

func (u *User) BeforeCreate(_ *gorm.DB) error {
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	return nil
}
