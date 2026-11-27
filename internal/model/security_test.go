package model

import (
	"path/filepath"
	"testing"
)

func TestSecuritySettingsRoundTrip(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "security.db"))
	if err != nil {
		t.Fatal(err)
	}

	defaults, err := LoadSecuritySettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if defaults.TokenTTLMinutes != DefaultTokenTTLMinutes || defaults.AllowPublicAdmin {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}

	settings := SecuritySettings{
		TokenTTLMinutes:  720,
		AllowPublicAdmin: true,
		AllowedCIDRs:     []string{"192.168.1.0/24", "10.1.2.3"},
		LoginMaxAttempts: 7,
		LoginLockMinutes: 30,
	}
	if err := ValidateSecuritySettings(&settings); err != nil {
		t.Fatal(err)
	}
	if err := SaveSecuritySettings(db, settings); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadSecuritySettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.TokenTTLMinutes != 720 || !loaded.AllowPublicAdmin || loaded.LoginMaxAttempts != 7 {
		t.Fatalf("loaded=%+v", loaded)
	}
	if len(loaded.AllowedCIDRs) != 2 || loaded.AllowedCIDRs[1] != "10.1.2.3/32" {
		t.Fatalf("cidrs=%v", loaded.AllowedCIDRs)
	}
}

func TestValidateSecuritySettingsRejectsUnsafeValues(t *testing.T) {
	cases := []SecuritySettings{
		{TokenTTLMinutes: 90, LoginMaxAttempts: 5, LoginLockMinutes: 15},
		{TokenTTLMinutes: 0, LoginMaxAttempts: 5, LoginLockMinutes: 15},
		{TokenTTLMinutes: 1440, LoginMaxAttempts: 2, LoginLockMinutes: 15},
		{TokenTTLMinutes: 1440, LoginMaxAttempts: 5, LoginLockMinutes: 0},
		{TokenTTLMinutes: 1440, LoginMaxAttempts: 5, LoginLockMinutes: 15, AllowedCIDRs: []string{"0.0.0.0/0"}},
		{TokenTTLMinutes: 1440, LoginMaxAttempts: 5, LoginLockMinutes: 15, AllowedCIDRs: []string{"not-a-cidr"}},
	}
	for _, item := range cases {
		settings := item
		if err := ValidateSecuritySettings(&settings); err == nil {
			t.Fatalf("expected error for %+v", item)
		}
	}
}

func TestNormalizeCIDRs(t *testing.T) {
	got, err := NormalizeCIDRs([]string{" 192.168.1.10 ", "192.168.1.10/32", "fd00::/8", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("normalized=%v", got)
	}
	if got[0] != "192.168.1.10/32" || got[1] != "fd00::/8" {
		t.Fatalf("normalized=%v", got)
	}
}
