package user

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
)

// revoker stands in for Google's revoke endpoint.
type revoker struct {
	bodies []string
	err    error
}

func (r *revoker) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	r.bodies = append(r.bodies, string(body))
	if r.err != nil {
		return nil, r.err
	}
	return &http.Response{StatusCode: 200, Body: http.NoBody, Request: req}, nil
}

func TestDeleteAccount(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	google := &revoker{err: errors.New("google is down")}
	h.http = &http.Client{Transport: google}
	add := func() *models.User {
		u := testdb.User(t, db, func(u *models.User) { u.GoogleRefreshToken = ptr("refresh") })
		for _, row := range []any{
			&models.Event{ID: "e" + u.ID[:30], SyncKey: "k", UserID: u.ID, Deadline: time.Now()},
			&models.RefreshToken{UserID: u.ID, TokenHash: "h" + u.ID, ExpiresAt: time.Now()},
			&models.ApiKey{UserID: u.ID, Name: "n", Prefix: "p", KeyHash: "h" + u.ID},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		return u
	}
	victim, other := add(), add()

	testhttp.Call(t, h.DeleteCurrentUser, "", "DELETE /u", "", `{}`).Expect(t, 401)
	testhttp.Call(t, h.DeleteCurrentUser, "", "DELETE /u", victim.ID, ``).Expect(t, 400)
	testhttp.Call(t, h.DeleteCurrentUser, "", "DELETE /u", victim.ID, `{"confirm_email":"`+other.Email+`"}`).Expect(t, 400)
	if len(google.bodies) != 0 {
		t.Fatal("revoked without confirmation")
	}
	// Google being down must not keep the data.
	testhttp.Call(t, h.DeleteCurrentUser, "", "DELETE /u", victim.ID, `{"confirm_email":" `+strings.ToUpper(victim.Email)+`"}`).Expect(t, 200)
	if len(google.bodies) != 1 || google.bodies[0] != "token=refresh" {
		t.Errorf("revoke = %q", google.bodies)
	}
	for _, model := range []any{&models.Event{}, &models.RefreshToken{}, &models.ApiKey{}} {
		var mine, theirs int64
		db.Model(model).Where("user_id = ?", victim.ID).Count(&mine)
		db.Model(model).Where("user_id = ?", other.ID).Count(&theirs)
		if mine != 0 || theirs != 1 {
			t.Errorf("%T: %d left, other user has %d", model, mine, theirs)
		}
	}
	testhttp.Call(t, h.DeleteCurrentUser, "", "DELETE /u", victim.ID, `{"confirm_email":"x"}`).Expect(t, 404)
}

func TestPreferenceLimits(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, nil)
	for name, body := range map[string]string{
		"hour not a number": `{"reminder_hours":"[\"soon\"]"}`,
		"hour zero":         `{"reminder_hours":"[0]"}`,
		"hour too far":      `{"reminder_hours":"[169]"}`,
		"too many hours":    `{"reminder_hours":"[1,2,3,4,5,6,7,8,9,10,11]"}`,
		"muted not a list":  `{"muted_courses":"{}"}`,
		"aliases not a map": `{"course_aliases":"[]"}`,
		"filters broken":    `{"course_class_filters":"{"}`,
		"name too long":     `{"muted_courses":"[\"` + strings.Repeat("x", maxNameRunes+1) + `\"]"}`,
		"document too long": `{"course_aliases":"{\"a\":\"` + strings.Repeat("x", maxPreferenceBytes) + `\"}"}`,
	} {
		if res := testhttp.Call(t, h.UpdateCurrentUser, "", "PUT /u", user.ID, body); res.Code != 400 {
			t.Errorf("%s: %d %s", name, res.Code, res.Body)
		}
	}
	for _, body := range []string{`{"reminder_hours":"[]"}`, `{"reminder_hours":"[\"24\",6]"}`, `{"class_code":"RA"}`, `{"muted_courses":""}`} {
		testhttp.Call(t, h.UpdateCurrentUser, "", "PUT /u", user.ID, body).Expect(t, 200)
	}
}

func TestConcurrentAliasEditsAreAllKept(t *testing.T) {
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, nil)
	var wg sync.WaitGroup
	for _, name := range strings.Split("abcdefgh", "") {
		wg.Go(func() {
			testhttp.Call(t, h.AddCourseAlias, "", "POST /a", user.ID, `{"original_name":"`+name+`","alias":"x"}`)
		})
	}
	wg.Wait()
	res := testhttp.Call(t, h.GetCourseAliases, "", "GET /a", user.ID, "").Expect(t, 200)
	if got := res.JSON["aliases"].(map[string]any); len(got) != 8 {
		t.Errorf("aliases = %v", got)
	}
}

func TestMoodleURLIsStoredEncrypted(t *testing.T) {
	t.Cleanup(func() { _ = secretbox.Configure("") })
	if err := secretbox.Configure(strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	db := testdb.New(t)
	h := NewHandler(db)
	user := testdb.User(t, db, nil)
	res := testhttp.Call(t, h.UpdateCurrentUser, "", "PUT /u", user.ID, `{"moodle_calendar_url":"`+moodleURL+`"}`).Expect(t, 200)
	if res.JSON["moodle_calendar_url"] != moodleURL {
		t.Errorf("response = %v", res.JSON["moodle_calendar_url"])
	}
	var stored string
	db.Table("users").Where("id = ?", user.ID).Select("moodle_calendar_url").Scan(&stored)
	if !secretbox.IsSealed(stored) {
		t.Errorf("stored = %q", stored)
	}
}
