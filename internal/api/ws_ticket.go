package api

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"
)

const (
	wsTicketTTL         = 30 * time.Second
	maxPendingWSTickets = 1024
)

type wsTicketClaims struct {
	Username   string
	Generation string
	Expires    time.Time
}

// wsTicketStore issues short-lived one-time tickets so long-lived bearer tokens
// never appear in WebSocket query strings.
type wsTicketStore struct {
	mu      sync.Mutex
	tickets map[string]wsTicketClaims
	now     func() time.Time
}

func newWSTicketStore() *wsTicketStore {
	return &wsTicketStore{
		tickets: make(map[string]wsTicketClaims),
		now:     time.Now,
	}
}

func (s *wsTicketStore) Issue(username, generation string, sessionExpiry time.Time) (string, time.Duration, error) {
	now := s.now()
	expires := now.Add(wsTicketTTL)
	if sessionExpiry.Before(expires) {
		expires = sessionExpiry
	}
	if !expires.After(now) {
		return "", 0, fmt.Errorf("会话已过期")
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", 0, fmt.Errorf("生成实时连接票据失败：%w", err)
	}
	ticket := base64.RawURLEncoding.EncodeToString(buf)

	s.mu.Lock()
	s.tickets[ticket] = wsTicketClaims{Username: username, Generation: generation, Expires: expires}
	s.cleanupLocked(now)
	s.mu.Unlock()

	return ticket, expires.Sub(now), nil
}

func (s *wsTicketStore) Consume(ticket string) (wsTicketClaims, bool) {
	if ticket == "" {
		return wsTicketClaims{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	claims, ok := s.tickets[ticket]
	if !ok {
		return wsTicketClaims{}, false
	}
	delete(s.tickets, ticket)
	if !claims.Expires.After(s.now()) {
		return wsTicketClaims{}, false
	}
	return claims, true
}

func (s *wsTicketStore) cleanupLocked(now time.Time) {
	if len(s.tickets) <= maxPendingWSTickets {
		return
	}
	for ticket, claims := range s.tickets {
		if !claims.Expires.After(now) {
			delete(s.tickets, ticket)
		}
	}
}
