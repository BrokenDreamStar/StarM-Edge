package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/gateway"
)

func TestSetupFlow(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()

	status, env := doJSON(t, ts, http.MethodGet, "/api/v1/auth/status", "", nil)
	if status != http.StatusOK {
		t.Fatalf("status=%d", status)
	}
	var state struct {
		Initialized bool `json:"initialized"`
	}
	if err := json.Unmarshal(env.Data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Initialized {
		t.Fatal("fresh app reports initialized")
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": testAdminUsername,
		"password": testAdminPassword,
	})
	if status != http.StatusConflict {
		t.Fatalf("login before setup status=%d", status)
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"username": testAdminUsername,
		"password": "short",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("weak password status=%d", status)
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"username": "bad name!",
		"password": testAdminPassword,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid username status=%d", status)
	}

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"username": testAdminUsername,
		"password": testAdminPassword,
	})
	if status != http.StatusOK {
		t.Fatalf("setup status=%d message=%s", status, env.Message)
	}
	var payload struct {
		Token    string `json:"token"`
		Username string `json:"username"`
	}
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Token == "" || payload.Username != testAdminUsername {
		t.Fatalf("setup payload=%+v", payload)
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"username": "another",
		"password": testAdminPassword,
	})
	if status != http.StatusConflict {
		t.Fatalf("second setup status=%d", status)
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": testAdminUsername,
		"password": "admin123",
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("legacy password status=%d", status)
	}
}

func TestLoginLockout(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodPut, "/api/v1/settings/security", token, model.SecuritySettings{
		TokenTTLMinutes:  1440,
		AllowPublicAdmin: false,
		AllowedCIDRs:     []string{},
		LoginMaxAttempts: 3,
		LoginLockMinutes: 1,
	})
	if status != http.StatusOK {
		t.Fatalf("settings status=%d message=%s", status, env.Message)
	}

	for attempt := 0; attempt < 2; attempt++ {
		status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
			"username": testAdminUsername,
			"password": "wrong-password",
		})
		if status != http.StatusUnauthorized {
			t.Fatalf("attempt %d status=%d", attempt, status)
		}
	}
	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": testAdminUsername,
		"password": "wrong-password",
	})
	if status != http.StatusTooManyRequests {
		t.Fatalf("lockout status=%d", status)
	}
	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": testAdminUsername,
		"password": testAdminPassword,
	})
	if status != http.StatusTooManyRequests {
		t.Fatalf("correct password while locked status=%d", status)
	}
}

func TestLoginGuardExpiry(t *testing.T) {
	guard := newLoginGuard()
	now := time.Now()
	guard.now = func() time.Time { return now }

	if locked, _ := guard.Fail("203.0.113.7", 3, 1); locked {
		t.Fatal("locked after one failure")
	}
	guard.Fail("203.0.113.7", 3, 1)
	if locked, _ := guard.Fail("203.0.113.7", 3, 1); !locked {
		t.Fatal("not locked after three failures")
	}
	if retry := guard.Locked("203.0.113.7", 1); retry <= 0 {
		t.Fatal("expected lock")
	}
	now = now.Add(2 * time.Minute)
	if retry := guard.Locked("203.0.113.7", 1); retry != 0 {
		t.Fatalf("lock did not expire: %v", retry)
	}
}

func TestSessionRotationAndTTL(t *testing.T) {
	ts, server, cleanup := newTestAppWithServer(t)
	defer cleanup()
	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodPut, "/api/v1/settings/security", token, model.SecuritySettings{
		TokenTTLMinutes:  60,
		AllowPublicAdmin: false,
		AllowedCIDRs:     []string{},
		LoginMaxAttempts: 5,
		LoginLockMinutes: 15,
	})
	if status != http.StatusOK {
		t.Fatalf("settings status=%d message=%s", status, env.Message)
	}

	_, generation := server.auth.currentState()
	oldToken := signTestToken(t, server, testAdminUsername, generation, time.Now().Add(-2*time.Hour), time.Now().Add(22*time.Hour))
	status, _ = doJSON(t, ts, http.MethodGet, "/api/v1/auth/me", oldToken, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("token past dynamic TTL status=%d", status)
	}

	status, _ = doJSON(t, ts, http.MethodPut, "/api/v1/auth/username", token, map[string]string{
		"username":         "home-admin",
		"current_password": "wrong-password",
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("rename with wrong password status=%d", status)
	}

	status, env = doJSON(t, ts, http.MethodPut, "/api/v1/auth/username", token, map[string]string{
		"username":         "home-admin",
		"current_password": testAdminPassword,
	})
	if status != http.StatusOK {
		t.Fatalf("rename status=%d message=%s", status, env.Message)
	}
	var rotated struct {
		Token    string `json:"token"`
		Username string `json:"username"`
	}
	if err := json.Unmarshal(env.Data, &rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.Token == "" || rotated.Username != "home-admin" {
		t.Fatalf("rotated=%+v", rotated)
	}

	status, _ = doJSON(t, ts, http.MethodGet, "/api/v1/auth/me", token, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("old token after rename status=%d", status)
	}
	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/auth/me", rotated.Token, nil)
	if status != http.StatusOK || !strings.Contains(string(env.Data), "home-admin") {
		t.Fatalf("me status=%d body=%s", status, env.Data)
	}

	status, env = doJSON(t, ts, http.MethodPut, "/api/v1/auth/password", rotated.Token, map[string]string{
		"current_password": testAdminPassword,
		"new_password":     "a-new-password-123",
	})
	if status != http.StatusOK {
		t.Fatalf("password change status=%d message=%s", status, env.Message)
	}
	var passwordPayload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(env.Data, &passwordPayload); err != nil {
		t.Fatal(err)
	}
	status, _ = doJSON(t, ts, http.MethodGet, "/api/v1/auth/me", rotated.Token, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("token after password change status=%d", status)
	}
	status, _ = doJSON(t, ts, http.MethodGet, "/api/v1/auth/me", passwordPayload.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("rotated password token status=%d", status)
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/logout-all", passwordPayload.Token, nil)
	if status != http.StatusOK {
		t.Fatalf("logout-all status=%d", status)
	}
	status, _ = doJSON(t, ts, http.MethodGet, "/api/v1/auth/me", passwordPayload.Token, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("token after logout-all status=%d", status)
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "home-admin",
		"password": "a-new-password-123",
	})
	if status != http.StatusOK {
		t.Fatalf("login with new credentials status=%d", status)
	}
}

func TestWebSocketTicketAuth(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + u.Host

	ticketQueryURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/logs?token=" + url.QueryEscape(token)
	_, response, err := websocket.DefaultDialer.Dial(ticketQueryURL, nil)
	if err == nil {
		t.Fatal("token query unexpectedly accepted")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token query status=%v", response)
	}

	ticket := wsTicket(t, ts, token)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/logs?ticket=" + url.QueryEscape(ticket)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{origin}})
	if err != nil {
		t.Fatalf("same-origin ticket dial: %v", err)
	}
	conn.Close()

	_, response, err = websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatal("ticket was reusable")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused ticket status=%v", response)
	}

	ticket = wsTicket(t, ts, token)
	wsURL = "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/logs?ticket=" + url.QueryEscape(ticket)
	_, response, err = websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"http://evil.example"}})
	if err == nil {
		t.Fatal("cross-origin websocket accepted")
	}
	if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status=%v", response)
	}
}

// A gateway rule that reverse-proxies the console itself rewrites Host to the
// upstream address, so the console has to recover the browser-facing host from
// X-Forwarded-Host for the WebSocket origin check and the CSP.
func TestConsoleBehindOwnGateway(t *testing.T) {
	ts, events, server, cleanup := newTestAppFull(t)
	defer cleanup()
	token := login(t, ts)

	if err := server.db.Create(&model.GatewayHost{
		Enabled:   true,
		Domain:    "edge.test",
		RouteType: "reverse_proxy",
		Target:    ts.URL,
	}).Error; err != nil {
		t.Fatal(err)
	}
	gatewayCfg := *server.cfg
	gatewayCfg.HTTPAddr = "127.0.0.1:0"
	gw := gateway.NewManager(&gatewayCfg, server.db, events, server.log, server.certs)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := gw.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer gw.Shutdown(context.Background())

	_, port, err := net.SplitHostPort(gw.HTTPAddr())
	if err != nil {
		t.Fatal(err)
	}
	publicHost := "edge.test:" + port
	origin := "http://" + publicHost

	dial := func(origin string) (*websocket.Conn, *http.Response, error) {
		header := http.Header{"Host": []string{publicHost}, "Origin": []string{origin}}
		wsURL := "ws://" + gw.HTTPAddr() + "/api/v1/ws/logs?ticket=" + url.QueryEscape(wsTicket(t, ts, token))
		return websocket.DefaultDialer.Dial(wsURL, header)
	}
	conn, _, err := dial(origin)
	if err != nil {
		t.Fatalf("log stream through own gateway: %v", err)
	}
	var message struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&message); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if message.Type != "snapshot" {
		t.Fatalf("first message type=%q", message.Type)
	}

	_, response, err := dial("http://evil.example")
	if err == nil {
		t.Fatal("cross-origin websocket accepted behind gateway")
	}
	if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status=%v", response)
	}

	req, err := http.NewRequest(http.MethodGet, "http://"+gw.HTTPAddr()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = publicHost
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "wss://"+publicHost) {
		t.Fatalf("proxied console CSP lacks its public host: %s", csp)
	}
}

func signTestToken(t *testing.T, server *Server, username, generation string, issued, expires time.Time) string {
	t.Helper()
	claims := authClaims{
		Username:   username,
		Generation: generation,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   username,
			IssuedAt:  jwt.NewNumericDate(issued),
			NotBefore: jwt.NewNumericDate(issued),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(server.auth.secret)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestAdminCredentialRules(t *testing.T) {
	for _, name := range []string{"admin", "home-admin", "a.b_c", "starm-edge-admin12"} {
		if _, err := normalizeAdminUsername(name); err != nil {
			t.Fatalf("username %q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"ab", "this-username-is-too-long", "bad name", "-admin", "user@home", "用户名"} {
		if _, err := normalizeAdminUsername(name); err == nil {
			t.Fatalf("username %q accepted", name)
		}
	}
	for _, password := range []string{"123456", "admin123", "a-b_c.d!e"} {
		if err := validateAdminPassword(password); err != nil {
			t.Fatalf("password %q rejected: %v", password, err)
		}
	}
	for _, password := range []string{"short", "this-password-is-20", "pass word", "密码密码密码"} {
		if err := validateAdminPassword(password); err == nil {
			t.Fatalf("password %q accepted", password)
		}
	}
}
