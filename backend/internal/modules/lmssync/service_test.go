package lmssync

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/google"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/moodle"
	"github.com/jeremi16/ressist-api/internal/testdb"
)

// moodleServer counts calendar downloads per host; hosts starting with "down"
// fail.
type moodleServer struct {
	mu   sync.Mutex
	hits map[string]int
}

func (m *moodleServer) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hits[r.URL.Hostname()]++
	status := 200
	if strings.HasPrefix(r.URL.Hostname(), "down") {
		status = 500
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
}

func TestSyncBatch(t *testing.T) {
	db := testdb.New(t)
	server := &moodleServer{hits: map[string]int{}}
	client := &http.Client{Transport: server}
	cfg := &config.Config{LMSSyncBatchSize: 10}
	svc := New(cfg, db, calendar.NewServiceWithClients(db, cfg, google.NewWithHTTPClient(db, cfg, client), moodle.NewWithHTTPClient(client)))

	ago := func(d time.Duration) *time.Time { v := time.Now().Add(-d); return &v }
	users := map[string]*models.User{}
	add := func(host string, edit func(*models.User)) {
		users[host] = testdb.User(t, db, func(u *models.User) {
			url := "https://" + host + "/calendar.ics"
			u.MoodleEnabled, u.MoodleCalendarURL = true, &url
			if edit != nil {
				edit(u)
			}
		})
	}
	add("never", nil)
	add("down-never", nil)
	// Synced by yesterday's run, which finished a minute after its tick.
	add("yesterday", func(u *models.User) { u.MoodleLastSyncedAt = ago(24*time.Hour - time.Minute) })
	add("fresh", func(u *models.User) { u.MoodleLastSyncedAt = ago(time.Hour) })
	add("claimed", func(u *models.User) { u.SyncClaimedUntil = ago(-time.Minute) })
	add("claim-expired", func(u *models.User) { u.SyncClaimedUntil = ago(time.Minute) })
	add("off", func(u *models.User) { u.MoodleEnabled = false })
	testdb.User(t, db, func(u *models.User) { u.MoodleEnabled = true })
	testdb.User(t, db, func(u *models.User) { u.GoogleClassroomEnabled = true })

	svc.SyncBatch(context.Background())
	for host, want := range map[string]int{"never": 1, "down-never": 1, "yesterday": 1, "claim-expired": 1, "fresh": 0, "claimed": 0, "off": 0} {
		if got := server.hits[host]; got != want {
			t.Errorf("%s fetched %d times, want %d", host, got, want)
		}
	}
	if u := testdb.Reload[models.User](t, db, users["never"].ID); u.MoodleLastSyncedAt == nil || u.SyncClaimedUntil != nil {
		t.Errorf("synced user = %+v", u)
	}
	if u := testdb.Reload[models.User](t, db, users["down-never"].ID); u.MoodleLastSyncedAt != nil || u.SyncClaimedUntil != nil {
		t.Errorf("a failed user must be retried next time: %+v", u)
	}

	svc.SyncBatch(context.Background())
	if server.hits["never"] != 1 || server.hits["down-never"] != 2 {
		t.Errorf("second run: %v", server.hits)
	}
}

// Users who switched Moodle on without a URL sort first (never synced) and
// used to fill the whole batch on every tick.
func TestUnusableProvidersDoNotFillTheBatch(t *testing.T) {
	db := testdb.New(t)
	server := &moodleServer{hits: map[string]int{}}
	client := &http.Client{Transport: server}
	cfg := &config.Config{LMSSyncBatchSize: 1}
	svc := New(cfg, db, calendar.NewServiceWithClients(db, cfg, google.NewWithHTTPClient(db, cfg, client), moodle.NewWithHTTPClient(client)))
	for i := 0; i < 3; i++ {
		testdb.User(t, db, func(u *models.User) { u.MoodleEnabled = true })
	}
	testdb.User(t, db, func(u *models.User) {
		url, last := "https://real/calendar.ics", time.Now().Add(-48*time.Hour)
		u.MoodleEnabled, u.MoodleCalendarURL, u.MoodleLastSyncedAt = true, &url, &last
	})
	svc.SyncBatch(context.Background())
	if server.hits["real"] != 1 {
		t.Errorf("hits = %v", server.hits)
	}
}

func TestSchedulerStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NewScheduler(New(&config.Config{}, nil, nil)).Start(ctx); err != nil {
		t.Errorf("default cron: %v", err)
	}
	if err := NewScheduler(New(&config.Config{LMSSyncCron: "nonsense"}, nil, nil)).Start(ctx); err == nil {
		t.Error("an invalid cron expression must be reported")
	}
}
