// Package testdb gives a test its own migrated Postgres schema.
//
// Tests that need it are skipped unless TEST_DATABASE_URL is set, e.g.
//
//	TEST_DATABASE_URL="postgresql://user@127.0.0.1:5432/scratch?sslmode=disable" go test ./...
//
// Every call creates a schema with a random name and drops it afterwards, so
// packages can run in parallel and existing schemas are never touched.
package testdb

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeremi16/ressist-api/internal/database"
	"github.com/jeremi16/ressist-api/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// EnvVar names the environment variable holding the scratch database URL.
const EnvVar = "TEST_DATABASE_URL"

// New returns a migrated, empty database, or skips the test.
func New(t testing.TB) *gorm.DB {
	t.Helper()
	raw := os.Getenv(EnvVar)
	if raw == "" {
		t.Skip(EnvVar + " not set; skipping database test")
	}
	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")

	admin := open(t, raw)
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %s: %v", EnvVar, err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db := open(t, u.String())

	// Registered last, so it runs before the connections close.
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func open(t testing.TB, dsn string) *gorm.DB {
	t.Helper()
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

// User inserts a user with unique identity columns after applying edit.
func User(t testing.TB, db *gorm.DB, edit func(*models.User)) *models.User {
	t.Helper()
	id := uuid.NewString()
	user := &models.User{ID: id, Email: id + "@example.test", GoogleID: "g-" + id, Name: "Mahasiswa"}
	if edit != nil {
		edit(user)
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return user
}

// Reload reads a row again by primary key.
func Reload[T any](t testing.TB, db *gorm.DB, id string) T {
	t.Helper()
	var row T
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		t.Fatalf("reload %s: %v", id, err)
	}
	return row
}
