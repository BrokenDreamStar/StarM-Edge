package ddns

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/libdns/libdns"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/dnsprovider"
)

// Manager runs DDNS tasks on a schedule and on demand.
type Manager struct {
	cfg    *config.Config
	db     *gorm.DB
	events *bus.EventBus
	log    *slog.Logger
	cipher *cryptoutil.Cipher
	detect *Detector

	syncMu sync.Mutex
	cron   *cron.Cron
	cancel func()

	zoneMu sync.Mutex
	zones  map[string]string
}

func NewManager(cfg *config.Config, db *gorm.DB, events *bus.EventBus, log *slog.Logger, cipher *cryptoutil.Cipher) *Manager {
	return &Manager{
		cfg:    cfg,
		db:     db,
		events: events,
		log:    log,
		cipher: cipher,
		detect: NewDetector(),
		zones:  make(map[string]string),
	}
}

func (m *Manager) Start(ctx context.Context) {
	ch, cancel := m.events.Subscribe(bus.TopicDdnsSync, 8)
	m.cancel = cancel
	m.cron = cron.New()
	if _, err := m.cron.AddFunc("*/5 * * * *", func() {
		syncCtx, done := context.WithTimeout(context.Background(), 2*time.Minute)
		defer done()
		m.SyncAll(syncCtx)
	}); err != nil {
		m.log.Error("schedule DDNS sync", "error", err)
	}
	m.cron.Start()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case payload, ok := <-ch:
				if !ok {
					return
				}
				id, _ := payload.Payload.(uint)
				syncCtx, done := context.WithTimeout(context.Background(), time.Minute)
				if id > 0 {
					if err := m.SyncTask(syncCtx, id, true); err != nil {
						m.log.Error("sync DDNS task", "id", id, "error", err)
					}
				} else {
					m.SyncAll(syncCtx)
				}
				done()
			}
		}
	}()
}

func (m *Manager) Shutdown() {
	if m.cron != nil {
		m.cron.Stop()
	}
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *Manager) SyncAll(ctx context.Context) {
	var tasks []model.DdnsTask
	if err := m.db.WithContext(ctx).Where("enabled = ?", true).Find(&tasks).Error; err != nil {
		m.log.Error("load DDNS tasks", "error", err)
		return
	}
	for _, task := range tasks {
		if err := m.SyncTask(ctx, task.ID, false); err != nil {
			m.log.Error("sync DDNS task", "id", task.ID, "name", task.Name, "error", err)
		}
	}
}

// SyncTask checks the current address and updates the DNS record.
func (m *Manager) SyncTask(ctx context.Context, id uint, force bool) error {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()

	var task model.DdnsTask
	if err := m.db.WithContext(ctx).First(&task, id).Error; err != nil {
		return fmt.Errorf("load DDNS task: %w", err)
	}
	var provider model.Provider
	if err := m.db.WithContext(ctx).First(&provider, task.ProviderID).Error; err != nil {
		return m.fail(ctx, task, fmt.Errorf("load provider: %w", err))
	}
	plain, err := m.cipher.Decrypt(provider.Credentials)
	if err != nil {
		return m.fail(ctx, task, fmt.Errorf("decrypt provider credentials: %w", err))
	}
	creds, err := dnsprovider.Parse(provider.Vendor, plain)
	if err != nil {
		return m.fail(ctx, task, err)
	}
	dnsClient, err := dnsprovider.LibDNS(provider.Vendor, creds)
	if err != nil {
		return m.fail(ctx, task, err)
	}

	address, err := m.detect.Detect(ctx, task.IPSource, task.SourceVal, task.IPVersion)
	if err != nil {
		return m.fail(ctx, task, err)
	}
	if !force && address == task.LastIP && strings.HasPrefix(task.LastStatus, "ok") {
		return nil
	}

	zone, err := m.resolveZone(ctx, dnsClient, task.ProviderID, task.Domain)
	if err != nil {
		return m.fail(ctx, task, err)
	}
	recordType := "A"
	if strings.EqualFold(task.IPVersion, "ipv6") {
		recordType = "AAAA"
	}
	record := libdns.RR{
		Name: libdns.RelativeName(task.Domain, zone),
		TTL:  10 * time.Minute,
		Type: recordType,
		Data: address,
	}
	if _, err := dnsClient.SetRecords(ctx, zone, []libdns.Record{record}); err != nil {
		return m.fail(ctx, task, fmt.Errorf("update %s record: %w", recordType, err))
	}

	now := time.Now()
	if err := m.db.WithContext(ctx).Model(&model.DdnsTask{}).Where("id = ?", task.ID).Updates(map[string]any{
		"last_ip":      address,
		"last_sync_at": now,
		"last_status":  "ok",
	}).Error; err != nil {
		return fmt.Errorf("save DDNS task: %w", err)
	}
	m.log.Info("DDNS record updated", "id", task.ID, "domain", task.Domain, "ip", address)
	m.events.Publish(bus.TopicResourceChanged, bus.ResourceChange{Resource: "ddns"})
	return nil
}

func (m *Manager) resolveZone(ctx context.Context, provider dnsprovider.Provider, providerID uint, domain string) (string, error) {
	cacheKey := fmt.Sprintf("%d|%s", providerID, domain)
	m.zoneMu.Lock()
	if zone, ok := m.zones[cacheKey]; ok {
		m.zoneMu.Unlock()
		return zone, nil
	}
	m.zoneMu.Unlock()

	if lister, ok := provider.(libdns.ZoneLister); ok {
		if zones, err := lister.ListZones(ctx); err == nil {
			if zone := bestZone(domain, zones); zone != "" {
				m.rememberZone(cacheKey, zone)
				return zone, nil
			}
		}
	}

	var lastErr error
	for _, candidate := range append([]string{domain}, zoneCandidates(domain)...) {
		if _, err := provider.GetRecords(ctx, candidate); err == nil {
			m.rememberZone(cacheKey, candidate)
			return candidate, nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no DNS zone found for %s", domain)
	}
	return "", fmt.Errorf("discover zone for %s: %w", domain, lastErr)
}

func (m *Manager) rememberZone(key, zone string) {
	m.zoneMu.Lock()
	m.zones[key] = zone
	m.zoneMu.Unlock()
}

func (m *Manager) fail(ctx context.Context, task model.DdnsTask, cause error) error {
	status := "error: " + truncate(cause.Error(), 240)
	_ = m.db.WithContext(ctx).Model(&model.DdnsTask{}).Where("id = ?", task.ID).Updates(map[string]any{
		"last_sync_at": time.Now(),
		"last_status":  status,
	}).Error
	m.events.Publish(bus.TopicResourceChanged, bus.ResourceChange{Resource: "ddns"})
	return cause
}

func bestZone(domain string, zones []libdns.Zone) string {
	best := ""
	for _, zone := range zones {
		name := strings.TrimSuffix(strings.ToLower(zone.Name), ".")
		if name == "" {
			continue
		}
		if domain == name || strings.HasSuffix(domain, "."+name) {
			if len(name) > len(best) {
				best = name
			}
		}
	}
	return best
}

func zoneCandidates(domain string) []string {
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return nil
	}
	out := make([]string, 0, len(labels)-1)
	for i := 1; i <= len(labels)-2; i++ {
		out = append(out, strings.Join(labels[i:], "."))
	}
	return out
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
