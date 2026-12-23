package retention

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

// Config holds retention policy knobs.
type Config struct {
	Enabled       bool
	RetentionDays int
	Cron          string
	// BatchSize bounds how many rows one DELETE touches, so the job never
	// holds a long lock on the events table.
	BatchSize int
}

// Scheduler periodically prunes old event rows.
//
// Without retention, every query bound added elsewhere (LIMIT, deadline
// filters) only postpones growth: the table still accumulates one row per
// assignment per user forever, and index scans get slower every semester.
type Scheduler struct {
	db   *gorm.DB
	cfg  Config
	cron *cron.Cron
}

// NewScheduler creates a retention scheduler.
func NewScheduler(db *gorm.DB, cfg Config) *Scheduler {
	return &Scheduler{
		db:   db,
		cfg:  cfg,
		cron: cron.New(cron.WithLocation(time.FixedZone("WIB", 7*3600))),
	}
}

// Start registers the prune job and blocks until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) error {
	if s.cfg.Cron == "" {
		s.cfg.Cron = "30 3 * * *" // 03:30 WIB, outside exam hours
	}
	if _, err := s.cron.AddFunc(s.cfg.Cron, func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := s.PruneOnce(bgCtx); err != nil {
			log.Printf("[retention] prune failed: %v", err)
		}
	}); err != nil {
		return err
	}

	s.cron.Start()
	log.Printf("[retention] scheduler started (cron=%s, retention=%d days)", s.cfg.Cron, s.cfg.RetentionDays)

	<-ctx.Done()
	s.cron.Stop()
	return ctx.Err()
}

// refreshTokenGrace keeps expired refresh tokens a little longer, so a late
// client still gets "expired" rather than "invalid".
const refreshTokenGrace = 7 * 24 * time.Hour

// PruneOnce deletes old events and expired refresh tokens. A failure of one
// does not skip the other.
func (s *Scheduler) PruneOnce(ctx context.Context) error {
	return errors.Join(s.pruneEvents(ctx), s.pruneRefreshTokens(ctx))
}

// pruneRefreshTokens deletes tokens that expired. Every refresh adds a row.
// Revoked ones stay until they expire: reuse detection needs them.
func (s *Scheduler) pruneRefreshTokens(ctx context.Context) error {
	cutoff := time.Now().UTC().Add(-refreshTokenGrace)
	total, err := s.pruneBatches(ctx, &models.RefreshToken{}, func(db *gorm.DB) *gorm.DB {
		return db.Where("expires_at < ?", cutoff)
	})
	if total > 0 {
		log.Printf("[retention] pruned %d expired refresh tokens", total)
	}
	if err != nil {
		return fmt.Errorf("prune refresh tokens: %w", err)
	}
	return nil
}

// pruneEvents deletes completed/missed events older than the retention window.
//
// Pending rows are deliberately never deleted: they are the user's live
// to-do list, and a task with a deadline 100 days ago that was never marked
// done is still something the user may care about.
func (s *Scheduler) pruneEvents(ctx context.Context) error {
	days := s.cfg.RetentionDays
	if days <= 0 {
		days = 90
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days)
	total, err := s.pruneBatches(ctx, &models.Event{}, func(db *gorm.DB) *gorm.DB {
		return db.Where("deadline < ?", cutoff).
			Where("(status IN ? OR completed = ?)", []string{"completed", "missed"}, true)
	})
	if total > 0 {
		log.Printf("[retention] pruned %d events older than %s", total, cutoff.Format(time.RFC3339))
	}
	if err != nil {
		return fmt.Errorf("prune events: %w", err)
	}
	return nil
}

// pruneBatches deletes the rows of model selected by match in bounded batches
// and returns how many it deleted, also on error.
func (s *Scheduler) pruneBatches(ctx context.Context, model interface{}, match func(*gorm.DB) *gorm.DB) (int64, error) {
	batch := s.cfg.BatchSize
	if batch <= 0 {
		batch = 5000
	}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		// Selecting the ids first keeps the DELETE statement small.
		var ids []string
		if err := match(s.db.WithContext(ctx).Model(model)).Limit(batch).Pluck("id", &ids).Error; err != nil {
			return total, err
		}
		if len(ids) == 0 {
			return total, nil
		}
		res := s.db.WithContext(ctx).Where("id IN ?", ids).Delete(model)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if len(ids) < batch {
			return total, nil
		}
	}
}
