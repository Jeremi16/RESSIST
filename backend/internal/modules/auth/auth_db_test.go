package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/sync"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
	"gorm.io/gorm"
)

// fakeGoogle answers the token and userinfo endpoints.
type fakeGoogle struct {
	tokenStatus int
	token       string
	userStatus  int
	user        string
}

func (f *fakeGoogle) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f.userStatus, f.user
	if strings.Contains(r.URL.Path, "token") {
		status, body = f.tokenStatus, f.token
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func setup(t *testing.T) (*gorm.DB, *Handler, *fakeGoogle) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := testdb.New(t)
	m, err := New(db, &config.Config{
		GoogleClientID: "id", GoogleClientSecret: "s", GoogleRedirectURL: "https://api.test/cb", JWTAccessSecret: "jwt",
		AllowedEmailDomain: "student.itera.ac.id", RefreshTokenTTLHour: 72, MobileRefreshTokenTTLHour: 720, RefreshTokenAbsoluteMaxDays: 90,
		FrontendURL: "https://web.test/", FrontendSuccessPath: "/login?auth=success", FrontendErrorPath: "/login",
	})
	if err != nil {
		t.Fatal(err)
	}
	g := &fakeGoogle{
		tokenStatus: 200, token: `{"access_token":"at","refresh_token":"rt","expires_in":3600,"token_type":"Bearer"}`,
		userStatus: 200, user: `{"sub":"g1","email":"ani@student.itera.ac.id","email_verified":true,"name":"Ani","picture":"p"}`,
	}
	m.Service.client = &http.Client{Transport: g}
	return db, m.Handler, g
}

func TestNewServiceRequiresGoogleConfig(t *testing.T) {
	if _, err := New(nil, &config.Config{JWTAccessSecret: "x"}); err == nil {
		t.Error("missing Google settings must fail at startup")
	}
	if _, err := New(nil, &config.Config{}); err == nil {
		t.Error("missing JWT secret must fail at startup")
	}
}

func TestUpsertGoogleUser(t *testing.T) {
	db, h, _ := setup(t)
	ctx := context.Background()
	const mail = "ani@student.itera.ac.id"
	upsert := func(sub, email string, verified bool) (*models.User, error) {
		return h.auth.UpsertGoogleUser(ctx, &GoogleUserInfo{Sub: sub, Email: email, EmailVerified: verified, Name: "N-" + sub})
	}

	for _, tc := range []struct {
		name, sub, email string
		verified         bool
		want             error
	}{
		{"no subject", "", mail, true, ErrInvalidGoogleUserInfo},
		{"no email", "g", " ", true, ErrInvalidGoogleUserInfo},
		{"unverified address", "g", mail, false, ErrInvalidGoogleUserInfo},
		{"other domain", "g", "a@gmail.com", true, ErrEmailDomainNotAllowed},
		{"lookalike domain", "g", "a@evilstudent.itera.ac.id", true, ErrEmailDomainNotAllowed},
	} {
		if _, err := upsert(tc.sub, tc.email, tc.verified); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	if _, err := h.auth.UpsertGoogleUser(ctx, nil); !errors.Is(err, ErrInvalidGoogleUserInfo) {
		t.Errorf("nil info: %v", err)
	}

	created, err := upsert("g1", mail, true)
	if err != nil {
		t.Fatal(err)
	}
	// Settings changed since must survive the next login.
	db.Model(&models.User{}).Where("id = ?", created.ID).Update("muted_courses", `["A"]`)
	again, err := upsert("g1", "ani.baru@student.itera.ac.id", true)
	if err != nil || again.ID != created.ID {
		t.Fatalf("again=%+v err=%v", again, err)
	}
	if u := testdb.Reload[models.User](t, db, created.ID); u.Email != "ani.baru@student.itera.ac.id" || u.MutedCourses != `["A"]` {
		t.Errorf("stored = %+v", u)
	}
	if _, err := upsert("g2", "ani.baru@student.itera.ac.id", true); !errors.Is(err, ErrUserIdentityConflict) {
		t.Errorf("second Google account on the same address: %v", err)
	}
	if _, err := upsert("g3", "budi@student.itera.ac.id", true); err != nil {
		t.Fatal(err)
	}
	if _, err := upsert("g3", "ani.baru@student.itera.ac.id", true); !errors.Is(err, ErrUserIdentityConflict) {
		t.Errorf("renaming onto a taken address: %v", err)
	}

	legacy := testdb.User(t, db, func(u *models.User) { u.Email, u.GoogleID = "lama@student.itera.ac.id", "" })
	if linked, err := upsert("g4", "lama@student.itera.ac.id", true); err != nil || linked.ID != legacy.ID {
		t.Errorf("account without a Google id must be linked: %+v %v", linked, err)
	}
}

func TestRotation(t *testing.T) {
	db, h, _ := setup(t)
	s, ctx := h.auth, context.Background()
	user := testdb.User(t, db, nil)
	create := func(client string) string {
		raw, err := s.CreateRefreshTokenForClient(ctx, user.ID, "ua", "ip", client)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	row := func(raw string) models.RefreshToken {
		var r models.RefreshToken
		if err := db.Where("token_hash = ?", hashToken(raw)).First(&r).Error; err != nil {
			t.Fatal(err)
		}
		return r
	}
	rotate := func(raw string) (*RotateResult, error) { return s.RotateRefreshTokenEx(ctx, raw, "ua", "ip") }
	active := func() (n int64) {
		db.Model(&models.RefreshToken{}).Where("user_id = ? AND revoked_at IS NULL", user.ID).Count(&n)
		return
	}

	if _, err := rotate("unknown"); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("unknown: %v", err)
	}

	raw := create("mobile")
	first, err := rotate(raw)
	if err != nil || !first.Rotated || first.Client != "mobile" || first.User.ID != user.ID || first.NewRefresh == raw {
		t.Fatalf("result=%+v err=%v", first, err)
	}
	if days := time.Until(first.RefreshExpiresAt).Hours() / 24; days < 29 || days > 30 {
		t.Errorf("mobile ttl = %.1f days", days)
	}
	if r := row(raw); r.RevokedAt == nil || r.RevokedReason != RevokeReasonRotated {
		t.Errorf("old token = %+v", r)
	}

	grace, err := rotate(raw)
	if err != nil || grace.Rotated || grace.NewRefresh == "" {
		t.Fatalf("reuse inside the grace window: %+v %v", grace, err)
	}
	db.Model(&models.RefreshToken{}).Where("token_hash = ?", hashToken(raw)).Update("revoked_at", time.Now().Add(-time.Minute))
	if _, err := rotate(raw); !errors.Is(err, ErrRefreshTokenReuse) {
		t.Errorf("reuse after the grace window: %v", err)
	}
	if n := active(); n != 0 {
		t.Errorf("%d sessions survived a detected theft", n)
	}
	if _, err := rotate(first.NewRefresh); !errors.Is(err, ErrRefreshTokenReuse) {
		t.Errorf("a token revoked for theft must get no grace: %v", err)
	}

	raw = create("web")
	if err := s.RevokeRefreshToken(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := rotate(raw); !errors.Is(err, ErrRefreshTokenReuse) {
		t.Errorf("after logout: %v", err)
	}

	raw = create("web")
	db.Model(&models.RefreshToken{}).Where("token_hash = ?", hashToken(raw)).Update("expires_at", time.Now().Add(-time.Second))
	if _, err := rotate(raw); !errors.Is(err, ErrExpiredRefreshToken) || row(raw).RevokedReason != RevokeReasonExpired {
		t.Errorf("expired: %v", err)
	}

	raw = create("mobile")
	db.Model(&models.RefreshToken{}).Where("token_hash = ?", hashToken(raw)).Update("session_started_at", time.Now().AddDate(0, 0, -89))
	res, err := rotate(raw)
	if err != nil || time.Until(res.RefreshExpiresAt) > 25*time.Hour {
		t.Errorf("sliding expiry must stop at the absolute limit: %+v %v", res, err)
	}
	db.Model(&models.RefreshToken{}).Where("token_hash = ?", hashToken(res.NewRefresh)).Update("session_started_at", time.Now().AddDate(0, 0, -91))
	if _, err := rotate(res.NewRefresh); !errors.Is(err, ErrExpiredRefreshToken) {
		t.Errorf("session older than the absolute limit: %v", err)
	}
}

func TestConcurrentRotationNeverLogsOut(t *testing.T) {
	db, h, _ := setup(t)
	user := testdb.User(t, db, nil)
	raw, err := h.auth.CreateRefreshToken(context.Background(), user.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const n = 8
	var wg gosync.WaitGroup
	results := make([]*RotateResult, n)
	errs := make([]error, n)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = h.auth.RotateRefreshTokenEx(context.Background(), raw, "", "")
		}()
	}
	wg.Wait()
	rotated, seen := 0, map[string]bool{}
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("racer %d: %v", i, errs[i])
		}
		if results[i].Rotated {
			rotated++
		}
		seen[results[i].NewRefresh] = true
	}
	if rotated != 1 || len(seen) != n {
		t.Errorf("%d rotations, %d distinct tokens", rotated, len(seen))
	}
}

func TestGoogleLoginAndCallback(t *testing.T) {
	db, h, g := setup(t)
	login := testhttp.Call(t, h.GoogleLogin, "", "GET /login", "", "").Expect(t, 307)
	location, _ := url.Parse(login.Header().Get("Location"))
	state := location.Query().Get("state")
	if state == "" || location.Query().Get("access_type") != "offline" || !strings.Contains(login.Header().Get("Set-Cookie"), state) {
		t.Fatalf("location = %s", location)
	}

	callback := func(query, cookie string) (string, http.Header) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/cb?"+query, nil)
		if cookie != "" {
			c.Request.AddCookie(&http.Cookie{Name: oauthStateCookieName, Value: cookie})
		}
		h.GoogleCallback(c)
		if w.Code != 307 {
			t.Fatalf("status %d", w.Code)
		}
		return w.Header().Get("Location"), w.Header()
	}
	expect := func(name, query, cookie, want string) {
		t.Helper()
		if got, _ := callback(query, cookie); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	const ok, fail = "https://web.test/login?auth=success", "https://web.test/login?reason="
	expect("denied", "error=access_denied&error_description=no", "s", fail+"oauth_error%3A+access_denied+-+no")
	expect("no code", "state=s", "s", fail+"missing_code_or_state")
	expect("forged state", "code=c&state=s", "other", fail+"state_mismatch")
	expect("no state cookie", "code=c&state=s", "", fail+"state_mismatch")

	location2, header := callback("code=c&state=s", "s")
	if location2 != ok || !strings.Contains(fmt.Sprint(header["Set-Cookie"]), "refresh_token=") {
		t.Errorf("success: %s %v", location2, header["Set-Cookie"])
	}
	var user models.User
	db.Where("google_id = ?", "g1").First(&user)
	if user.GoogleAccessToken == nil || *user.GoogleAccessToken != "at" || *user.GoogleRefreshToken != "rt" || !user.GoogleClassroomEnabled {
		t.Errorf("stored = %+v", user)
	}

	// Google omits the refresh token on later logins; keep the stored one.
	g.token = `{"access_token":"at2","token_type":"Bearer"}`
	expect("second login", "code=c&state=s", "s", ok)
	if u := testdb.Reload[models.User](t, db, user.ID); *u.GoogleAccessToken != "at2" || *u.GoogleRefreshToken != "rt" || u.GoogleTokenExpiry != nil {
		t.Errorf("stored = %+v", u)
	}

	g.user = strings.Replace(g.user, "student.itera.ac.id", "gmail.com", 1)
	expect("wrong domain", "code=c&state=s", "s", fail+"email_domain_not_allowed")
	g.userStatus = 500
	expect("userinfo down", "code=c&state=s", "s", fail+"userinfo_failed")
	g.tokenStatus = 400
	expect("bad code", "code=c&state=s", "s", fail+"exchange_failed")
}

func TestMobileSession(t *testing.T) {
	db, h, g := setup(t)
	native := func(body string) testhttp.Response {
		return testhttp.Call(t, h.GoogleNative, "", "POST /native", "", body)
	}
	native(`{}`).Expect(t, 400)
	res := native(`{"server_auth_code":" c "}`).Expect(t, 200)
	refresh := res.JSON["refresh_token"].(string)
	if res.JSON["is_new_user"] != true || res.JSON["access_token"] == "" || refresh == "" {
		t.Fatalf("body = %v", res.JSON)
	}
	if _, err := h.auth.ParseAccessToken(res.JSON["access_token"].(string)); err != nil {
		t.Error(err)
	}

	res = testhttp.Call(t, h.Refresh, "", "POST /refresh", "", `{"refresh_token":"`+refresh+`"}`).Expect(t, 200)
	rotated, _ := res.JSON["refresh_token"].(string)
	if rotated == "" || rotated == refresh || res.Header().Get("X-Refresh-Rotated") != "true" {
		t.Errorf("mobile needs the rotated token in the body: %v", res.JSON)
	}
	testhttp.Call(t, h.Logout, "", "POST /logout", "", `{"refresh_token":"`+rotated+`"}`).Expect(t, 204)
	testhttp.Call(t, h.Refresh, "", "POST /refresh", "", `{"refresh_token":"`+rotated+`"}`).Expect(t, 401)
	testhttp.Call(t, h.Refresh, "", "POST /refresh", "", "").Expect(t, 401)
	testhttp.Call(t, h.Logout, "", "POST /logout", "", "").Expect(t, 204)

	web, err := h.auth.CreateRefreshToken(context.Background(), testdb.User(t, db, nil).ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	res = testhttp.Call(t, h.Refresh, "", "POST /refresh", "", `{"refresh_token":"`+web+`"}`).Expect(t, 200)
	if _, exposed := res.JSON["refresh_token"]; exposed || !strings.Contains(res.Header().Get("Set-Cookie"), "HttpOnly") {
		t.Error("a web refresh token belongs in the httpOnly cookie only")
	}

	g.user = strings.Replace(g.user, "true", "false", 1)
	native(`{"server_auth_code":"c"}`).Expect(t, 400)
	g.user = strings.Replace(strings.Replace(g.user, "false", "true", 1), "student.itera.ac.id", "gmail.com", 1)
	native(`{"server_auth_code":"c"}`).Expect(t, 403)
	g.userStatus = 401
	native(`{"server_auth_code":"c"}`).Expect(t, 401)
	g.tokenStatus = 400
	native(`{"server_auth_code":"c"}`).Expect(t, 401)

	// A database outage is not an invalid session.
	sqlDB, _ := db.DB()
	sqlDB.Close()
	testhttp.Call(t, h.Refresh, "", "POST /refresh", "", `{"refresh_token":"x"}`).Expect(t, 503)
}

func TestMe(t *testing.T) {
	db, h, _ := setup(t)
	user := testdb.User(t, db, nil)
	if res := testhttp.Call(t, h.Me, "", "GET /me", user.ID, "").Expect(t, 200); res.JSON["email"] != user.Email {
		t.Errorf("body = %v", res.JSON)
	}
	testhttp.Call(t, h.Me, "", "GET /me", "ghost", "").Expect(t, 401)
	testhttp.Call(t, h.Me, "", "GET /me", "", "").Expect(t, 401)
}

type fakeLMS struct {
	providers []string
	records   map[string][]AssignmentRecord
	errs      map[string]error
	merged    int
}

func (f *fakeLMS) GetEnabledProviders(*models.User) []string { return f.providers }
func (f *fakeLMS) FetchProviderAssignments(_ context.Context, p string, _ *models.User) ([]AssignmentRecord, error) {
	return f.records[p], f.errs[p]
}
func (f *fakeLMS) MergeAvailableClassCodes(_ context.Context, _ string, r []AssignmentRecord) {
	f.merged += len(r)
}

func TestSyncAfterLogin(t *testing.T) {
	db, h, _ := setup(t)
	call := func(id string) testhttp.Response { return testhttp.Call(t, h.SyncAfterLogin, "", "POST /sync", id, "") }
	rec := func(id string) AssignmentRecord {
		return AssignmentRecord{ExternalID: id, Title: id, Course: "C", Deadline: time.Now().Add(time.Hour)}
	}
	user := testdb.User(t, db, nil)

	call("").Expect(t, 401)
	if res := call(user.ID).Expect(t, 200); res.JSON["message"] != "no_lms_configured" {
		t.Errorf("without a provider: %v", res.JSON)
	}
	lms := &fakeLMS{}
	h.SetCalendarProvider(lms)
	if res := call(user.ID).Expect(t, 200); res.JSON["message"] != "no_lms_configured" {
		t.Errorf("nothing enabled: %v", res.JSON)
	}

	lms.providers = []string{"moodle", "google_classroom"}
	lms.errs = map[string]error{"moodle": errors.New("down"), "google_classroom": errors.New("down")}
	if res := call(user.ID).Expect(t, 200); res.JSON["synced"] != false || res.JSON["message"] != "sync_failed" {
		t.Errorf("all providers failed: %v", res.JSON)
	}
	if u := testdb.Reload[models.User](t, db, user.ID); u.LMSLastSyncedAt != nil {
		t.Error("a failed sync must not start the cooldown")
	}

	partial := &sync.PartialFetchError{Assignments: []AssignmentRecord{rec("g1")}, FailedCourses: []string{"x"}, Err: errors.New("one course")}
	lms.errs = map[string]error{"moodle": errors.New("down"), "google_classroom": partial}
	res := call(user.ID).Expect(t, 200)
	if res.JSON["synced"] != true || res.JSON["totalEvents"] != 1.0 || res.JSON["newAssignmentsCount"] != 1.0 || lms.merged != 1 {
		t.Errorf("partial: %v merged=%d", res.JSON, lms.merged)
	}
	u := testdb.Reload[models.User](t, db, user.ID)
	if u.LMSLastSyncedAt == nil || u.GoogleLastSyncedAt == nil || u.MoodleLastSyncedAt != nil {
		t.Errorf("timestamps = %+v", u)
	}
	if res := call(user.ID).Expect(t, 429); res.Header().Get("Retry-After") == "" {
		t.Error("Retry-After missing")
	}
}
