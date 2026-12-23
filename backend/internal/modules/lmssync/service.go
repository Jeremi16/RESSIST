package lmssync

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar"
	"github.com/jeremi16/ressist-api/internal/pkg/metrics"
	"gorm.io/gorm"
)

const (
	defaultIntervalHours = 6
	claimMinutes         = 15
)

// Service handles batch LMS sync.
type Service struct {
	cfg *config.Config
	db  *gorm.DB
	cal *calendar.Service
}

// New creates a new lmssync Service.
func New(cfg *config.Config, db *gorm.DB, cal *calendar.Service) *Service {
	return &Service{cfg: cfg, db: db, cal: cal}
}

// dueUser is a claimed user with the providers that need a sync now.
type dueUser struct {
	models.User `gorm:"embedded"`
	MoodleDue   bool
	GoogleDue   bool
}

func (u *dueUser) providers() []string {
	var due []string
	if u.MoodleDue {
		due = append(due, "moodle")
	}
	if u.GoogleDue {
		due = append(due, "google_classroom")
	}
	return due
}

// dueSQL is true when a provider's last success is older than the interval
// and it is not waiting out earlier failures. The wait doubles from 15 minutes
// up to a day; an account that must be reconnected waits a day at once. Without
// it, accounts that always fail stay the oldest and fill every batch.
func dueSQL(usable, prefix, lastSynced string, intervalHours int) string {
	return fmt.Sprintf(`(%[1]s
		AND (%[3]s IS NULL OR %[3]s < NOW() - interval '%[4]d hours')
		AND (%[2]s_sync_failures = 0 OR %[2]s_sync_failed_at IS NULL OR %[2]s_sync_failed_at < NOW() -
			CASE WHEN %[2]s_sync_error = '%[5]s' THEN interval '24 hours'
			ELSE LEAST(interval '15 minutes' * power(2, LEAST(%[2]s_sync_failures - 1, 10)), interval '24 hours') END))`,
		usable, prefix, lastSynced, intervalHours, models.SyncErrorReauth)
}

// claim reserves up to limit users for this process, oldest sync first.
//
// The claim is a column rather than a row lock: the sync does HTTP calls long
// after this statement ends, and other replicas must keep skipping the user.
// It expires by itself if the process dies.
func (s *Service) claim(ctx context.Context, limit int) ([]dueUser, error) {
	hours := s.cfg.LMSSyncIntervalHours
	if hours <= 0 {
		hours = defaultIntervalHours
	}
	// Only providers GetEnabledProviders would sync count as usable.
	moodle := dueSQL(`moodle_enabled AND COALESCE(moodle_calendar_url, '') <> ''`, "moodle", "moodle_last_synced_at", hours)
	google := dueSQL(`google_classroom_enabled AND COALESCE(google_access_token, '') <> ''`, "google", "google_classroom_last_synced_at", hours)

	var users []dueUser
	err := s.db.WithContext(ctx).Raw(`
		UPDATE users SET sync_claimed_until = NOW() + make_interval(mins => ?)
		WHERE id IN (
			SELECT id FROM users
			WHERE (sync_claimed_until IS NULL OR sync_claimed_until < NOW())
			  AND (`+moodle+` OR `+google+`)
			ORDER BY LEAST(
				CASE WHEN `+moodle+` THEN COALESCE(moodle_last_synced_at, '-infinity') END,
				CASE WHEN `+google+` THEN COALESCE(google_classroom_last_synced_at, '-infinity') END), id
			LIMIT ? FOR UPDATE SKIP LOCKED
		)
		RETURNING *, `+moodle+` AS moodle_due, `+google+` AS google_due`, claimMinutes, limit).Scan(&users).Error
	return users, err
}

// release returns users to the queue. It also has to work after shutdown
// cancelled the run, so it does not take the run's context.
func (s *Service) release(ids ...string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.db.WithContext(ctx).Model(&models.User{}).Where("id IN ?", ids).
		UpdateColumn("sync_claimed_until", nil).Error; err != nil {
		log.Printf("[lmssync] releasing %d users failed: %v", len(ids), err)
	}
}

// SyncBatch syncs every user with a due provider, batch by batch, until none
// are left or ctx ends. A user is handled at most once per call.
func (s *Service) SyncBatch(ctx context.Context) {
	batchSize := s.cfg.LMSSyncBatchSize
	if batchSize <= 0 {
		batchSize = 200
	}
	seen := make(map[string]bool)
	succeeded, failed := 0, 0
	for ctx.Err() == nil {
		claimed, err := s.claim(ctx, batchSize)
		if err != nil {
			log.Printf("[lmssync] claim batch failed: %v", err)
			break
		}
		// A user comes back only when their outcome could not be stored.
		batch, repeated := claimed[:0:0], []string(nil)
		for _, u := range claimed {
			if seen[u.ID] {
				repeated = append(repeated, u.ID)
				continue
			}
			seen[u.ID] = true
			batch = append(batch, u)
		}
		if len(repeated) > 0 {
			s.release(repeated...)
		}
		if len(batch) == 0 {
			break
		}
		ok, bad := s.syncUsers(ctx, batch)
		succeeded, failed = succeeded+ok, failed+bad
	}

	metrics.LMSSyncLastRun.SetToCurrentTime()
	metrics.LMSSyncBatchUsers.Set(float64(len(seen)))
	if len(seen) > 0 {
		log.Printf("[lmssync] run done: users=%d success=%d failed=%d", len(seen), succeeded, failed)
	}
	if ctx.Err() != nil {
		log.Printf("[lmssync] run stopped early (%v); the rest waits for the next tick", ctx.Err())
	}
}

func (s *Service) syncUsers(ctx context.Context, users []dueUser) (succeeded, failed int) {
	concurrency := s.cfg.LMSSyncConcurrency
	if concurrency <= 0 {
		concurrency = 2
	}
	timeout := time.Duration(s.cfg.LMSSyncTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 90 * time.Second
	}

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := range users {
		sem <- struct{}{}
		if ctx.Err() != nil {
			rest := make([]string, 0, len(users)-i)
			for _, u := range users[i:] {
				rest = append(rest, u.ID)
			}
			s.release(rest...)
			break
		}
		wg.Add(1)
		go func(user *dueUser) {
			defer wg.Done()
			defer func() { <-sem }()
			defer s.release(user.ID)
			userCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			_, _, ok, bad := s.cal.SyncProviders(userCtx, &user.User, user.providers())
			mu.Lock()
			defer mu.Unlock()
			if ok > 0 {
				succeeded++
			} else if bad > 0 {
				failed++
			}
		}(&users[i])
	}
	wg.Wait()
	return succeeded, failed
}
