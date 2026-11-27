package cert

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

type legacyCertificate struct {
	ID         uint `gorm:"primaryKey"`
	Domains    string
	SourceType string
	CertPEM    string
	KeyPEM     string
	ExpiresAt  time.Time
	LastStatus string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (legacyCertificate) TableName() string {
	return "certificates"
}

func TestMigrateLegacyCertificateColumns(t *testing.T) {
	db, err := model.Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DROP TABLE certificates").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE certificates (
		id integer PRIMARY KEY AUTOINCREMENT,
		domains text NOT NULL,
		source_type text NOT NULL,
		provider_id integer,
		acme_email text,
		cert_pem text,
		key_pem text,
		expires_at datetime,
		last_status text,
		created_at datetime,
		updated_at datetime
	)`).Error; err != nil {
		t.Fatal(err)
	}

	certPEM, keyPEM := testCertificate(t, []string{"legacy.example.com"})
	legacy := legacyCertificate{
		Domains:    "legacy.example.com",
		SourceType: "manual",
		CertPEM:    certPEM,
		KeyPEM:     keyPEM,
		ExpiresAt:  time.Now().Add(90 * 24 * time.Hour),
		LastStatus: "issued",
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}

	store, err := NewStore(filepath.Join(t.TempDir(), "certs"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := MigrateLegacy(db, store, log); err != nil {
		t.Fatal(err)
	}

	gotCert, gotKey, err := store.Load(legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotCert) != certPEM || string(gotKey) != keyPEM {
		t.Fatal("certificate files do not match the legacy database row")
	}

	columns, err := tableColumns(db, "certificates")
	if err != nil {
		t.Fatal(err)
	}
	if columns["cert_pem"] || columns["key_pem"] {
		t.Fatalf("legacy PEM columns still exist: %v", columns)
	}

	var row model.Certificate
	if err := db.First(&row, legacy.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Domains != "legacy.example.com" || row.SourceType != "manual" || row.LastStatus != "issued" {
		t.Fatalf("metadata was not preserved: %+v", row)
	}

	// Running again must be a no-op.
	if err := MigrateLegacy(db, store, log); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateLegacySkipsIncompletePairs(t *testing.T) {
	db, err := model.Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DROP TABLE certificates").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE certificates (
		id integer PRIMARY KEY AUTOINCREMENT,
		domains text NOT NULL,
		source_type text NOT NULL,
		cert_pem text,
		key_pem text,
		expires_at datetime,
		last_status text
	)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO certificates (domains, source_type, cert_pem, key_pem, last_status)
		VALUES ('pending.example.com', 'acme', '', '', 'pending')`).Error; err != nil {
		t.Fatal(err)
	}

	store, err := NewStore(filepath.Join(t.TempDir(), "certs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacy(db, store, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	columns, err := tableColumns(db, "certificates")
	if err != nil {
		t.Fatal(err)
	}
	if columns["cert_pem"] || columns["key_pem"] {
		t.Fatalf("legacy PEM columns still exist: %v", columns)
	}
	var count int64
	if err := db.Model(&model.Certificate{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("row count = %d, want 1", count)
	}
}
