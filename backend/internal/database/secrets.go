package database

import (
	"fmt"

	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"gorm.io/gorm"
)

// secretColumns are the users columns handled by the "secret" serializer.
var secretColumns = []string{"google_access_token", "google_refresh_token", "moodle_calendar_url"}

// CheckSecrets fails when the database holds encrypted values this process
// cannot read, so a lost or wrong key stops the start instead of every sync.
func CheckSecrets(db *gorm.DB) error {
	for _, column := range secretColumns {
		var sample []string
		if err := db.Table("users").Where(column+" LIKE ?", secretbox.Prefix+"%").Limit(1).Pluck(column, &sample).Error; err != nil {
			return fmt.Errorf("check %s: %w", column, err)
		}
		if len(sample) > 0 {
			if _, err := secretbox.Open(sample[0]); err != nil {
				return fmt.Errorf("check %s: %w", column, err)
			}
		}
	}
	return nil
}

// EncryptSecrets encrypts values stored before a key was configured and
// returns how many it changed. It does nothing without a key.
func EncryptSecrets(db *gorm.DB) (int64, error) {
	if !secretbox.Enabled() {
		return 0, nil
	}
	return rewriteSecrets(db, "NOT LIKE", secretbox.Seal)
}

// DecryptSecrets is the way back, needed before running a release that does
// not know encrypted values.
func DecryptSecrets(db *gorm.DB) (int64, error) {
	return rewriteSecrets(db, "LIKE", secretbox.Open)
}

func rewriteSecrets(db *gorm.DB, match string, convert func(string) (string, error)) (int64, error) {
	var total int64
	for _, column := range secretColumns {
		after := ""
		for {
			var rows []struct{ ID, Value string }
			if err := db.Table("users").Select("id, "+column+" AS value").
				Where(column+" <> '' AND "+column+" "+match+" ? AND id > ?", secretbox.Prefix+"%", after).
				Order("id").Limit(500).Scan(&rows).Error; err != nil {
				return total, fmt.Errorf("read %s: %w", column, err)
			}
			if len(rows) == 0 {
				break
			}
			for _, row := range rows {
				after = row.ID
				value, err := convert(row.Value)
				if err != nil {
					return total, fmt.Errorf("convert %s: %w", column, err)
				}
				// Guarded on the old value: a token refreshed meanwhile wins.
				res := db.Table("users").Where("id = ? AND "+column+" = ?", row.ID, row.Value).UpdateColumn(column, value)
				if res.Error != nil {
					return total, fmt.Errorf("write %s: %w", column, res.Error)
				}
				total += res.RowsAffected
			}
		}
	}
	return total, nil
}
