package google

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"golang.org/x/oauth2"
)

// fakeGoogle answers Classroom and OAuth calls without a network.
type fakeGoogle func(*http.Request) (int, string)

func (f fakeGoogle) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}, nil
}

func clientWith(f fakeGoogle) *Client {
	return NewWithHTTPClient(nil, &config.Config{}, &http.Client{Transport: f})
}

func work(id string, due time.Time) string {
	due = due.UTC()
	return fmt.Sprintf(`{"id":%q,"courseId":"c1","title":"Tugas %s","alternateLink":"https://classroom.google.com/x/%s",
		"dueDate":{"year":%d,"month":%d,"day":%d},"dueTime":{"hours":%d,"minutes":%d}}`,
		id, id, id, due.Year(), due.Month(), due.Day(), due.Hour(), due.Minute())
}

func TestFetchAssignmentsWindowAndCompletion(t *testing.T) {
	now := time.Now()
	works := []string{
		work("turned", now.Add(48*time.Hour)),
		work("graded", now.Add(24*time.Hour)),
		work("open", now.Add(72*time.Hour)),
		work("denied", now.Add(96*time.Hour)),
		work("justpast", now.Add(-24*time.Hour)),
		work("longpast", now.Add(-10*24*time.Hour)),
		work("far", now.Add(90*24*time.Hour)),
		`{"id":"nodeadline","courseId":"c1","title":"x"}`,
	}
	submissions := map[string]string{
		"turned":   `{"studentSubmissions":[{"state":"TURNED_IN"}]}`,
		"graded":   `{"studentSubmissions":[{"state":"CREATED","assignedGrade":80}]}`,
		"open":     `{"studentSubmissions":[{"state":"RECLAIMED_BY_STUDENT"}]}`,
		"justpast": `{}`,
	}
	c := clientWith(func(r *http.Request) (int, string) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		if strings.HasSuffix(r.URL.Path, "/studentSubmissions") {
			id := strings.Split(r.URL.Path, "/")[5]
			if body, ok := submissions[id]; ok {
				return 200, body
			}
			return 403, `{"error":"insufficient scope"}`
		}
		return 200, `{"courseWork":[` + strings.Join(works, ",") + `]}`
	})

	records, stats, err := c.FetchAssignmentsFromCoursesWithStats(context.Background(), "tok", []GoogleCourse{{ID: "c1", Name: "Kalkulus"}})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	byID := map[string]AssignmentRecord{}
	for _, r := range records {
		order = append(order, r.ExternalID)
		byID[r.ExternalID] = r
	}
	if got := strings.Join(order, ","); got != "justpast,graded,turned,open,denied" {
		t.Fatalf("records = %s", got)
	}
	for id, want := range map[string][2]bool{
		"turned": {true, false}, "graded": {true, false}, "open": {false, false},
		"justpast": {false, false}, "denied": {false, true},
	} {
		if r := byID[id]; r.IsCompleted != want[0] || r.CompletionUnknown != want[1] {
			t.Errorf("%s: completed=%v unknown=%v, want %v", id, r.IsCompleted, r.CompletionUnknown, want)
		}
	}
	if stats.TotalCourseWork != 8 || stats.Kept != 5 || stats.SkippedPast != 1 || stats.SkippedFarFuture != 1 || stats.SkippedNoDeadline != 1 {
		t.Errorf("stats = %+v", stats)
	}
	if r := byID["open"]; r.Course != "Kalkulus" || r.Source != "google_classroom" || r.URL == nil {
		t.Errorf("record = %+v", r)
	}
}

func TestFetchAssignmentsURLFallbacks(t *testing.T) {
	due := time.Now().Add(24 * time.Hour).UTC()
	tmpl := `{"id":"w/1","courseId":"c1","title":" ","alternateLink":%q,"dueDate":{"year":%d,"month":%d,"day":%d}}`
	for link, want := range map[string]string{
		"":                    "https://classroom.google.com/c/c1/a/w%2F1/details",
		"javascript:alert(1)": "",
	} {
		c := clientWith(func(r *http.Request) (int, string) {
			if strings.HasSuffix(r.URL.Path, "/studentSubmissions") {
				return 200, `{}`
			}
			return 200, `{"courseWork":[` + fmt.Sprintf(tmpl, link, due.Year(), due.Month(), due.Day()) + `]}`
		})
		records, err := c.FetchAssignmentsFromCourses(context.Background(), "tok", []GoogleCourse{{ID: "c1"}})
		if err != nil || len(records) != 1 {
			t.Fatalf("records=%v err=%v", records, err)
		}
		r := records[0]
		if got := deref(r.URL); got != want {
			t.Errorf("link %q -> %q, want %q", link, got, want)
		}
		if r.Title != "Untitled Assignment" || r.Course != "Unknown Course" {
			t.Errorf("defaults: %q / %q", r.Title, r.Course)
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestPartialAndTotalFailure(t *testing.T) {
	due := time.Now().Add(24 * time.Hour)
	c := clientWith(func(r *http.Request) (int, string) {
		switch {
		case strings.Contains(r.URL.Path, "/courses/bad/"):
			return 500, "boom"
		case strings.HasSuffix(r.URL.Path, "/studentSubmissions"):
			return 200, `{}`
		}
		return 200, `{"courseWork":[` + work("1", due) + `]}`
	})
	ctx := context.Background()

	records, _, err := c.FetchAssignmentsFromCoursesWithStats(ctx, "tok", []GoogleCourse{{ID: "ok"}, {ID: "bad"}})
	var partial *PartialFetchError
	if !errors.As(err, &partial) || len(records) != 1 || len(partial.Assignments) != 1 {
		t.Fatalf("records=%d err=%v", len(records), err)
	}
	if len(partial.FailedCourses) != 1 || partial.FailedCourses[0] != "bad" || partial.Unwrap() == nil {
		t.Fatalf("partial = %+v", partial)
	}

	records, _, err = c.FetchAssignmentsFromCoursesWithStats(ctx, "tok", []GoogleCourse{{ID: "bad"}})
	if err == nil || errors.As(err, &partial) || records != nil {
		t.Fatalf("total failure must be a plain error, got records=%v err=%v", records, err)
	}

	// Courses that were read but have nothing upcoming are still a success.
	quiet := clientWith(func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "/courses/bad/") {
			return 403, "denied"
		}
		return 200, `{}`
	})
	records, stats, err := quiet.FetchAssignmentsFromCoursesWithStats(ctx, "tok", []GoogleCourse{{ID: "ok"}, {ID: "bad"}})
	if !errors.As(err, &partial) || len(records) != 0 || stats.SucceededCourses != 1 {
		t.Fatalf("records=%v stats=%+v err=%v", records, stats, err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := c.FetchAssignmentsFromCoursesWithStats(cancelled, "tok", make([]GoogleCourse, 20)); err != nil {
		// Either outcome of the select is fine; it must just not hang.
		t.Logf("cancelled: %v", err)
	}
	if (&PartialFetchError{}).Error() == "" {
		t.Fatal("message required")
	}
}

func TestPagination(t *testing.T) {
	ctx := context.Background()

	pages := map[string]string{
		"":    `{"courses":[{"id":"1"}],"nextPageToken":"a&b"}`,
		"a&b": `{"courses":[{"id":"2"}]}`,
	}
	c := clientWith(func(r *http.Request) (int, string) { return 200, pages[r.URL.Query().Get("pageToken")] })
	courses, err := c.FetchGoogleCourses(ctx, "tok")
	if err != nil || len(courses) != 2 {
		t.Fatalf("courses=%v err=%v", courses, err)
	}

	repeat := clientWith(func(*http.Request) (int, string) { return 200, `{"nextPageToken":"same"}` })
	if _, err := repeat.FetchGoogleCourses(ctx, "tok"); err != nil {
		t.Errorf("a repeated token must stop, not fail: %v", err)
	}
	if _, err := repeat.FetchGoogleCourseWork(ctx, "tok", "c"); err != nil {
		t.Error(err)
	}
	if _, err := repeat.FetchStudentSubmissions(ctx, "tok", "c", "w"); err != nil {
		t.Error(err)
	}

	var n atomic.Int64
	endless := clientWith(func(*http.Request) (int, string) {
		return 200, fmt.Sprintf(`{"nextPageToken":"p%d"}`, n.Add(1))
	})
	if _, err := endless.FetchGoogleCourses(ctx, "tok"); err == nil {
		t.Error("endless course pages must be capped")
	}
	if _, err := endless.FetchGoogleCourseWork(ctx, "tok", "c"); err == nil {
		t.Error("endless coursework pages must be capped")
	}
	if _, err := endless.FetchStudentSubmissions(ctx, "tok", "c", "w"); err == nil {
		t.Error("endless submission pages must be capped")
	}
	if got := n.Load(); got != 3*maxPages {
		t.Errorf("%d requests, want %d", got, 3*maxPages)
	}
}

func TestConvertGoogleDeadline(t *testing.T) {
	date := &GoogleDate{Year: 2030, Month: 1, Day: 2}
	tests := []struct {
		name string
		date *GoogleDate
		time *GoogleTimeOfDay
		want string
	}{
		{"no date", nil, nil, ""},
		{"incomplete date", &GoogleDate{Year: 2030}, nil, ""},
		{"no time", date, nil, "2030-01-02T23:59:00Z"},
		{"midnight utc", date, &GoogleTimeOfDay{}, "2030-01-02T00:00:00Z"},
		{"time", date, &GoogleTimeOfDay{Hours: 16, Minutes: 59}, "2030-01-02T16:59:00Z"},
		{"out of range", date, &GoogleTimeOfDay{Hours: 99, Minutes: -1}, "2030-01-02T23:59:00Z"},
	}
	for _, tc := range tests {
		got, ok := convertGoogleDeadline(tc.date, tc.time)
		if ok != (tc.want != "") || (ok && got.Format(time.RFC3339) != tc.want) {
			t.Errorf("%s: %v %v, want %q", tc.name, got, ok, tc.want)
		}
	}
}

func TestEnsureGoogleAccessToken(t *testing.T) {
	db := testdb.New(t)
	cfg := &config.Config{GoogleClientID: "id", GoogleClientSecret: "secret"}
	var refreshes atomic.Int64
	status, body := 200, `{"access_token":"new","expires_in":3600,"token_type":"Bearer"}`
	c := NewWithHTTPClient(db, cfg, &http.Client{Transport: fakeGoogle(func(r *http.Request) (int, string) {
		refreshes.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("refresh_token") != "refresh" {
			t.Errorf("refresh_token = %q", r.Form.Get("refresh_token"))
		}
		return status, body
	})})
	str := func(s string) *string { return &s }
	ctx := context.Background()
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	user := func(access, refresh *string, expiry *time.Time) *models.User {
		return testdb.User(t, db, func(u *models.User) {
			u.GoogleAccessToken, u.GoogleRefreshToken, u.GoogleTokenExpiry = access, refresh, expiry
		})
	}

	if _, err := c.EnsureGoogleAccessToken(ctx, user(nil, nil, nil)); err == nil {
		t.Error("missing token must fail")
	}
	if tok, err := c.EnsureGoogleAccessToken(ctx, user(str("ok"), nil, &future)); err != nil || tok != "ok" {
		t.Errorf("valid token: %q %v", tok, err)
	}
	if tok, err := c.EnsureGoogleAccessToken(ctx, user(str("ok"), nil, nil)); err != nil || tok != "ok" {
		t.Errorf("token without expiry: %q %v", tok, err)
	}
	if _, err := c.EnsureGoogleAccessToken(ctx, user(str("old"), nil, &past)); err == nil {
		t.Error("expired without a refresh token must fail")
	}
	if refreshes.Load() != 0 {
		t.Fatalf("%d unnecessary refreshes", refreshes.Load())
	}

	u := user(str("old"), str("refresh"), &past)
	tok, err := c.EnsureGoogleAccessToken(ctx, u)
	if err != nil || tok != "new" || *u.GoogleAccessToken != "new" {
		t.Fatalf("refresh: %q %v", tok, err)
	}
	stored := testdb.Reload[models.User](t, db, u.ID)
	if *stored.GoogleAccessToken != "new" || *stored.GoogleRefreshToken != "refresh" || !stored.GoogleTokenExpiry.After(time.Now()) {
		t.Fatalf("stored = %+v", stored)
	}

	status, body = 400, `{"error":"invalid_grant"}`
	if _, err := c.EnsureGoogleAccessToken(ctx, user(str("old"), str("refresh"), &past)); !errors.Is(err, ErrReauthRequired) {
		t.Errorf("revoked grant: %v", err)
	}

	c.cfg = &config.Config{}
	if _, err := c.EnsureGoogleAccessToken(ctx, user(str("old"), str("refresh"), &past)); err == nil {
		t.Error("missing oauth config must fail")
	}
}

func TestFetchClassroomAssignmentsWithoutCourses(t *testing.T) {
	db := testdb.New(t)
	tok := "tok"
	user := testdb.User(t, db, func(u *models.User) { u.GoogleAccessToken = &tok })
	c := NewWithHTTPClient(db, &config.Config{}, &http.Client{Transport: fakeGoogle(func(*http.Request) (int, string) { return 200, `{}` })})
	records, err := c.FetchGoogleClassroomAssignments(context.Background(), user)
	if err != nil || records == nil || len(records) != 0 {
		t.Fatalf("records=%v err=%v", records, err)
	}
	c.http.Transport = fakeGoogle(func(*http.Request) (int, string) { return 401, "expired" })
	if _, err := c.FetchGoogleClassroomAssignments(context.Background(), user); err == nil || !strings.Contains(err.Error(), "status=401") {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateGoogleTokensEncryptedAndGuarded(t *testing.T) {
	if err := secretbox.Configure(strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = secretbox.Configure("") })
	db := testdb.New(t)
	c := NewWithHTTPClient(db, &config.Config{}, nil)
	old, refresh := "old", "refresh"
	user := testdb.User(t, db, func(u *models.User) { u.GoogleAccessToken, u.GoogleRefreshToken = &old, &refresh })
	stale := *user
	ctx := context.Background()

	if err := c.UpdateGoogleTokens(ctx, user, &oauth2.Token{AccessToken: "new", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var raw struct{ GoogleAccessToken, GoogleRefreshToken string }
	db.Table("users").Where("id = ?", user.ID).Scan(&raw)
	if !secretbox.IsSealed(raw.GoogleAccessToken) || !secretbox.IsSealed(raw.GoogleRefreshToken) {
		t.Fatalf("stored in plain text: %+v", raw)
	}
	if u := testdb.Reload[models.User](t, db, user.ID); deref(u.GoogleAccessToken) != "new" || deref(u.GoogleRefreshToken) != "refresh" || u.GoogleTokenExpiry == nil {
		t.Errorf("stored = %+v", u)
	}

	// A refresher that started from the old token adopts the newer one.
	if err := c.UpdateGoogleTokens(ctx, &stale, &oauth2.Token{AccessToken: "loser"}); err != nil || deref(stale.GoogleAccessToken) != "new" {
		t.Errorf("lost race: %q %v", deref(stale.GoogleAccessToken), err)
	}
	// Disconnecting during a refresh must not bring the account back.
	db.Model(&models.User{}).Where("id = ?", user.ID).Update("google_access_token", nil)
	if err := c.UpdateGoogleTokens(ctx, user, &oauth2.Token{AccessToken: "zombie"}); err == nil {
		t.Error("a disconnected account must not get tokens")
	}
}
