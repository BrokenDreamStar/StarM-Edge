package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	certmanager "github.com/BrokenDreamStar/StarM-Edge/internal/service/cert"
)

// Manager owns the public HTTP/HTTPS listeners and the stream forwarding engine.
type Manager struct {
	cfg    *config.Config
	db     *gorm.DB
	events *bus.EventBus
	log    *slog.Logger
	certs  *certmanager.Manager

	mu        sync.RWMutex
	routes    map[string]*hostEntry
	httpSrv   *http.Server
	httpsSrv  *http.Server
	httpLn    net.Listener
	httpsLn   net.Listener
	httpAddr  string
	httpsAddr string
	streams   *StreamManager
	cancel    func()
	wg        sync.WaitGroup
}

func NewManager(cfg *config.Config, db *gorm.DB, events *bus.EventBus, log *slog.Logger, certs *certmanager.Manager) *Manager {
	return &Manager{
		cfg:    cfg,
		db:     db,
		events: events,
		log:    log,
		certs:  certs,
		routes: make(map[string]*hostEntry),
	}
}

// Start loads routes, binds the public listeners and subscribes to reloads.
func (m *Manager) Start(ctx context.Context) error {
	if err := m.Reload(ctx); err != nil {
		return err
	}
	if err := m.startHTTP(); err != nil {
		return err
	}
	if err := m.startHTTPS(); err != nil {
		m.shutdownServers()
		return err
	}

	m.streams = NewStreamManager(m.cfg, m.db, m.events, m.log)
	if err := m.streams.Start(ctx); err != nil {
		m.shutdownServers()
		return err
	}

	ch, cancel := m.events.Subscribe(bus.TopicGatewayReload, 8)
	m.cancel = cancel
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-ch:
				if !ok {
					return
				}
				if err := m.Reload(ctx); err != nil {
					m.log.Error("reload gateway routes", "error", err)
				}
			}
		}
	}()
	return nil
}

// Shutdown stops the public listeners and stream forwards.
func (m *Manager) Shutdown(ctx context.Context) {
	shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if m.cancel != nil {
		m.cancel()
	}
	if m.httpSrv != nil {
		_ = m.httpSrv.Shutdown(shutdownCtx)
	}
	if m.httpsSrv != nil {
		_ = m.httpsSrv.Shutdown(shutdownCtx)
	}
	if m.streams != nil {
		m.streams.Shutdown()
	}
	m.wg.Wait()
}

// Reload rebuilds the routing table from the database.
func (m *Manager) Reload(ctx context.Context) error {
	var rows []model.GatewayHost
	if err := m.db.WithContext(ctx).Order("id asc").Find(&rows).Error; err != nil {
		return fmt.Errorf("load gateway hosts: %w", err)
	}

	routes := make(map[string]*hostEntry, len(rows))
	for _, row := range rows {
		if !row.Enabled {
			continue
		}
		domain := normalizeHost(row.Domain)
		if domain == "" {
			continue
		}
		entry, err := buildRoute(row, m.log)
		if err != nil {
			m.log.Warn("skip invalid gateway host", "id", row.ID, "domain", row.Domain, "error", err)
			continue
		}
		routes[domain] = entry
	}

	m.mu.Lock()
	m.routes = routes
	m.mu.Unlock()

	if m.certs != nil {
		if err := m.certs.Reload(ctx); err != nil {
			m.log.Error("refresh certificate host bindings", "error", err)
		}
	}
	return nil
}

func (m *Manager) startHTTP() error {
	if disabledAddr(m.cfg.HTTPAddr) {
		return nil
	}
	ln, err := net.Listen("tcp", m.cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen HTTP %s: %w", m.cfg.HTTPAddr, err)
	}
	m.httpLn = ln
	m.httpAddr = ln.Addr().String()
	m.httpSrv = &http.Server{
		Handler:           http.HandlerFunc(m.serveHTTP),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		if err := m.httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.log.Error("HTTP gateway stopped", "error", err)
		}
	}()
	m.log.Info("HTTP gateway listening", "addr", m.httpAddr)
	return nil
}

func (m *Manager) startHTTPS() error {
	if disabledAddr(m.cfg.HTTPSAddr) {
		return nil
	}
	ln, err := net.Listen("tcp", m.cfg.HTTPSAddr)
	if err != nil {
		return fmt.Errorf("listen HTTPS %s: %w", m.cfg.HTTPSAddr, err)
	}
	tlsConfig := &tls.Config{
		GetCertificate: m.certs.GetCertificate,
		MinVersion:     tls.VersionTLS12,
	}
	tlsLn := tls.NewListener(ln, tlsConfig)
	m.httpsLn = tlsLn
	m.httpsAddr = ln.Addr().String()
	m.httpsSrv = &http.Server{
		Handler:           http.HandlerFunc(m.serveHTTP),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		if err := m.httpsSrv.Serve(tlsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.log.Error("HTTPS gateway stopped", "error", err)
		}
	}()
	m.log.Info("HTTPS gateway listening", "addr", m.httpsAddr)
	return nil
}

func (m *Manager) shutdownServers() {
	if m.httpSrv != nil {
		_ = m.httpSrv.Close()
	}
	if m.httpsSrv != nil {
		_ = m.httpsSrv.Close()
	}
}

func (m *Manager) serveHTTP(w http.ResponseWriter, r *http.Request) {
	host := normalizeHost(r.Host)
	m.mu.RLock()
	entry := m.routes[host]
	m.mu.RUnlock()
	if entry == nil {
		http.NotFound(w, r)
		return
	}
	if entry.rule.ForceHTTPS && entry.rule.EnableTLS && r.TLS == nil && (m.httpsSrv != nil || m.cfg == nil) {
		redirectHost := host
		if m.cfg != nil {
			if _, port, err := net.SplitHostPort(m.cfg.HTTPSAddr); err == nil && port != "" && port != "443" {
				redirectHost = net.JoinHostPort(host, port)
			}
		}
		target := "https://" + redirectHost + r.URL.RequestURI()
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	entry.handler.ServeHTTP(w, r)
}

// HTTPAddr returns the bound HTTP address (useful with :0 in tests).
func (m *Manager) HTTPAddr() string { return m.httpAddr }

// HTTPSAddr returns the bound HTTPS address (useful with :0 in tests).
func (m *Manager) HTTPSAddr() string { return m.httpsAddr }

func disabledAddr(addr string) bool {
	trimmed := strings.TrimSpace(addr)
	return trimmed == "" || strings.EqualFold(trimmed, "off")
}
