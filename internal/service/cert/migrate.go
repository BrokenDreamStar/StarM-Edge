package cert

import (
	"fmt"
	"log/slog"
	"strings"

	"gorm.io/gorm"
)

const certificatesTable = "certificates"

// MigrateLegacy moves certificate material from the legacy cert_pem/key_pem
// columns into <data-dir>/certs/<id>/. It runs before the certificate manager
// loads its in-memory index and is safe to call on every startup:
// databases that never had the columns, or have already been migrated, are
// left untouched.
func MigrateLegacy(db *gorm.DB, store *Store, log *slog.Logger) error {
	columns, err := tableColumns(db, certificatesTable)
	if err != nil {
		return err
	}
	if !columns["cert_pem"] && !columns["key_pem"] {
		return nil
	}

	if columns["cert_pem"] && columns["key_pem"] {
		type legacyCertificate struct {
			ID      uint   `gorm:"column:id"`
			CertPEM string `gorm:"column:cert_pem"`
			KeyPEM  string `gorm:"column:key_pem"`
		}
		var rows []legacyCertificate
		if err := db.Table(certificatesTable).
			Select("id, cert_pem, key_pem").
			Scan(&rows).Error; err != nil {
			return fmt.Errorf("read legacy certificates: %w", err)
		}

		migrated := 0
		for _, row := range rows {
			if strings.TrimSpace(row.CertPEM) == "" || strings.TrimSpace(row.KeyPEM) == "" {
				continue
			}
			if err := store.Save(row.ID, []byte(row.CertPEM), []byte(row.KeyPEM)); err != nil {
				return fmt.Errorf("move certificate %d to files: %w", row.ID, err)
			}
			if _, _, err := store.Load(row.ID); err != nil {
				return fmt.Errorf("verify certificate %d files: %w", row.ID, err)
			}
			migrated++
		}
		if migrated > 0 {
			log.Info("migrated certificates from database to files", "count", migrated, "dir", store.Root())
		}
	}

	// Clear the material before dropping the columns. If DROP COLUMN is
	// unavailable on an old SQLite build, no private key is left behind.
	dropped := 0
	for _, column := range []string{"cert_pem", "key_pem"} {
		if !columns[column] {
			continue
		}
		if err := db.Exec("UPDATE " + certificatesTable + " SET " + column + " = ''").Error; err != nil {
			return fmt.Errorf("clear legacy column %s: %w", column, err)
		}
		if err := db.Exec("ALTER TABLE " + certificatesTable + " DROP COLUMN " + column).Error; err != nil {
			log.Warn("could not drop legacy certificate column; it has been cleared", "column", column, "error", err)
			continue
		}
		dropped++
	}
	// Rebuild the database file so dropped PEM pages do not linger in free
	// pages or the WAL.
	if dropped > 0 {
		if err := db.Exec("VACUUM").Error; err != nil {
			log.Warn("could not vacuum database after certificate migration", "error", err)
		}
	}
	return nil
}

func tableColumns(db *gorm.DB, table string) (map[string]bool, error) {
	var rows []struct {
		Name string `gorm:"column:name"`
	}
	if err := db.Raw("PRAGMA table_info(" + table + ")").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("inspect %s schema: %w", table, err)
	}
	columns := make(map[string]bool, len(rows))
	for _, row := range rows {
		columns[row.Name] = true
	}
	return columns, nil
}
