package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	AuthInitializedKey       = "auth.initialized"
	AuthSessionGenerationKey = "auth.session_generation"

	// legacyDefaultPassword 只用于识别从未修改过默认密码的旧安装，
	// 不再作为任何新安装的初始凭据。
	legacyDefaultPassword = "admin123"
)

// AuthState is the persisted administrator state needed by the API layer.
type AuthState struct {
	Initialized bool
	Generation  string
}

// EnsureAuthInitialized migrates the administrator state on startup. Fresh
// installations have no credentials at all and must complete the setup wizard.
// Installations that still use the historical default password are marked
// uninitialized so they are migrated through the same wizard.
func EnsureAuthInitialized(db *gorm.DB) (AuthState, bool, error) {
	rawInitialized, hasInitialized, err := getSettingWithPresence(db, AuthInitializedKey)
	if err != nil {
		return AuthState{}, false, fmt.Errorf("read auth state: %w", err)
	}
	username, _, err := getSettingWithPresence(db, AdminUsernameKey)
	if err != nil {
		return AuthState{}, false, fmt.Errorf("read admin username: %w", err)
	}
	hash, _, err := getSettingWithPresence(db, AdminPasswordKey)
	if err != nil {
		return AuthState{}, false, fmt.Errorf("read admin password: %w", err)
	}

	initialized := false
	legacyDefault := false
	if hasInitialized {
		initialized = rawInitialized == "true"
	} else if username != "" && hash != "" {
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(legacyDefaultPassword)) == nil {
			legacyDefault = true
		} else {
			initialized = true
		}
		if err := SetSetting(db, AuthInitializedKey, strconv.FormatBool(initialized)); err != nil {
			return AuthState{}, legacyDefault, fmt.Errorf("persist auth state: %w", err)
		}
	}

	state := AuthState{Initialized: initialized}
	if initialized {
		generation, err := ensureGeneration(db)
		if err != nil {
			return AuthState{}, legacyDefault, err
		}
		state.Generation = generation
	}
	return state, legacyDefault, nil
}

// LoadAuthState reads the persisted state without migrating it.
func LoadAuthState(db *gorm.DB) (AuthState, error) {
	raw, has, err := getSettingWithPresence(db, AuthInitializedKey)
	if err != nil {
		return AuthState{}, err
	}
	state := AuthState{Initialized: has && raw == "true"}
	if state.Initialized {
		generation, _, err := getSettingWithPresence(db, AuthSessionGenerationKey)
		if err != nil {
			return AuthState{}, err
		}
		state.Generation = generation
	}
	return state, nil
}

// ResetAuth removes the administrator credentials and returns the instance to
// the setup wizard. It is only invoked from the local --reset-admin startup flag.
func ResetAuth(db *gorm.DB) error {
	generation, err := NewSessionGeneration()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&SystemConfig{}, "key IN ?", []string{AdminUsernameKey, AdminPasswordKey}).Error; err != nil {
			return fmt.Errorf("delete admin credentials: %w", err)
		}
		if err := tx.Save(&SystemConfig{Key: AuthInitializedKey, Value: "false"}).Error; err != nil {
			return fmt.Errorf("reset auth state: %w", err)
		}
		if err := tx.Save(&SystemConfig{Key: AuthSessionGenerationKey, Value: generation}).Error; err != nil {
			return fmt.Errorf("reset auth generation: %w", err)
		}
		return nil
	})
}

// NewSessionGeneration returns a random identifier used to revoke all tokens.
func NewSessionGeneration() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session generation: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func ensureGeneration(db *gorm.DB) (string, error) {
	generation, has, err := getSettingWithPresence(db, AuthSessionGenerationKey)
	if err != nil {
		return "", err
	}
	if has && generation != "" {
		return generation, nil
	}
	generation, err = NewSessionGeneration()
	if err != nil {
		return "", err
	}
	if err := SetSetting(db, AuthSessionGenerationKey, generation); err != nil {
		return "", fmt.Errorf("persist session generation: %w", err)
	}
	return generation, nil
}

func getSettingWithPresence(db *gorm.DB, key string) (string, bool, error) {
	var cfg SystemConfig
	err := db.Where("key = ?", key).First(&cfg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return cfg.Value, true, nil
}
