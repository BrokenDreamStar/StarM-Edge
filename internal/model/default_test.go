package model

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestBoolDefaultsWithSelect(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&GatewayHost{}); err != nil {
		t.Fatal(err)
	}
	row := GatewayHost{Enabled: false, Domain: "x.local", RouteType: "static_site", Target: "/tmp", CompressGzip: false, EnableTLS: false, ForceHTTPS: false, SkipTLSVerify: false}
	if err := db.Select("*").Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	var got GatewayHost
	if err := db.First(&got, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.CompressGzip || got.EnableTLS || got.ForceHTTPS || got.SkipTLSVerify {
		t.Fatalf("defaults overrode false: %+v", got)
	}
}
