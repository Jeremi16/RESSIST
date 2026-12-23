package lmssync

import (
	"context"
	"log"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	defaultCron = "*/15 * * * *"
	// runTimeout stays below claimMinutes, so a claim outlives its run.
	runTimeout = 14 * time.Minute
	// stopTimeout bounds the wait for a cancelled run at shutdown.
	stopTimeout = 10 * time.Second
)

type Scheduler struct {
	svc  *Service
	cron *cron.Cron
}

func NewScheduler(svc *Service) *Scheduler {
	return &Scheduler{
		svc: svc,
		cron: cron.New(
			cron.WithLocation(time.FixedZone("WIB", 7*3600)),
			cron.WithChain(cron.SkipIfStillRunning(cron.DefaultLogger)),
		),
	}
}

// Start runs the sync on schedule until ctx is cancelled. It then cancels a
// run in progress and returns once that run has released its users.
func (s *Scheduler) Start(ctx context.Context) error {
	spec := s.svc.cfg.LMSSyncCron
	if spec == "" {
		spec = defaultCron
	}
	if _, err := s.cron.AddFunc(spec, func() {
		runCtx, cancel := context.WithTimeout(ctx, runTimeout)
		defer cancel()
		s.svc.SyncBatch(runCtx)
	}); err != nil {
		return err
	}

	s.cron.Start()
	log.Printf("[lmssync] scheduler started (cron=%s)", spec)

	<-ctx.Done()
	select {
	case <-s.cron.Stop().Done():
		log.Printf("[lmssync] scheduler stopped")
	case <-time.After(stopTimeout):
		log.Printf("[lmssync] scheduler stopped while a run was still finishing")
	}
	return nil
}
