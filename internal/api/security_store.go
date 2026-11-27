package api

import (
	"log/slog"
	"net/netip"
	"sync"

	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// SecurityStore keeps the security policy in memory so changes take effect
// immediately without restarting the process.
type SecurityStore struct {
	mu       sync.RWMutex
	current  model.SecuritySettings
	prefixes []netip.Prefix
	override bool
	log      *slog.Logger
}

// NewSecurityStore loads the persisted policy and applies the runtime public
// access override used for bootstrap and recovery.
func NewSecurityStore(db *gorm.DB, log *slog.Logger, allowPublicOverride bool) *SecurityStore {
	settings, err := model.LoadSecuritySettings(db)
	if err != nil {
		log.Warn("failed to load security settings, using defaults", "error", err)
		settings = model.DefaultSecuritySettings()
	}
	return &SecurityStore{
		current:  settings,
		prefixes: model.ParseAllowedPrefixes(settings.AllowedCIDRs),
		override: allowPublicOverride,
		log:      log,
	}
}

// Get returns the persisted policy.
func (s *SecurityStore) Get() model.SecuritySettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSettings(s.current)
}

// Effective returns the policy actually enforced at runtime, including the
// temporary startup override.
func (s *SecurityStore) Effective() model.SecuritySettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	settings := cloneSettings(s.current)
	if s.override {
		settings.AllowPublicAdmin = true
	}
	return settings
}

// Allows reports whether an address may access the admin console.
func (s *SecurityStore) Allows(addr netip.Addr) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.override || s.current.AllowPublicAdmin {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		return true
	}
	if cgnatPrefix.Contains(addr) {
		return true
	}
	for _, prefix := range s.prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// Set persists and applies a validated policy.
func (s *SecurityStore) Set(db *gorm.DB, settings model.SecuritySettings) error {
	if err := model.SaveSecuritySettings(db, settings); err != nil {
		return err
	}
	s.mu.Lock()
	s.current = cloneSettings(settings)
	s.prefixes = model.ParseAllowedPrefixes(settings.AllowedCIDRs)
	s.mu.Unlock()
	return nil
}

// RuntimeAllowPublic reports whether the startup override is active.
func (s *SecurityStore) RuntimeAllowPublic() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.override
}

func cloneSettings(settings model.SecuritySettings) model.SecuritySettings {
	cidrs := make([]string, len(settings.AllowedCIDRs))
	copy(cidrs, settings.AllowedCIDRs)
	settings.AllowedCIDRs = cidrs
	return settings
}
