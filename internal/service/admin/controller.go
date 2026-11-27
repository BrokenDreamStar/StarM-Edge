// Package admin owns the management console HTTP listener. The listener can be
// rebound to a new port at runtime so access settings take effect immediately
// without terminating the process or dropping established connections.
package admin

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

// State is the current management console listener state exposed to the API.
type State struct {
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	Address string `json:"address"`
	TLS     bool   `json:"tls"`
}

// Controller supervises the management console listener.
type Controller struct {
	mu       sync.Mutex
	log      *slog.Logger
	db       *gorm.DB
	server   *http.Server
	listener net.Listener

	host    string
	port    int
	address string
	enabled bool
	started bool
	tls     bool

	errCh chan error
}

// New resolves the listen address from the startup configuration and the
// persisted setting. The saved port wins over the port embedded in
// --admin-addr so console changes survive restarts; the configured host part
// still decides which interface is bound. A value of "off" disables the
// console entirely.
func New(cfg *config.Config, db *gorm.DB, handler http.Handler, log *slog.Logger) (*Controller, error) {
	controller := &Controller{
		log:   log,
		db:    db,
		errCh: make(chan error, 1),
	}

	rawAddr := strings.TrimSpace(cfg.AdminAddr)
	if rawAddr == "" || strings.EqualFold(rawAddr, "off") {
		return controller, nil
	}

	host, port, err := splitListenAddress(rawAddr)
	if err != nil {
		return nil, err
	}

	if saved, ok, err := model.LoadAdminListenPort(db); err != nil {
		return nil, fmt.Errorf("读取管理端端口设置失败：%w", err)
	} else if ok && saved != port {
		log.Info("admin listen port loaded from settings", "configured", port, "saved", saved)
		port = saved
	}

	controller.host = host
	controller.port = port
	controller.address = net.JoinHostPort(host, strconv.Itoa(port))
	controller.enabled = true

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	if cfg.AdminTLSCert != "" {
		certificate, err := tls.LoadX509KeyPair(cfg.AdminTLSCert, cfg.AdminTLSKey)
		if err != nil {
			return nil, fmt.Errorf("加载管理控制台证书失败：%w", err)
		}
		controller.tls = true
		server.TLSConfig = &tls.Config{Certificates: []tls.Certificate{certificate}}
	}
	controller.server = server
	return controller, nil
}

// Start binds the configured port and begins serving in the background.
func (c *Controller) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.enabled {
		c.log.Info("admin console disabled", "addr", "off")
		return nil
	}
	if c.started {
		return nil
	}

	listener, err := net.Listen("tcp", c.address)
	if err != nil {
		return fmt.Errorf("管理控制台无法监听 %s：%w", c.address, err)
	}
	c.listener = listener
	c.started = true
	c.serveLocked(listener)
	return nil
}

// State returns a snapshot of the current listener configuration.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked()
}

// ChangePort validates, binds and persists a new listen port, then swaps the
// listener. The new port must be bound before the old listener is closed so a
// failed bind never makes the console unreachable.
func (c *Controller) ChangePort(port int) (State, error) {
	if err := model.ValidateAdminListenPort(port); err != nil {
		return State{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.enabled {
		return State{}, errors.New("管理控制台已禁用，无法修改端口")
	}
	if !c.started {
		return State{}, errors.New("管理控制台尚未启动，无法修改端口")
	}

	current := c.stateLocked()
	if port == c.port {
		if err := model.SaveAdminListenPort(c.db, port); err != nil {
			c.log.Error("save admin listen port", "error", err)
			return State{}, errors.New("保存端口设置失败")
		}
		return current, nil
	}

	address := net.JoinHostPort(c.host, strconv.Itoa(port))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		c.log.Warn("admin listen port unavailable", "addr", address, "error", err)
		return State{}, fmt.Errorf("端口 %d 无法监听，可能已被其他程序占用", port)
	}

	if err := model.SaveAdminListenPort(c.db, port); err != nil {
		_ = listener.Close()
		c.log.Error("save admin listen port", "error", err)
		return State{}, errors.New("保存端口设置失败")
	}

	previous := c.listener
	previousAddress := c.address
	c.listener = listener
	c.port = port
	c.address = address
	c.serveLocked(listener)
	if previous != nil {
		_ = previous.Close()
	}

	c.log.Warn("admin listen port changed", "old", previousAddress, "new", address)
	return c.stateLocked(), nil
}

// Errors reports unexpected serve failures until the controller is shut down.
func (c *Controller) Errors() <-chan error { return c.errCh }

// Shutdown gracefully stops the listener and all active connections.
func (c *Controller) Shutdown(ctx context.Context) error {
	c.mu.Lock()
	c.started = false
	listener := c.listener
	c.listener = nil
	server := c.server
	c.mu.Unlock()

	if listener != nil {
		_ = listener.Close()
	}
	if server == nil {
		return nil
	}
	if err := server.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (c *Controller) serveLocked(listener net.Listener) {
	go func() {
		var err error
		if c.tls {
			err = c.server.ServeTLS(listener, "", "")
		} else {
			err = c.server.Serve(listener)
		}
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return
		}

		c.mu.Lock()
		current := c.started && c.listener == listener
		c.mu.Unlock()
		if !current && (errors.Is(err, net.ErrClosed) || strings.Contains(err.Error(), "use of closed network connection")) {
			return
		}
		c.report(fmt.Errorf("管理控制台监听失败：%w", err))
	}()

	if c.tls {
		c.log.Info("admin console listening (TLS)", "addr", c.address)
	} else {
		c.log.Info("admin console listening", "addr", c.address)
	}
}

func (c *Controller) stateLocked() State {
	return State{
		Enabled: c.started,
		Port:    c.port,
		Address: c.address,
		TLS:     c.tls,
	}
}

func (c *Controller) report(err error) {
	select {
	case c.errCh <- err:
	default:
	}
}

func splitListenAddress(raw string) (string, int, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" || strings.EqualFold(addr, "off") {
		return "", 0, errors.New("管理控制台未启用")
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		// 允许 --admin-addr 28080 这种只写端口的简写。
		if _, convErr := strconv.Atoi(addr); convErr == nil {
			addr = ":" + addr
		} else {
			return "", 0, fmt.Errorf("无效的管理端监听地址 %q：请使用 host:port 或 off", raw)
		}
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, fmt.Errorf("无效的管理端监听地址 %q：请使用 host:port 或 off", raw)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || model.ValidateAdminListenPort(port) != nil {
		return "", 0, fmt.Errorf("无效的管理端监听端口 %q", portText)
	}
	return host, port, nil
}
