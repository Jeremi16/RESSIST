package database_test

import (
	"testing"

	"github.com/jeremi16/ressist-api/internal/database"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/testdb"
)

func TestStoredSecrets(t *testing.T) {
	t.Cleanup(func() { _ = secretbox.Configure("") })
	db := testdb.New(t)
	access, url := "plain-access", "https://moodle/export_execute.php?authtoken=x"
	old := testdb.User(t, db, func(u *models.User) { u.GoogleAccessToken, u.MoodleCalendarURL = &access, &url })
	raw := func(id, column string) (v *string) {
		db.Table("users").Where("id = ?", id).Select(column).Scan(&v)
		return
	}

	if n, err := database.EncryptSecrets(db); n != 0 || err != nil {
		t.Fatalf("without a key: %d, %v", n, err)
	}
	if err := secretbox.Configure("00000000000000000000000000000000000000000000000000000000000000aa"); err != nil {
		t.Fatal(err)
	}
	if n, err := database.EncryptSecrets(db); n != 2 || err != nil {
		t.Fatalf("encrypted %d, %v", n, err)
	}
	if n, _ := database.EncryptSecrets(db); n != 0 {
		t.Errorf("second run changed %d", n)
	}
	created := testdb.User(t, db, func(u *models.User) { u.GoogleAccessToken = &access })
	for _, id := range []string{old.ID, created.ID} {
		if v := raw(id, "google_access_token"); v == nil || !secretbox.IsSealed(*v) {
			t.Errorf("stored = %v", v)
		}
		if u := testdb.Reload[models.User](t, db, id); *u.GoogleAccessToken != access || u.GoogleRefreshToken != nil {
			t.Errorf("read = %+v", u)
		}
	}

	if err := database.CheckSecrets(db); err != nil {
		t.Errorf("right key: %v", err)
	}
	for _, key := range []string{"", "00000000000000000000000000000000000000000000000000000000000000bb"} {
		_ = secretbox.Configure(key)
		if database.CheckSecrets(db) == nil {
			t.Errorf("key %q must be refused", key)
		}
	}

	_ = secretbox.Configure("00000000000000000000000000000000000000000000000000000000000000aa")
	if n, err := database.DecryptSecrets(db); n != 3 || err != nil {
		t.Fatalf("decrypted %d, %v", n, err)
	}
	if v := raw(old.ID, "moodle_calendar_url"); v == nil || *v != url {
		t.Errorf("restored = %v", v)
	}
}
