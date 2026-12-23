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
	// onHit runs during every download.
	onHit func()
}

func (m *moodleServer) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hits[r.URL.Hostname()]++
	status := 200
	if strings.HasPrefix(r.URL.Hostname(), "down") {
		status = 500
	}
	if m.onHit != nil {
		m.onHit()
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
	// Older than the default interval of 6 hours.
	add("yesterday", func(u *models.User) { u.MoodleLastSyncedAt = ago(7 * time.Hour) })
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
	if u := testdb.Reload[models.User](t, db, users["down-never"].ID); u.MoodleLastSyncedAt != nil || u.SyncClaimedUntil != nil || u.MoodleSyncFailures != 1 || u.MoodleSyncError != models.SyncErrorFetch {
		t.Errorf("failed user = %+v", u)
	}

	svc.SyncBatch(context.Background())
	if server.hits["never"] != 1 || server.hits["down-never"] != 1 {
		t.Errorf("a failed user must wait before the retry: %v", server.hits)
	}
	failedAt := func(failures int, code string, d time.Duration) {
		db.Model(users["down-never"]).Updates(map[string]any{"moodle_sync_failures": failures, "moodle_sync_error": code, "moodle_sync_failed_at": ago(d)})
	}
	for _, tc := range []struct {
		failures int
		code     string
		ago      time.Duration
		retried  bool
	}{
		{1, models.SyncErrorFetch, 16 * time.Minute, true},
		{3, models.SyncErrorFetch, 59 * time.Minute, false},
		{3, models.SyncErrorFetch, 61 * time.Minute, true},
		{500, models.SyncErrorFetch, 23 * time.Hour, false},
		{500, models.SyncErrorFetch, 25 * time.Hour, true},
		{1, models.SyncErrorReauth, 23 * time.Hour, false},
		{1, models.SyncErrorReauth, 25 * time.Hour, true},
	} {
		failedAt(tc.failures, tc.code, tc.ago)
		before := server.hits["down-never"]
		svc.SyncBatch(context.Background())
		if got := server.hits["down-never"] > before; got != tc.retried {
			t.Errorf("%+v: retried = %v", tc, got)
		}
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

// One run drains the queue even when it is larger than a batch, and a provider
// that keeps failing does not stop the user's other provider.
func TestRunDrainsAllBatches(t *testing.T) {
	db := testdb.New(t)
	server := &moodleServer{hits: map[string]int{}}
	client := &http.Client{Transport: server}
	cfg := &config.Config{LMSSyncBatchSize: 2}
	svc := New(cfg, db, calendar.NewServiceWithClients(db, cfg, google.NewWithHTTPClient(db, cfg, client), moodle.NewWithHTTPClient(client)))
	now, dead := time.Now(), "dead"
	for _, host := range []string{"a", "b", "down-c", "d", "e"} {
		url := "https://" + host + "/calendar.ics"
		testdb.User(t, db, func(u *models.User) {
			u.MoodleEnabled, u.MoodleCalendarURL = true, &url
			u.GoogleClassroomEnabled, u.GoogleAccessToken = true, &dead
			u.GoogleSyncError, u.GoogleSyncFailedAt, u.GoogleSyncFailures = models.SyncErrorReauth, &now, 1
		})
	}
	svc.SyncBatch(context.Background())
	for _, host := range []string{"a", "b", "down-c", "d", "e"} {
		if server.hits[host] != 1 {
			t.Errorf("%s fetched %d times", host, server.hits[host])
		}
	}
	if n := server.hits["classroom.googleapis.com"]; n != 0 {
		t.Errorf("Google was called %d times during its backoff", n)
	}
}

func TestCancelledRunReleasesItsUsers(t *testing.T) {
	db := testdb.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	server := &moodleServer{hits: map[string]int{}, onHit: cancel}
	client := &http.Client{Transport: server}
	cfg := &config.Config{LMSSyncConcurrency: 1}
	svc := New(cfg, db, calendar.NewServiceWithClients(db, cfg, google.NewWithHTTPClient(db, cfg, client), moodle.NewWithHTTPClient(client)))
	for i := 0; i < 4; i++ {
		url := "https://host/calendar.ics"
		testdb.User(t, db, func(u *models.User) { u.MoodleEnabled, u.MoodleCalendarURL = true, &url })
	}
	svc.SyncBatch(ctx)
	var claimed, failures int64
	db.Model(&models.User{}).Where("sync_claimed_until IS NOT NULL").Count(&claimed)
	db.Model(&models.User{}).Where("moodle_sync_failures > 0").Count(&failures)
	if server.hits["host"] != 1 || claimed != 0 || failures != 0 {
		t.Errorf("hits=%v claimed=%d failures=%d", server.hits, claimed, failures)
	}
}
