package tunnel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
)

// Manager reconciles FRP and Cloudflare tunnel runtimes with the database.
type Manager struct {
	cfg    *config.Config
	db     *gorm.DB
	events *bus.EventBus
	log    *slog.Logger
	cipher *cryptoutil.Cipher

	ctx       context.Context
	cancel    context.CancelFunc
	reloadMu  sync.Mutex
	mu        sync.Mutex
	active    map[uint]*instance
	subCancel func()
}

type instance struct {
	key    string
	cancel context.CancelFunc
	done   chan struct{}
}

func NewManager(cfg *config.Config, db *gorm.DB, events *bus.EventBus, log *slog.Logger, cipher *cryptoutil.Cipher) *Manager {
	return &Manager{
		cfg:    cfg,
		db:     db,
		events: events,
		log:    log,
		cipher: cipher,
		active: make(map[uint]*instance),
	}
}

func (m *Manager) Start(ctx context.Context) error {
	m.ctx, m.cancel = context.WithCancel(ctx)
	go func() {
		if err := m.Reload(m.ctx); err != nil {
			m.log.Error("initial tunnel reload", "error", err)
		}
	}()
	ch, cancel := m.events.Subscribe(bus.TopicTunnelReload, 8)
	m.subCancel = cancel
	go func() {
		for {
			select {
			case <-m.ctx.Done():
				return
			case _, ok := <-ch:
				if !ok {
					return
				}
				if err := m.Reload(m.ctx); err != nil {
					m.log.Error("reload tunnels", "error", err)
				}
			}
		}
	}()
	return nil
}

func (m *Manager) Shutdown() {
	if m.subCancel != nil {
		m.subCancel()
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Lock()
	instances := make([]*instance, 0, len(m.active))
	for _, inst := range m.active {
		instances = append(instances, inst)
	}
	m.active = make(map[uint]*instance)
	m.mu.Unlock()
	for _, inst := range instances {
		stopInstance(inst)
	}
}

func (m *Manager) Reload(ctx context.Context) error {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	var rows []model.Tunnel
	if err := m.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return fmt.Errorf("load tunnels: %w", err)
	}
	desired := make(map[uint]model.Tunnel)
	for _, row := range rows {
		if row.Enabled {
			desired[row.ID] = row
		}
	}

	var stale []*instance
	m.mu.Lock()
	for id, inst := range m.active {
		row, ok := desired[id]
		if !ok || inst.key != tunnelKey(row) {
			stale = append(stale, inst)
			delete(m.active, id)
		}
	}
	m.mu.Unlock()
	for _, inst := range stale {
		stopInstance(inst)
	}

	var failures []error
	for id, row := range desired {
		m.mu.Lock()
		_, running := m.active[id]
		m.mu.Unlock()
		if running {
			continue
		}
		inst, err := m.start(ctx, row)
		if err != nil {
			m.setStatus(row.ID, "error: "+truncate(err.Error(), 180))
			failures = append(failures, fmt.Errorf("tunnel %d: %w", id, err))
			continue
		}
		m.mu.Lock()
		m.active[id] = inst
		m.mu.Unlock()
	}
	return errors.Join(failures...)
}

func (m *Manager) start(ctx context.Context, row model.Tunnel) (*instance, error) {
	switch row.TunnelType {
	case "frp":
		runner, err := startFRP(ctx, row, m.log, m.reporter(row.ID))
		if err != nil {
			return nil, err
		}
		return &instance{key: tunnelKey(row), cancel: runner.cancel, done: runner.done}, nil
	case "cf_tunnel":
		runner, err := startCloudflareTunnel(ctx, row, m.cfg, m.db, m.cipher, m.log, m.reporter(row.ID))
		if err != nil {
			return nil, err
		}
		m.setStatus(row.ID, stateRunning)
		return &instance{key: tunnelKey(row), cancel: runner.cancel, done: runner.done}, nil
	default:
		return nil, fmt.Errorf("unsupported tunnel type %q", row.TunnelType)
	}
}

// reporter 把运行期状态写回数据库并广播给前端。
func (m *Manager) reporter(id uint) func(state, detail string) {
	return func(state, detail string) {
		status := state
		if detail != "" {
			status = state + ": " + detail
		}
		m.setStatus(id, status)
	}
}

func (m *Manager) setStatus(id uint, status string) {
	status = truncate(status, 255)
	if err := m.db.Model(&model.Tunnel{}).Where("id = ?", id).Update("status", status).Error; err != nil {
		m.log.Warn("update tunnel status", "id", id, "error", err)
		return
	}
	m.events.Publish(bus.TopicTunnelStatus, StatusEvent{ID: id, Status: status})
}

// StatusEvent 是隧道状态的实时推送载荷。
type StatusEvent struct {
	ID     uint   `json:"id"`
	Status string `json:"status"`
}

func tunnelKey(row model.Tunnel) string {
	return row.TunnelType + "|" + row.ServerCfg + "|" + row.ProxiesCfg
}

func stopInstance(inst *instance) {
	inst.cancel()
	select {
	case <-inst.done:
	case <-time.After(5 * time.Second):
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
