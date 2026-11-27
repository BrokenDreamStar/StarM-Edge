package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
)

const udpIdleTimeout = 60 * time.Second

// StreamManager keeps the active TCP/UDP listeners in sync with the database.
type StreamManager struct {
	cfg    *config.Config
	db     *gorm.DB
	events *bus.EventBus
	log    *slog.Logger

	ctx       context.Context
	cancel    context.CancelFunc
	reloadMu  sync.Mutex
	mu        sync.Mutex
	active    map[uint]*runningStream
	subCancel func()
}

func NewStreamManager(cfg *config.Config, db *gorm.DB, events *bus.EventBus, log *slog.Logger) *StreamManager {
	return &StreamManager{
		cfg:    cfg,
		db:     db,
		events: events,
		log:    log,
		active: make(map[uint]*runningStream),
	}
}

func (m *StreamManager) Start(ctx context.Context) error {
	m.ctx, m.cancel = context.WithCancel(ctx)
	if err := m.Reload(m.ctx); err != nil {
		m.log.Error("initial stream reload", "error", err)
	}
	ch, cancel := m.events.Subscribe(bus.TopicStreamReload, 8)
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
					m.log.Error("reload stream forwards", "error", err)
				}
			}
		}
	}()
	return nil
}

func (m *StreamManager) Shutdown() {
	if m.subCancel != nil {
		m.subCancel()
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Lock()
	streams := make([]*runningStream, 0, len(m.active))
	for _, stream := range m.active {
		streams = append(streams, stream)
	}
	m.active = make(map[uint]*runningStream)
	m.mu.Unlock()
	for _, stream := range streams {
		stream.stop()
	}
}

func (m *StreamManager) Reload(ctx context.Context) error {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	var rows []model.StreamForward
	if err := m.db.WithContext(ctx).Where("enabled = ?", true).Order("id asc").Find(&rows).Error; err != nil {
		return fmt.Errorf("load streams: %w", err)
	}
	desired := make(map[uint]model.StreamForward, len(rows))
	for _, row := range rows {
		desired[row.ID] = row
	}

	var stale []*runningStream
	m.mu.Lock()
	for id, stream := range m.active {
		row, ok := desired[id]
		if !ok || stream.key != streamKey(row) {
			stale = append(stale, stream)
			delete(m.active, id)
		}
	}
	m.mu.Unlock()
	for _, stream := range stale {
		stream.stop()
	}

	var failures []error
	for id, row := range desired {
		m.mu.Lock()
		_, running := m.active[id]
		m.mu.Unlock()
		if running {
			continue
		}
		stream, err := m.startStream(m.ctx, row)
		if err != nil {
			failures = append(failures, fmt.Errorf("stream %d: %w", id, err))
			continue
		}
		m.mu.Lock()
		m.active[id] = stream
		m.mu.Unlock()
	}
	return errors.Join(failures...)
}

func (m *StreamManager) startStream(ctx context.Context, rule model.StreamForward) (*runningStream, error) {
	if err := validateStream(rule); err != nil {
		return nil, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream := &runningStream{
		rule:   rule,
		key:    streamKey(rule),
		cancel: cancel,
		conns:  make(map[io.Closer]struct{}),
	}
	if rule.Protocol == "tcp" || rule.Protocol == "both" {
		if err := stream.startTCP(streamCtx); err != nil {
			stream.stop()
			return nil, err
		}
	}
	if rule.Protocol == "udp" || rule.Protocol == "both" {
		if err := stream.startUDP(streamCtx); err != nil {
			stream.stop()
			return nil, err
		}
	}
	m.log.Info("stream forward started", "id", rule.ID, "protocol", rule.Protocol, "port", rule.ListenPort, "target", rule.TargetAddr)
	return stream, nil
}

func validateStream(rule model.StreamForward) error {
	if rule.ListenPort < 1 || rule.ListenPort > 65535 {
		return fmt.Errorf("invalid listen port %d", rule.ListenPort)
	}
	if rule.TargetAddr == "" {
		return errors.New("target address is required")
	}
	switch rule.Protocol {
	case "tcp", "udp", "both":
	default:
		return fmt.Errorf("invalid protocol %q", rule.Protocol)
	}
	if _, _, err := net.SplitHostPort(rule.TargetAddr); err != nil {
		return fmt.Errorf("invalid target address %q: %w", rule.TargetAddr, err)
	}
	return nil
}

func streamKey(rule model.StreamForward) string {
	return fmt.Sprintf("%s|%d|%s", rule.Protocol, rule.ListenPort, rule.TargetAddr)
}

type runningStream struct {
	rule   model.StreamForward
	key    string
	cancel context.CancelFunc

	mu    sync.Mutex
	conns map[io.Closer]struct{}
	wg    sync.WaitGroup

	tcpLn net.Listener
	udpPC net.PacketConn

	sessionsMu sync.Mutex
	sessions   map[string]*udpSession
}

func (s *runningStream) startTCP(ctx context.Context) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", s.rule.ListenPort))
	if err != nil {
		return fmt.Errorf("listen TCP :%d: %w", s.rule.ListenPort, err)
	}
	s.tcpLn = ln
	s.track(ln)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				return
			}
			s.track(conn)
			go s.handleTCP(ctx, conn)
		}
	}()
	return nil
}

func (s *runningStream) handleTCP(ctx context.Context, client net.Conn) {
	defer func() {
		_ = client.Close()
		s.untrack(client)
	}()
	dialer := net.Dialer{Timeout: 10 * time.Second}
	upstream, err := dialer.DialContext(ctx, "tcp", s.rule.TargetAddr)
	if err != nil {
		return
	}
	defer func() {
		_ = upstream.Close()
		s.untrack(upstream)
	}()
	s.track(upstream)

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, client)
		closeWrite(upstream)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstream)
		closeWrite(client)
		done <- struct{}{}
	}()
	<-done
	_ = client.Close()
	_ = upstream.Close()
	<-done
}

func (s *runningStream) startUDP(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", fmt.Sprintf(":%d", s.rule.ListenPort))
	if err != nil {
		return fmt.Errorf("listen UDP :%d: %w", s.rule.ListenPort, err)
	}
	s.udpPC = pc
	s.sessions = make(map[string]*udpSession)
	s.track(pc)
	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		buf := make([]byte, 65535)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				return
			}
			s.handleUDP(ctx, pc, addr, buf[:n])
		}
	}()
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.cleanupUDP()
			}
		}
	}()
	return nil
}

func (s *runningStream) handleUDP(ctx context.Context, pc net.PacketConn, clientAddr net.Addr, payload []byte) {
	key := clientAddr.String()
	s.sessionsMu.Lock()
	session := s.sessions[key]
	if session == nil {
		raddr, err := net.ResolveUDPAddr("udp", s.rule.TargetAddr)
		if err != nil {
			s.sessionsMu.Unlock()
			return
		}
		conn, err := net.DialUDP("udp", nil, raddr)
		if err != nil {
			s.sessionsMu.Unlock()
			return
		}
		session = &udpSession{conn: conn, clientAddr: clientAddr}
		s.sessions[key] = session
		s.track(conn)
		s.sessionsMu.Unlock()
		go s.readUDP(ctx, pc, key, session)
	} else {
		s.sessionsMu.Unlock()
	}
	session.last.Store(time.Now().Unix())
	if _, err := session.conn.Write(payload); err != nil {
		s.closeUDPSession(key)
	}
}

func (s *runningStream) readUDP(ctx context.Context, pc net.PacketConn, key string, session *udpSession) {
	defer s.closeUDPSession(key)
	buf := make([]byte, 65535)
	for {
		n, err := session.conn.Read(buf)
		if err != nil {
			return
		}
		if _, err := pc.WriteTo(buf[:n], session.clientAddr); err != nil {
			return
		}
	}
}

func (s *runningStream) closeUDPSession(key string) {
	s.sessionsMu.Lock()
	session := s.sessions[key]
	if session != nil {
		delete(s.sessions, key)
	}
	s.sessionsMu.Unlock()
	if session != nil {
		_ = session.conn.Close()
		s.untrack(session.conn)
	}
}

func (s *runningStream) cleanupUDP() {
	cutoff := time.Now().Add(-udpIdleTimeout).Unix()
	s.sessionsMu.Lock()
	stale := make([]*udpSession, 0)
	for key, session := range s.sessions {
		if session.last.Load() < cutoff {
			stale = append(stale, session)
			delete(s.sessions, key)
		}
	}
	s.sessionsMu.Unlock()
	for _, session := range stale {
		_ = session.conn.Close()
		s.untrack(session.conn)
	}
}

type udpSession struct {
	conn       *net.UDPConn
	clientAddr net.Addr
	last       atomic.Int64
}

func (s *runningStream) track(closer io.Closer) {
	s.mu.Lock()
	s.conns[closer] = struct{}{}
	s.mu.Unlock()
}

func (s *runningStream) untrack(closer io.Closer) {
	s.mu.Lock()
	delete(s.conns, closer)
	s.mu.Unlock()
}

func (s *runningStream) stop() {
	s.cancel()
	if s.tcpLn != nil {
		_ = s.tcpLn.Close()
	}
	if s.udpPC != nil {
		_ = s.udpPC.Close()
	}
	s.mu.Lock()
	for closer := range s.conns {
		_ = closer.Close()
	}
	s.conns = make(map[io.Closer]struct{})
	s.mu.Unlock()
	s.wg.Wait()
}

func closeWrite(conn net.Conn) {
	type closeWriter interface {
		CloseWrite() error
	}
	if cw, ok := conn.(closeWriter); ok {
		_ = cw.CloseWrite()
	}
}
