package calendar

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/google"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/moodle"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
	"gorm.io/gorm"
)

type upstream func(*http.Request) (int, string)

func (f upstream) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func ptr[T any](v T) *T { return &v }

func icsFeed(events ...[3]string) string {
	var b strings.Builder
	for i, e := range events {
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%d\r\nSUMMARY:%s\r\nCATEGORIES:%s\r\nDTEND:%s\r\nEND:VEVENT\r\n", i, e[0], e[1], e[2])
	}
	return "BEGIN:VCALENDAR\r\n" + b.String()
}

func stamp(in time.Duration) string { return time.Now().Add(in).UTC().Format("20060102T150405Z") }

func setup(t *testing.T, moodleUp, googleUp upstream) (*gorm.DB, *Handler) {
	t.Helper()
	db := testdb.New(t)
	svc := NewServiceWithClients(db, &config.Config{},
		google.NewWithHTTPClient(db, &config.Config{}, &http.Client{Transport: googleUp}),
		moodle.NewWithHTTPClient(&http.Client{Transport: moodleUp}))
	return db, NewHandlerWithService(db, svc)
}

func down(*http.Request) (int, string) { return 500, "down" }

func moodleUser(t *testing.T, db *gorm.DB, edit func(*models.User)) *models.User {
	return testdb.User(t, db, func(u *models.User) {
		u.MoodleEnabled, u.MoodleCalendarURL = true, ptr("https://moodle.test/calendar.ics")
		if edit != nil {
			edit(u)
		}
	})
}

func TestGetEnabledProviders(t *testing.T) {
	s := &Service{}
	for _, tc := range []struct {
		user models.User
		want string
	}{
		{models.User{}, "[]"},
		{models.User{MoodleEnabled: true}, "[]"},
		{models.User{MoodleEnabled: true, MoodleCalendarURL: ptr("")}, "[]"},
		{models.User{MoodleCalendarURL: ptr("u")}, "[]"},
		{models.User{GoogleClassroomEnabled: true}, "[]"},
		{models.User{MoodleEnabled: true, MoodleCalendarURL: ptr("u"), GoogleClassroomEnabled: true, GoogleAccessToken: ptr("t")}, "[moodle google_classroom]"},
	} {
		if got := fmt.Sprint(s.GetEnabledProviders(&tc.user)); got != tc.want {
			t.Errorf("%+v = %s, want %s", tc.user, got, tc.want)
		}
	}
}

func TestUnsupportedProvider(t *testing.T) {
	if _, err := (&Service{}).FetchProviderAssignments(context.Background(), "x", &models.User{}); err == nil {
		t.Error("expected an error")
	}
}

func TestForcedPreviewSyncsFiltersAndCoolsDown(t *testing.T) {
	db, h := setup(t, func(*http.Request) (int, string) {
		return 200, icsFeed([3]string{"Tugas A [RA]", "Kalkulus", stamp(5 * time.Hour)}, [3]string{"Tugas B [RB]", "Kalkulus", stamp(3 * time.Hour)},
			[3]string{"Tugas C", "Fisika", stamp(time.Hour)})
	}, down)
	user := moodleUser(t, db, func(u *models.User) {
		u.CourseAliases, u.MutedCourses = `{"Kalkulus":"Kalk"}`, `["Fisika"]`
	})

	empty := testhttp.Call(t, h.GetPreview, "", "GET /p", user.ID, "").Expect(t, 200)
	if empty.JSON["total"] != 0.0 || empty.JSON["fromCache"] != true || empty.JSON["nextRefreshAt"] != nil {
		t.Errorf("before the first sync: %v", empty.JSON)
	}

	res := testhttp.Call(t, h.GetPreview, "", "GET /p?force=true&sort=deadline_desc", user.ID, "").Expect(t, 200)
	events := res.JSON["events"].([]any)
	if len(events) != 2 || res.JSON["newAssignmentsCount"] != 3.0 || res.JSON["fromCache"] != false || res.JSON["successfulSources"] != 1.0 {
		t.Fatalf("body = %v", res.JSON)
	}
	first := events[0].(map[string]any)
	if first["title"] != "Tugas A [RA]" || first["course"] != "Kalk" || first["original_course"] != "Kalkulus" || first["status"] != "pending" {
		t.Errorf("first = %v", first)
	}
	u := testdb.Reload[models.User](t, db, user.ID)
	if u.MoodleLastSyncedAt == nil || u.GoogleLastSyncedAt != nil || u.AvailableClassCodes != `["RA","RB"]` {
		t.Errorf("user = %+v", u)
	}

	if res := testhttp.Call(t, h.GetPreview, "", "GET /p?force=true", user.ID, "").Expect(t, 429); res.Header().Get("Retry-After") == "" {
		t.Error("Retry-After missing")
	}
	testhttp.Call(t, h.TestPreview, "", "POST /p", user.ID, `{"test_moodle":true}`).Expect(t, 429)
	if cached := testhttp.Call(t, h.GetPreview, "", "GET /p", user.ID, "").Expect(t, 200); cached.JSON["total"] != 2.0 {
		t.Errorf("cached = %v", cached.JSON)
	}
	testhttp.Call(t, h.GetPreview, "", "GET /p", "", "").Expect(t, 401)
	testhttp.Call(t, h.GetPreview, "", "GET /p", "ghost", "").Expect(t, 404)
}

func TestFailedSyncKeepsCacheAndCooldown(t *testing.T) {
	db, h := setup(t, down, down)
	user := moodleUser(t, db, nil)
	db.Create(&models.Event{ID: "e", UserID: user.ID, SyncKey: "moodle:e", Title: "Lama", Source: "moodle", Deadline: time.Now().Add(time.Hour)})
	res := testhttp.Call(t, h.GetPreview, "", "GET /p?force=true", user.ID, "").Expect(t, 200)
	source := res.JSON["sources"].([]any)[0].(map[string]any)
	if res.JSON["total"] != 1.0 || res.JSON["fromCache"] != true || res.JSON["failedSources"] != 1.0 || source["success"] != false || source["error"] != models.SyncErrorFetch {
		t.Errorf("body = %v", res.JSON)
	}
	if u := testdb.Reload[models.User](t, db, user.ID); u.LMSLastSyncedAt != nil {
		t.Error("a failed sync must not start the cooldown")
	}
	// The cached view keeps saying that the source is broken.
	res = testhttp.Call(t, h.GetPreview, "", "GET /p", user.ID, "").Expect(t, 200)
	source = res.JSON["sources"].([]any)[0].(map[string]any)
	if res.JSON["failedSources"] != 1.0 || source["success"] != false || source["error"] != models.SyncErrorFetch {
		t.Errorf("cached = %v", res.JSON)
	}
}

func TestPreviewHidesFinishedAndDistantTasks(t *testing.T) {
	db, h := setup(t, down, down)
	user := moodleUser(t, db, nil)
	for id, e := range map[string]models.Event{
		"pending":   {Status: "pending", Deadline: time.Now().Add(time.Hour)},
		"completed": {Status: "completed", Completed: true, Deadline: time.Now().Add(time.Hour)},
		"missed":    {Status: "missed", Deadline: time.Now().Add(time.Hour)},
		"past":      {Status: "pending", Deadline: time.Now().Add(-time.Hour)},
		"far":       {Status: "pending", Deadline: time.Now().Add(61 * 24 * time.Hour)},
		"disabled":  {Status: "pending", Deadline: time.Now().Add(time.Hour), Source: "google_classroom"},
	} {
		e.ID, e.SyncKey, e.Title, e.UserID = id, id, id, user.ID
		if e.Source == "" {
			e.Source = "moodle"
		}
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	res := testhttp.Call(t, h.GetPreview, "", "GET /p", user.ID, "").Expect(t, 200)
	events := res.JSON["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["id"] != "pending" || events[0].(map[string]any)["course"] != "Unknown Course" {
		t.Errorf("events = %v", events)
	}
}

func TestPartialClassroomSyncDoesNotTouchMissingTasks(t *testing.T) {
	due := time.Now().Add(24 * time.Hour).UTC()
	db, h := setup(t, down, func(r *http.Request) (int, string) {
		switch {
		case r.URL.Path == "/v1/courses":
			return 200, `{"courses":[{"id":"ok","name":"OK"},{"id":"bad","name":"Bad"}]}`
		case strings.Contains(r.URL.Path, "/courses/bad/"):
			return 503, "x"
		case strings.HasSuffix(r.URL.Path, "/studentSubmissions"):
			return 200, `{"studentSubmissions":[{"state":"TURNED_IN"}]}`
		}
		return 200, fmt.Sprintf(`{"courseWork":[{"id":"w","title":"T","dueDate":{"year":%d,"month":%d,"day":%d}}]}`, due.Year(), due.Month(), due.Day())
	})
	user := testdb.User(t, db, func(u *models.User) { u.GoogleClassroomEnabled, u.GoogleAccessToken = true, ptr("t") })
	db.Create(&models.Event{ID: "bad", UserID: user.ID, SyncKey: "google_classroom:old", Title: "Lama", Source: "google_classroom", Deadline: due})

	info, created, ok, failed := h.svc.SyncProviders(context.Background(), user, []string{"google_classroom"})
	if ok != 1 || failed != 0 || len(created) != 1 || !info[0].Partial || fmt.Sprint(info[0].FailedCourses) != "[bad]" || info[0].TotalCourseWork != 1 {
		t.Fatalf("info=%+v created=%v ok=%d failed=%d", info, created, ok, failed)
	}
	if e := testdb.Reload[models.Event](t, db, "bad"); e.Status != "pending" {
		t.Errorf("task of the failed course became %s", e.Status)
	}
	var w models.Event
	db.Where("sync_key = ?", "google_classroom:w").First(&w)
	if !w.Completed {
		t.Error("turned-in work must be stored as completed")
	}
}

// One denied course must not turn a sync without upcoming work into a failure:
// it would back off and show an error for as long as the course exists.
func TestPartialClassroomSyncWithoutUpcomingWorkSucceeds(t *testing.T) {
	db, h := setup(t, down, func(r *http.Request) (int, string) {
		switch {
		case r.URL.Path == "/v1/courses":
			return 200, `{"courses":[{"id":"ok","name":"OK"},{"id":"bad","name":"Bad"}]}`
		case strings.Contains(r.URL.Path, "/courses/bad/"):
			return 403, "denied"
		}
		return 200, `{}`
	})
	user := testdb.User(t, db, func(u *models.User) {
		u.GoogleClassroomEnabled, u.GoogleAccessToken = true, ptr("t")
		u.GoogleSyncError, u.GoogleSyncFailures = models.SyncErrorFetch, 3
	})
	db.Create(&models.Event{ID: "bad", UserID: user.ID, SyncKey: "google_classroom:old", Title: "Lama", Source: "google_classroom", Deadline: time.Now().Add(24 * time.Hour)})

	info, _, ok, failed := h.svc.SyncProviders(context.Background(), user, []string{"google_classroom"})
	if ok != 1 || failed != 0 || !info[0].Partial || fmt.Sprint(info[0].FailedCourses) != "[bad]" {
		t.Fatalf("info=%+v ok=%d failed=%d", info, ok, failed)
	}
	if u := testdb.Reload[models.User](t, db, user.ID); u.GoogleSyncError != "" || u.GoogleSyncFailures != 0 || u.GoogleLastSyncedAt == nil {
		t.Errorf("outcome = %q %d %v", u.GoogleSyncError, u.GoogleSyncFailures, u.GoogleLastSyncedAt)
	}
	if e := testdb.Reload[models.Event](t, db, "bad"); e.Status != "pending" {
		t.Errorf("task of the failed course became %s", e.Status)
	}
}

func TestRawAndTestPreview(t *testing.T) {
	status := 200
	db, h := setup(t, func(*http.Request) (int, string) { return status, icsFeed([3]string{"T", "C", stamp(time.Hour)}) }, down)
	user, bare := moodleUser(t, db, nil), testdb.User(t, db, nil)

	raw := testhttp.Call(t, h.GetRaw, "", "GET /r", user.ID, "").Expect(t, 200)
	if raw.Header().Get("X-Event-Count") != "1" || !strings.HasPrefix(raw.Body.String(), "BEGIN:VCALENDAR") {
		t.Errorf("raw = %s", raw.Body)
	}
	testhttp.Call(t, h.GetRaw, "", "GET /r", bare.ID, "").Expect(t, 400)
	testhttp.Call(t, h.GetRaw, "", "GET /r", "", "").Expect(t, 401)

	testhttp.Call(t, h.TestPreview, "", "POST /t", user.ID, `{`).Expect(t, 400)
	testhttp.Call(t, h.TestPreview, "", "POST /t", user.ID, `{"test_google":true}`).Expect(t, 400)
	testhttp.Call(t, h.TestPreview, "", "POST /t", bare.ID, `{"test_moodle":true}`).Expect(t, 400)
	if res := testhttp.Call(t, h.TestPreview, "", "POST /t", user.ID, `{"test_moodle":true}`).Expect(t, 200); res.JSON["total"] != 1.0 {
		t.Errorf("body = %v", res.JSON)
	}
	status = 404
	testhttp.Call(t, h.GetRaw, "", "GET /r", user.ID, "").Expect(t, 502)
}

func TestMergeAvailableClassCodes(t *testing.T) {
	db, h := setup(t, down, down)
	user := testdb.User(t, db, func(u *models.User) { u.AvailableClassCodes = `["RC"]` })
	h.svc.MergeAvailableClassCodes(context.Background(), user.ID, convertMoodleRecords([]moodle.AssignmentRecord{
		{ClassCode: ptr("RB")}, {ClassCode: ptr("RA")}, {ClassCode: ptr("RB")}, {ClassCode: ptr("")}, {},
	}))
	if u := testdb.Reload[models.User](t, db, user.ID); u.AvailableClassCodes != `["RA","RB","RC"]` {
		t.Errorf("codes = %s", u.AvailableClassCodes)
	}
}

func TestFormatTimeRemaining(t *testing.T) {
	const slack = 5 * time.Second
	for in, want := range map[time.Duration]string{
		-time.Second:                        "deadline lewat",
		20 * time.Second:                    "kurang dari 1 menit",
		5*time.Minute + slack:               "5 menit",
		2*time.Hour + slack:                 "2 jam",
		2*time.Hour + 3*time.Minute + slack: "2 jam 3 menit",
		49*time.Hour + slack:                "2 hari 1 jam",
		72*time.Hour + slack:                "3 hari",
	} {
		if got := formatTimeRemaining(time.Now().Add(in)); got != want {
			t.Errorf("%v = %q, want %q", in, got, want)
		}
	}
}

func TestDayLabelForTomorrow(t *testing.T) {
	now := time.Date(2030, 1, 10, 10, 0, 0, 0, wib)
	for _, tc := range []struct {
		deadline time.Time
		want     string
	}{
		{time.Date(2030, 1, 12, 0, 0, 0, 0, wib), "Hari ini"},
		{now.Add(24 * time.Hour), "besok"},
		{now.Add(24*time.Hour + time.Minute), "1 hari"},
	} {
		if got := dayLabelForTomorrow(tc.deadline, now, tc.deadline.Sub(now)); got != tc.want {
			t.Errorf("%v = %q, want %q", tc.deadline, got, tc.want)
		}
	}
}

func TestOutcomeIsRecordedPerProvider(t *testing.T) {
	status, body := 200, "Invalid authentication"
	db, h := setup(t, func(*http.Request) (int, string) { return status, body }, func(*http.Request) (int, string) { return 401, "x" })
	user := moodleUser(t, db, func(u *models.User) { u.GoogleClassroomEnabled, u.GoogleAccessToken = true, ptr("t") })
	both := []string{"moodle", "google_classroom"}

	_, _, ok, failed := h.svc.SyncProviders(context.Background(), user, both)
	u := testdb.Reload[models.User](t, db, user.ID)
	if ok != 0 || failed != 2 || u.MoodleSyncError != models.SyncErrorReauth || u.GoogleSyncError != models.SyncErrorReauth || u.GoogleSyncFailedAt == nil {
		t.Errorf("rejected credentials: ok=%d failed=%d user=%+v", ok, failed, u)
	}
	status = 503
	h.svc.SyncProviders(context.Background(), user, both)
	if u = testdb.Reload[models.User](t, db, user.ID); u.MoodleSyncError != models.SyncErrorFetch || u.MoodleSyncFailures != 2 {
		t.Errorf("second failure: %+v", u)
	}
	status, body = 200, icsFeed()
	h.svc.SyncProviders(context.Background(), user, both)
	u = testdb.Reload[models.User](t, db, user.ID)
	if u.MoodleSyncError != "" || u.MoodleSyncFailures != 0 || u.MoodleSyncFailedAt != nil || u.MoodleLastSyncedAt == nil || u.GoogleSyncFailures != 3 {
		t.Errorf("after a success: %+v", u)
	}
}

// A sync slower than its request goes on and stores its result; a second
// request joins it instead of starting another one.
func TestSlowSyncContinuesInBackground(t *testing.T) {
	release := make(chan struct{})
	var fetches atomic.Int64
	db, h := setup(t, func(*http.Request) (int, string) {
		fetches.Add(1)
		<-release
		return 200, icsFeed([3]string{"T", "C", stamp(time.Hour)})
	}, down)
	h.svc.manualWait = 30 * time.Millisecond
	user := moodleUser(t, db, nil)

	for _, call := range []testhttp.Response{
		testhttp.Call(t, h.GetPreview, "", "GET /p?force=true", user.ID, ""),
		testhttp.Call(t, h.TestPreview, "", "POST /p", user.ID, `{"test_moodle":true}`),
	} {
		if call.Expect(t, 200); call.JSON["syncInProgress"] != true || call.JSON["fromCache"] != true {
			t.Errorf("body = %v", call.JSON)
		}
	}
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if h.svc.Wait(short) == nil {
		t.Error("Wait must report a sync that is still running")
	}
	close(release)
	if err := h.svc.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := fetches.Load(); n != 1 {
		t.Errorf("%d fetches, want 1", n)
	}
	if res := testhttp.Call(t, h.GetPreview, "", "GET /p", user.ID, ""); res.JSON["total"] != 1.0 || res.JSON["lastSyncedAt"] == nil {
		t.Errorf("after the sync: %v", res.JSON)
	}
}
