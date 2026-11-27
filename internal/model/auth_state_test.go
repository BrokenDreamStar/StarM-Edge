package model

import (
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func openAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestFreshDatabaseRequiresSetup(t *testing.T) {
	db := openAuthTestDB(t)
	state, legacy, err := EnsureAuthInitialized(db)
	if err != nil {
		t.Fatal(err)
	}
	if state.Initialized || legacy {
		t.Fatalf("fresh database initialized=%v legacy=%v", state.Initialized, legacy)
	}
	if username, _ := GetSetting(db, AdminUsernameKey); username != "" {
		t.Fatalf("fresh database has username %q", username)
	}
	if hash, _ := GetSetting(db, AdminPasswordKey); hash != "" {
		t.Fatalf("fresh database has password hash")
	}
}

func TestLegacyDefaultPasswordRequiresSetup(t *testing.T) {
	db := openAuthTestDB(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(db, AdminUsernameKey, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(db, AdminPasswordKey, string(hash)); err != nil {
		t.Fatal(err)
	}

	state, legacy, err := EnsureAuthInitialized(db)
	if err != nil {
		t.Fatal(err)
	}
	if state.Initialized || !legacy {
		t.Fatalf("legacy initialized=%v legacy=%v", state.Initialized, legacy)
	}
	if raw, _ := GetSetting(db, AuthInitializedKey); raw != "false" {
		t.Fatalf("initialized key=%q", raw)
	}
}

func TestChangedPasswordKeepsInstallationInitialized(t *testing.T) {
	db := openAuthTestDB(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("a-long-custom-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(db, AdminUsernameKey, "home"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(db, AdminPasswordKey, string(hash)); err != nil {
		t.Fatal(err)
	}

	state, legacy, err := EnsureAuthInitialized(db)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Initialized || legacy || state.Generation == "" {
		t.Fatalf("state=%+v legacy=%v", state, legacy)
	}

	again, _, err := EnsureAuthInitialized(db)
	if err != nil {
		t.Fatal(err)
	}
	if again.Generation != state.Generation {
		t.Fatalf("generation changed on restart: %q -> %q", state.Generation, again.Generation)
	}
}

func TestResetAuthClearsCredentials(t *testing.T) {
	db := openAuthTestDB(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("a-long-custom-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(db, AdminUsernameKey, "home"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(db, AdminPasswordKey, string(hash)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EnsureAuthInitialized(db); err != nil {
		t.Fatal(err)
	}

	if err := ResetAuth(db); err != nil {
		t.Fatal(err)
	}
	state, err := LoadAuthState(db)
	if err != nil {
		t.Fatal(err)
	}
	if state.Initialized {
		t.Fatal("state still initialized after reset")
	}
	if username, _ := GetSetting(db, AdminUsernameKey); username != "" {
		t.Fatalf("username remains %q", username)
	}
	if hash, _ := GetSetting(db, AdminPasswordKey); hash != "" {
		t.Fatalf("password hash remains")
	}
}
