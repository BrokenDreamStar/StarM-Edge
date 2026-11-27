package model

import (
	"path/filepath"
	"testing"
)

func TestAdminListenPortRoundTrip(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "admin-port.db"))
	if err != nil {
		t.Fatal(err)
	}

	if port, ok, err := LoadAdminListenPort(db); err != nil || ok || port != 0 {
		t.Fatalf("missing setting: port=%d ok=%v err=%v", port, ok, err)
	}

	if err := SaveAdminListenPort(db, 31000); err != nil {
		t.Fatal(err)
	}
	port, ok, err := LoadAdminListenPort(db)
	if err != nil || !ok || port != 31000 {
		t.Fatalf("loaded port=%d ok=%v err=%v", port, ok, err)
	}

	if err := SetSetting(db, AdminListenPortKey, "not-a-port"); err != nil {
		t.Fatal(err)
	}
	if port, ok, err := LoadAdminListenPort(db); err != nil || ok || port != 0 {
		t.Fatalf("malformed setting should be ignored: port=%d ok=%v err=%v", port, ok, err)
	}
}

func TestValidateAdminListenPort(t *testing.T) {
	for _, port := range []int{1, 80, 28080, 65535} {
		if err := ValidateAdminListenPort(port); err != nil {
			t.Fatalf("port %d should be valid: %v", port, err)
		}
	}
	for _, port := range []int{-1, 0, 65536} {
		if err := ValidateAdminListenPort(port); err == nil {
			t.Fatalf("port %d should be rejected", port)
		}
	}
}
