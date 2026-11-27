package model

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

const (
	TokenTTLKey         = "auth.token_ttl_minutes"
	AllowPublicAdminKey = "security.allow_public_admin"
	AllowedCIDRsKey     = "security.allowed_cidrs"
	LoginMaxAttemptsKey = "security.login_max_attempts"
	LoginLockMinutesKey = "security.login_lock_minutes"

	DefaultTokenTTLMinutes  = 1440
	MinTokenTTLMinutes      = 60
	MaxTokenTTLMinutes      = 43200
	DefaultLoginMaxAttempts = 5
	MinLoginMaxAttempts     = 3
	MaxLoginMaxAttempts     = 20
	DefaultLoginLockMinutes = 15
	MinLoginLockMinutes     = 1
	MaxLoginLockMinutes     = 1440
	MaxAllowedCIDRs         = 64
)

// SecuritySettings is the editable security policy of the admin console.
type SecuritySettings struct {
	TokenTTLMinutes  int      `json:"token_ttl_minutes"`
	AllowPublicAdmin bool     `json:"allow_public_admin"`
	AllowedCIDRs     []string `json:"allowed_cidrs"`
	LoginMaxAttempts int      `json:"login_max_attempts"`
	LoginLockMinutes int      `json:"login_lock_minutes"`
}

// DefaultSecuritySettings returns the security-first defaults used when a
// setting is missing or invalid.
func DefaultSecuritySettings() SecuritySettings {
	return SecuritySettings{
		TokenTTLMinutes:  DefaultTokenTTLMinutes,
		AllowPublicAdmin: false,
		AllowedCIDRs:     []string{},
		LoginMaxAttempts: DefaultLoginMaxAttempts,
		LoginLockMinutes: DefaultLoginLockMinutes,
	}
}

// LoadSecuritySettings reads the persisted policy, falling back to defaults for
// missing or malformed values.
func LoadSecuritySettings(db *gorm.DB) (SecuritySettings, error) {
	settings := DefaultSecuritySettings()

	raw, ok, err := getSettingWithPresence(db, TokenTTLKey)
	if err != nil {
		return settings, err
	}
	if ok {
		if value, convErr := strconv.Atoi(raw); convErr == nil && ValidTokenTTL(value) {
			settings.TokenTTLMinutes = value
		}
	}

	raw, ok, err = getSettingWithPresence(db, AllowPublicAdminKey)
	if err != nil {
		return settings, err
	}
	if ok {
		settings.AllowPublicAdmin = raw == "true"
	}

	raw, ok, err = getSettingWithPresence(db, AllowedCIDRsKey)
	if err != nil {
		return settings, err
	}
	if ok {
		if prefixes, normErr := NormalizeCIDRs(splitCIDRs(raw)); normErr == nil {
			settings.AllowedCIDRs = prefixes
		}
	}

	raw, ok, err = getSettingWithPresence(db, LoginMaxAttemptsKey)
	if err != nil {
		return settings, err
	}
	if ok {
		if value, convErr := strconv.Atoi(raw); convErr == nil && value >= MinLoginMaxAttempts && value <= MaxLoginMaxAttempts {
			settings.LoginMaxAttempts = value
		}
	}

	raw, ok, err = getSettingWithPresence(db, LoginLockMinutesKey)
	if err != nil {
		return settings, err
	}
	if ok {
		if value, convErr := strconv.Atoi(raw); convErr == nil && value >= MinLoginLockMinutes && value <= MaxLoginLockMinutes {
			settings.LoginLockMinutes = value
		}
	}

	return settings, nil
}

// SaveSecuritySettings persists an already validated policy.
func SaveSecuritySettings(db *gorm.DB, settings SecuritySettings) error {
	return db.Transaction(func(tx *gorm.DB) error {
		values := map[string]string{
			TokenTTLKey:         strconv.Itoa(settings.TokenTTLMinutes),
			AllowPublicAdminKey: strconv.FormatBool(settings.AllowPublicAdmin),
			AllowedCIDRsKey:     strings.Join(settings.AllowedCIDRs, ","),
			LoginMaxAttemptsKey: strconv.Itoa(settings.LoginMaxAttempts),
			LoginLockMinutesKey: strconv.Itoa(settings.LoginLockMinutes),
		}
		for key, value := range values {
			if err := tx.Save(&SystemConfig{Key: key, Value: value}).Error; err != nil {
				return fmt.Errorf("save setting %s: %w", key, err)
			}
		}
		return nil
	})
}

// ValidateSecuritySettings validates ranges and normalizes the CIDR list in place.
func ValidateSecuritySettings(settings *SecuritySettings) error {
	if !ValidTokenTTL(settings.TokenTTLMinutes) {
		return fmt.Errorf("登录有效期必须在 1 到 720 小时之间，且为整小时")
	}
	if settings.LoginMaxAttempts < MinLoginMaxAttempts || settings.LoginMaxAttempts > MaxLoginMaxAttempts {
		return fmt.Errorf("登录失败上限必须在 %d 到 %d 次之间", MinLoginMaxAttempts, MaxLoginMaxAttempts)
	}
	if settings.LoginLockMinutes < MinLoginLockMinutes || settings.LoginLockMinutes > MaxLoginLockMinutes {
		return fmt.Errorf("锁定时长必须在 %d 到 %d 分钟之间", MinLoginLockMinutes, MaxLoginLockMinutes)
	}
	prefixes, err := NormalizeCIDRs(settings.AllowedCIDRs)
	if err != nil {
		return err
	}
	settings.AllowedCIDRs = prefixes
	return nil
}

// ValidTokenTTL reports whether minutes is a supported token lifetime.
func ValidTokenTTL(minutes int) bool {
	return minutes >= MinTokenTTLMinutes && minutes <= MaxTokenTTLMinutes && minutes%60 == 0
}

// NormalizeCIDRs validates, canonicalizes and de-duplicates user supplied
// network ranges. Bare IPs become /32 or /128 prefixes.
func NormalizeCIDRs(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		prefix, err := parsePrefix(item)
		if err != nil {
			return nil, fmt.Errorf("网段 %q 格式无效，请使用 CIDR 或 IP", item)
		}
		if prefix.Bits() == 0 {
			return nil, fmt.Errorf("不能把 %q 加入允许列表；如需允许公网请开启「允许公网访问」", item)
		}
		canonical := prefix.String()
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		out = append(out, canonical)
	}
	if len(out) > MaxAllowedCIDRs {
		return nil, fmt.Errorf("允许网段最多 %d 条", MaxAllowedCIDRs)
	}
	return out, nil
}

// ParseAllowedPrefixes converts the persisted strings into prefixes, skipping
// malformed entries instead of failing the whole request.
func ParseAllowedPrefixes(raw []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(raw))
	for _, item := range raw {
		if prefix, err := parsePrefix(item); err == nil {
			out = append(out, prefix)
		}
	}
	return out
}

func parsePrefix(item string) (netip.Prefix, error) {
	if prefix, err := netip.ParsePrefix(item); err == nil {
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(item)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

func splitCIDRs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return strings.Split(raw, ",")
}
