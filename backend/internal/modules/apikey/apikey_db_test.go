package apikey

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"github.com/jeremi16/ressist-api/internal/testdb"
	"github.com/jeremi16/ressist-api/internal/testhttp"
)

func TestGenerateRawKey(t *testing.T) {
	raw, prefix, err := generateRawKey(&config.Config{})
	if err != nil || !strings.HasPrefix(raw, "rsk_") || len(raw) != 47 || prefix != raw[:12] {
		t.Fatalf("raw=%q prefix=%q err=%v", raw, prefix, err)
	}
	if other, _, _ := generateRawKey(&config.Config{ApiKeyPrefix: "x_"}); !strings.HasPrefix(other, "x_") {
		t.Errorf("prefix ignored: %q", other)
	}
}

func TestLifecycle(t *testing.T) {
	db := testdb.New(t)
	svc := NewService(db, &config.Config{ApiKeyMaxPerUser: 2})
	h := NewHandler(svc)
	user, other := testdb.User(t, db, nil), testdb.User(t, db, nil)
	create := func(body string) testhttp.Response {
		return testhttp.Call(t, h.Create, "", "POST /k", user.ID, body)
	}

	for _, body := range []string{`{`, `{}`, `{"name":"  "}`, `{"name":"` + strings.Repeat("a", 65) + `"}`,
		`{"name":"a","scopes":["admin"]}`, `{"name":"a","expires_in_days":0}`, `{"name":"a","expires_in_days":366}`} {
		create(body).Expect(t, 400)
	}
	if res := create(`{"name":"a","expires_in_days":999}`); !strings.Contains(res.Body.String(), "(1-365)") {
		t.Errorf("message = %s", res.Body)
	}

	// 64 characters, more than 64 bytes.
	res := create(`{"name":"`+strings.Repeat("é", 64)+`","expires_in_days":365}`).Expect(t, 201)
	raw, id := res.JSON["api_key"].(string), res.JSON["id"].(string)
	stored := testdb.Reload[models.ApiKey](t, db, id)
	if stored.KeyHash == raw || stored.KeyHash != hashKey(raw) || stored.Prefix != raw[:12] {
		t.Error("only the hash may be stored")
	}
	if days := time.Until(*stored.ExpiresAt).Hours() / 24; days < 364 || days > 365 {
		t.Errorf("expires in %.1f days", days)
	}

	res = create(`{"name":"default expiry"}`).Expect(t, 201)
	expires, _ := time.Parse(time.RFC3339, res.JSON["expires_at"].(string))
	if days := time.Until(expires).Hours() / 24; days < 89 || days > 90 {
		t.Errorf("default expiry = %.1f days", days)
	}
	create(`{"name":"third"}`).Expect(t, 400)

	claims, err := svc.ValidateApiKey(t.Context(), " "+raw+" ")
	if err != nil || claims.Subject != user.ID {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
	for deadline := time.Now().Add(5 * time.Second); testdb.Reload[models.ApiKey](t, db, id).LastUsedAt == nil; {
		if time.Now().After(deadline) {
			t.Fatal("last_used_at never written")
		}
		time.Sleep(10 * time.Millisecond)
	}

	list := testhttp.Call(t, h.List, "", "GET /k", user.ID, "").Expect(t, 200)
	if len(list.JSON["keys"].([]any)) != 2 || strings.Contains(list.Body.String(), raw) || strings.Contains(list.Body.String(), stored.KeyHash) {
		t.Errorf("list = %s", list.Body)
	}

	del := func(userID, keyID string) int {
		return testhttp.Call(t, h.Delete, "/k/:id", "DELETE /k/"+keyID, userID, "").Code
	}
	if code := del(other.ID, id); code != 404 {
		t.Errorf("another user's key: %d", code)
	}
	if code := del(user.ID, "%20"); code != 400 {
		t.Errorf("blank id: %d", code)
	}
	if a, b := del(user.ID, id), del(user.ID, id); a != 200 || b != 200 {
		t.Errorf("revoke = %d, again = %d", a, b)
	}
	if _, err := svc.ValidateApiKey(t.Context(), raw); !errors.Is(err, ErrRevoked) {
		t.Errorf("err = %v", err)
	}
	create(`{"name":"slot is free again"}`).Expect(t, 201)

	testhttp.Call(t, h.List, "", "GET /k", "", "").Expect(t, 401)
	testhttp.Call(t, h.Create, "", "POST /k", "", "").Expect(t, 401)
	if code := del("", id); code != 401 {
		t.Errorf("anonymous delete = %d", code)
	}
}

func TestValidateRejects(t *testing.T) {
	db := testdb.New(t)
	svc := NewService(db, &config.Config{})
	user := testdb.User(t, db, nil)
	past := time.Now().Add(-time.Second)
	if err := db.Create(&models.ApiKey{ID: "old", UserID: user.ID, Name: "n", KeyHash: hashKey("old"), ExpiresAt: &past, Scopes: "[]"}).Error; err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]error{"": ErrNotFound, "nope": ErrNotFound, "old": ErrExpired} {
		if _, err := svc.ValidateApiKey(t.Context(), raw); !errors.Is(err, want) || !errors.Is(err, middleware.ErrInvalidAPIKey) {
			t.Errorf("%q: %v, want %v", raw, err, want)
		}
	}
}

func TestScopesAreStoredAndLegacyKeysKeepAccess(t *testing.T) {
	db := testdb.New(t)
	svc := NewService(db, &config.Config{})
	h := NewHandler(svc)
	user := testdb.User(t, db, nil)
	for body, want := range map[string]string{
		`{"name":"a"}`:                                       `["read"]`,
		`{"name":"b","scopes":[]}`:                           `["read"]`,
		`{"name":"c","scopes":["sync","read","sync"]}`:       `["read","sync"]`,
		`{"name":"d","scopes":["read","assignments:write"]}`: `["assignments:write","read"]`,
	} {
		res := testhttp.Call(t, h.Create, "", "POST /k", user.ID, body).Expect(t, 201)
		if res.JSON["scopes"] != want {
			t.Errorf("%s: scopes = %v", body, res.JSON["scopes"])
		}
		claims, err := svc.ValidateApiKey(t.Context(), res.JSON["api_key"].(string))
		if err != nil || len(claims.Scopes) == 0 {
			t.Errorf("%s: claims = %+v, %v", body, claims, err)
		}
	}
	legacy := models.ApiKey{UserID: user.ID, Name: "old", KeyHash: hashKey("legacy"), Scopes: "[]"}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if claims, err := svc.ValidateApiKey(t.Context(), "legacy"); err != nil || claims.Scopes != nil {
		t.Errorf("legacy claims = %+v, %v", claims, err)
	}
}

func TestConcurrentCreateRespectsTheLimit(t *testing.T) {
	db := testdb.New(t)
	svc := NewService(db, &config.Config{ApiKeyMaxPerUser: 2})
	user := testdb.User(t, db, nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _, _, _ = svc.Create(t.Context(), user.ID, "k", nil) })
	}
	wg.Wait()
	var count int64
	db.Model(&models.ApiKey{}).Count(&count)
	if count != 2 {
		t.Errorf("%d keys, want 2", count)
	}
}

func TestDatabaseFailureIsNotAnInvalidKey(t *testing.T) {
	db := testdb.New(t)
	svc := NewService(db, &config.Config{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := svc.ValidateApiKey(ctx, "k"); err == nil || errors.Is(err, middleware.ErrInvalidAPIKey) {
		t.Errorf("err = %v", err)
	}
}
