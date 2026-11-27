package api

import (
	"sync"
	"time"
)

const (
	loginFailureWindow = 15 * time.Minute
	maxLoginGuardIPs   = 4096
)

type loginAttemptState struct {
	failures    int
	first       time.Time
	lockedUntil time.Time
}

// loginGuard tracks failed logins per source address. It deliberately avoids a
// global lock: otherwise an attacker could lock the single administrator out.
type loginGuard struct {
	mu       sync.Mutex
	attempts map[string]*loginAttemptState
	now      func() time.Time
}

func newLoginGuard() *loginGuard {
	return &loginGuard{
		attempts: make(map[string]*loginAttemptState),
		now:      time.Now,
	}
}

// Locked returns how long the address is still locked for.
func (g *loginGuard) Locked(ip string, lockMinutes int) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.now()
	state := g.attempts[ip]
	if state == nil {
		return 0
	}
	if state.lockedUntil.After(now) {
		return state.lockedUntil.Sub(now)
	}
	if !state.first.IsZero() && now.Sub(state.first) > loginFailureWindow {
		delete(g.attempts, ip)
	}
	return 0
}

// Fail records a failed attempt and reports whether the address is now locked.
func (g *loginGuard) Fail(ip string, maxAttempts, lockMinutes int) (bool, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.now()
	state := g.attempts[ip]
	switch {
	case state == nil:
		state = &loginAttemptState{first: now}
		g.attempts[ip] = state
	case now.Sub(state.first) > loginFailureWindow:
		state.failures = 0
		state.first = now
		state.lockedUntil = time.Time{}
	}

	if state.lockedUntil.After(now) {
		return true, state.lockedUntil.Sub(now)
	}
	state.failures++
	if state.failures >= maxAttempts {
		state.lockedUntil = now.Add(time.Duration(lockMinutes) * time.Minute)
		g.cleanup(now)
		return true, time.Duration(lockMinutes) * time.Minute
	}
	return false, 0
}

// Reset clears an address after a successful login.
func (g *loginGuard) Reset(ip string) {
	g.mu.Lock()
	delete(g.attempts, ip)
	g.mu.Unlock()
}

func (g *loginGuard) cleanup(now time.Time) {
	if len(g.attempts) <= maxLoginGuardIPs {
		return
	}
	for ip, state := range g.attempts {
		if !state.lockedUntil.After(now) && now.Sub(state.first) > loginFailureWindow {
			delete(g.attempts, ip)
		}
	}
}
