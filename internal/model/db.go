package model

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	AdminUsernameKey = "admin.username"
	AdminPasswordKey = "admin.password_hash"
)

// Open opens the SQLite database and applies the schema.
func Open(path string) (*gorm.DB, error) {
	dsn := path
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	dsn += separator + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

	gormLog := gormlogger.New(
		log.New(os.Stderr, "", log.LstdFlags),
		gormlogger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  gormlogger.Warn,
			IgnoreRecordNotFoundError: true,
			Colorful:                  false,
		},
	)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: gormLog})
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	}
	if err := db.AutoMigrate(
		&SystemConfig{},
		&Provider{},
		&GatewayHost{},
		&StreamForward{},
		&Certificate{},
		&DdnsTask{},
		&Tunnel{},
	); err != nil {
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return db, nil
}

// GetSetting returns a setting value or an empty string when missing.
func GetSetting(db *gorm.DB, key string) (string, error) {
	var cfg SystemConfig
	err := db.Where("key = ?", key).First(&cfg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return cfg.Value, nil
}

// SetSetting upserts a setting.
func SetSetting(db *gorm.DB, key, value string) error {
	return db.Save(&SystemConfig{Key: key, Value: value}).Error
}
