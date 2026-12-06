package api

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v5"
)

// sameOrigin accepts browser WebSocket handshakes only from the page's own
// origin, i.e. the host the browser used (see requestHost). Development through
// the Vite proxy is allowed when the direct peer is loopback, because the proxy
// rewrites the Host header.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	if strings.EqualFold(parsed.Host, requestHost(r)) {
		return true
	}
	peerHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peerHost = r.RemoteAddr
	}
	ip := net.ParseIP(peerHost)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	switch parsed.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func (s *Server) wsSessionValid(c *echo.Context) bool {
	claims, ok := c.Get(wsClaimsContextKey).(wsTicketClaims)
	if !ok {
		return false
	}
	return s.auth.SessionValid(claims.Generation, claims.Expires)
}

func closeExpiredSession(conn *websocket.Conn) {
	_ = conn.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "session expired"),
		time.Now().Add(5*time.Second),
	)
}
