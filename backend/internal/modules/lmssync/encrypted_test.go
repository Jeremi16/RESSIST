package lmssync

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/google"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/moodle"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/testdb"
)

// The claim reads users with raw SQL, which must decrypt like any other read.
func TestSyncBatchReadsEncryptedURLs(t *testing.T) {
	t.Cleanup(func() { _ = secretbox.Configure("") })
	if err := secretbox.Configure(strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	db := testdb.New(t)
	server := &moodleServer{hits: map[string]int{}}
	client := &http.Client{Transport: server}
	cfg := &config.Config{}
	testdb.User(t, db, func(u *models.User) {
		url := "https://secret-host/calendar.ics"
		u.MoodleEnabled, u.MoodleCalendarURL = true, &url
	})
	New(cfg, db, calendar.NewServiceWithClients(db, cfg, google.NewWithHTTPClient(db, cfg, client), moodle.NewWithHTTPClient(client))).SyncBatch(context.Background())
	if server.hits["secret-host"] != 1 {
		t.Errorf("hits = %v", server.hits)
	}
}
