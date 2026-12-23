package retention

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/testdb"
)

func TestPruneOnce(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	add := func(id, status string, completed bool, daysAgo int) {
		e := models.Event{ID: id, SyncKey: id, UserID: user.ID, Status: status, Completed: completed, Source: "moodle", Deadline: time.Now().AddDate(0, 0, -daysAgo)}
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 5; i++ { // more than one batch
		add(fmt.Sprintf("old%d", i), "completed", true, 91)
	}
	add("oldMissed", "missed", false, 100)
	add("oldFlagOnly", "pending", true, 100)
	add("oldPending", "pending", false, 400)
	add("recent", "completed", true, 89)

	if err := NewScheduler(db, Config{BatchSize: 2}).PruneOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var ids []string
	db.Model(&models.Event{}).Order("id").Pluck("id", &ids)
	if got := fmt.Sprint(ids); got != "[oldPending recent]" {
		t.Errorf("remaining = %s", got)
	}

	if err := NewScheduler(db, Config{RetentionDays: 30}).PruneOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.Model(&models.Event{}).Pluck("id", &ids)
	if got := fmt.Sprint(ids); got != "[oldPending]" {
		t.Errorf("remaining after 30 days = %s", got)
	}
}

func TestStartRejectsInvalidCron(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NewScheduler(nil, Config{Cron: "nonsense"}).Start(ctx); err == nil {
		t.Error("expected an error")
	}
	if err := NewScheduler(nil, Config{}).Start(ctx); err != context.Canceled {
		t.Errorf("err = %v", err)
	}
}

func TestPruneRefreshTokens(t *testing.T) {
	db := testdb.New(t)
	user := testdb.User(t, db, nil)
	revoked := time.Now().AddDate(0, 0, -20)
	for id, days := range map[string]int{"old1": -8, "old2": -9, "old3": -30, "justExpired": -6, "live": 5} {
		token := models.RefreshToken{ID: id, TokenHash: id, UserID: user.ID, ExpiresAt: time.Now().AddDate(0, 0, days), RevokedAt: &revoked}
		if err := db.Create(&token).Error; err != nil {
			t.Fatal(err)
		}
	}
	// The tokens are pruned even though the events part fails.
	if err := db.Migrator().DropTable(&models.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := NewScheduler(db, Config{BatchSize: 2}).PruneOnce(context.Background()); err == nil {
		t.Error("the failed part must be reported")
	}
	var ids []string
	db.Model(&models.RefreshToken{}).Order("id").Pluck("id", &ids)
	if got := fmt.Sprint(ids); got != "[justExpired live]" {
		t.Errorf("remaining = %s", got)
	}
}
