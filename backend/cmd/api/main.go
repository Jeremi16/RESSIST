package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jeremi16/ressist-api/internal/app"
	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/database"
	"github.com/jeremi16/ressist-api/internal/modules/lmssync"
	"github.com/jeremi16/ressist-api/internal/modules/retention"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/shared/router"
)

func main() {
	// Release-job subcommands. The image ships a single binary, so schema
	// work is a mode of the API rather than a second container. `migrate`
	// runs the numbered migrations and exits; it never starts the server.
	//
	// docker compose run --rm api migrate
	// docker compose run --rm api migrate status
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "migrate":
			if err := runMigrate(os.Args[2:]); err != nil {
				log.Fatalf("migrate: %v", err)
			}
			return
		default:
			log.Fatalf("unknown command %q (supported: migrate)", os.Args[1])
		}
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid config: %v", err)
	}
	if err := secretbox.Configure(cfg.DataEncryptionKey); err != nil {
		log.Fatalf("invalid config: %v", err)
	}

	db, err := database.New(cfg.DatabaseURL, cfg.AutoMigrate)
	if err != nil {
		log.Fatalf("connect db: %v", err)
	}
	if err := database.CheckSecrets(db); err != nil {
		log.Fatalf("stored credentials: %v", err)
	}
	if n, err := database.EncryptSecrets(db); err != nil {
		log.Fatalf("encrypt stored credentials: %v", err)
	} else if n > 0 {
		log.Printf("encrypted %d stored credentials", n)
	}

	container, err := app.New(cfg, db)
	if err != nil {
		log.Fatalf("init container: %v", err)
	}

	engine := router.New(cfg, db, container.Auth, container.User, container.Calendar, container.Course, container.Internal, container.Assignment, container.ApiKey, container.TelegramSender)

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	var background sync.WaitGroup
	runInBackground := func(name string, start func(context.Context) error) {
		background.Add(1)
		go func() {
			defer background.Done()
			if err := start(bgCtx); err != nil && err != context.Canceled {
				log.Printf("%s scheduler stopped: %v", name, err)
			}
		}()
	}

	// Keeps tasks current for users who do not open the app; reminders are
	// sent from this data.
	if cfg.LMSSyncEnabled {
		runInBackground("lmssync", lmssync.NewScheduler(lmssync.New(cfg, db, container.Calendar.Service)).Start)
	} else {
		log.Printf("lmssync scheduler disabled (LMS_SYNC_ENABLED=false)")
	}

	// Event retention: without this the events table only grows, which
	// eventually makes every query bound ineffective.
	if cfg.EventRetentionEnabled {
		runInBackground("retention", retention.NewScheduler(db, retention.Config{
			Enabled:       true,
			RetentionDays: cfg.EventRetentionDays,
			Cron:          cfg.EventRetentionCron,
		}).Start)
	}

	requestTimeout := time.Duration(cfg.RequestTimeoutSeconds) * time.Second
	if requestTimeout <= 0 {
		requestTimeout = 15 * time.Second
	}
	shutdownTimeout := time.Duration(cfg.ShutdownTimeoutSeconds) * time.Second
	if shutdownTimeout <= 0 {
		shutdownTimeout = 20 * time.Second
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           engine,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       requestTimeout + 5*time.Second,
		WriteTimeout:      requestTimeout + 5*time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("ressist-api listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("run server: %v", err)
		}
	}()

	// NOTE: Telegram polling intentionally NOT started here anymore.
	// It lives in the standalone ressist-bot service (bot/) to avoid
	// "Conflict: terminated by other getUpdates" when api scales to N replicas.

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	log.Printf("shutting down server with timeout=%s", shutdownTimeout)
	// Stops new sync work at once, while open requests are still finishing.
	bgCancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
	if err := container.Calendar.Service.Wait(ctx); err != nil {
		log.Printf("a background sync was cut off by the shutdown")
	}
	background.Wait()
	log.Printf("server stopped")
}
