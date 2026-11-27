package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

func TestSecuritySettingsAndAccessGuard(t *testing.T) {
	ts, server, cleanup := newTestAppWithServer(t)
	defer cleanup()
	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodGet, "/api/v1/settings/security", token, nil)
	if status != http.StatusOK {
		t.Fatalf("get settings status=%d message=%s", status, env.Message)
	}
	var settings securitySettingsResponse
	if err := json.Unmarshal(env.Data, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.AllowPublicAdmin || settings.CurrentIP != "127.0.0.1" || !settings.CurrentIPAllowed {
		t.Fatalf("unexpected settings: %+v", settings)
	}
	if settings.TokenTTLMinutes != model.DefaultTokenTTLMinutes {
		t.Fatalf("ttl=%d", settings.TokenTTLMinutes)
	}
	if settings.AllowedCIDRs == nil {
		t.Fatal("allowed_cidrs must serialize as an empty array")
	}

	invalid := []model.SecuritySettings{
		{TokenTTLMinutes: 90, AllowPublicAdmin: false, AllowedCIDRs: []string{}, LoginMaxAttempts: 5, LoginLockMinutes: 15},
		{TokenTTLMinutes: 1440, AllowPublicAdmin: false, AllowedCIDRs: []string{"0.0.0.0/0"}, LoginMaxAttempts: 5, LoginLockMinutes: 15},
		{TokenTTLMinutes: 1440, AllowPublicAdmin: false, AllowedCIDRs: []string{"bad-cidr"}, LoginMaxAttempts: 5, LoginLockMinutes: 15},
		{TokenTTLMinutes: 1440, AllowPublicAdmin: false, AllowedCIDRs: []string{}, LoginMaxAttempts: 2, LoginLockMinutes: 15},
	}
	for _, payload := range invalid {
		status, _ = doJSON(t, ts, http.MethodPut, "/api/v1/settings/security", token, payload)
		if status != http.StatusBadRequest {
			t.Fatalf("invalid settings accepted: %+v status=%d", payload, status)
		}
	}

	publicRequest := func(method, path, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remote
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, req)
		return recorder
	}

	blockedAPI := publicRequest(http.MethodGet, "/api/v1/health", "203.0.113.9:1234")
	if blockedAPI.Code != http.StatusForbidden {
		t.Fatalf("public API status=%d", blockedAPI.Code)
	}
	if !strings.Contains(blockedAPI.Body.String(), "仅允许内网访问") {
		t.Fatalf("unexpected API body: %s", blockedAPI.Body.String())
	}
	blockedPage := publicRequest(http.MethodGet, "/", "203.0.113.9:1234")
	if blockedPage.Code != http.StatusForbidden || !strings.HasPrefix(blockedPage.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("public page status=%d type=%q", blockedPage.Code, blockedPage.Header().Get("Content-Type"))
	}
	if !strings.Contains(blockedPage.Body.String(), "仅允许内网访问") {
		t.Fatalf("blocked page body: %s", blockedPage.Body.String())
	}

	status, env = doJSON(t, ts, http.MethodPut, "/api/v1/settings/security", token, model.SecuritySettings{
		TokenTTLMinutes:  720,
		AllowPublicAdmin: false,
		AllowedCIDRs:     []string{"203.0.113.9"},
		LoginMaxAttempts: 5,
		LoginLockMinutes: 15,
	})
	if status != http.StatusOK {
		t.Fatalf("cidr settings status=%d message=%s", status, env.Message)
	}
	if allowed := publicRequest(http.MethodGet, "/api/v1/health", "203.0.113.9:1234"); allowed.Code != http.StatusOK {
		t.Fatalf("allowed CIDR status=%d", allowed.Code)
	}
	if stillBlocked := publicRequest(http.MethodGet, "/api/v1/health", "203.0.113.10:1234"); stillBlocked.Code != http.StatusForbidden {
		t.Fatalf("other public address status=%d", stillBlocked.Code)
	}

	status, env = doJSON(t, ts, http.MethodPut, "/api/v1/settings/security", token, model.SecuritySettings{
		TokenTTLMinutes:  720,
		AllowPublicAdmin: true,
		AllowedCIDRs:     []string{},
		LoginMaxAttempts: 5,
		LoginLockMinutes: 15,
	})
	if status != http.StatusOK {
		t.Fatalf("public settings status=%d message=%s", status, env.Message)
	}
	if allowed := publicRequest(http.MethodGet, "/api/v1/health", "198.51.100.7:1234"); allowed.Code != http.StatusOK {
		t.Fatalf("public access status=%d", allowed.Code)
	}
}

func TestSecurityHeadersAndNoCORS(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("permissive CORS header: %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Fatalf("%s=%q", header, got)
		}
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, part := range []string{"script-src 'self'", "frame-ancestors 'none'", "object-src 'none'"} {
		if !strings.Contains(csp, part) {
			t.Fatalf("CSP missing %q: %s", part, csp)
		}
	}
	if strings.Contains(csp, "unsafe-eval") {
		t.Fatalf("CSP allows eval: %s", csp)
	}

	apiResp, err := http.Get(ts.URL + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	defer apiResp.Body.Close()
	if got := apiResp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("api cache-control=%q", got)
	}
}
