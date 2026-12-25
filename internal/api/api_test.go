package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/logger"
	certmanager "github.com/BrokenDreamStar/StarM-Edge/internal/service/cert"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/ddns"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/tunnel"
	"github.com/BrokenDreamStar/StarM-Edge/internal/sysinfo"
	"github.com/BrokenDreamStar/StarM-Edge/internal/updater"
)

func newTestApp(t *testing.T) (*httptest.Server, func()) {
	t.Helper()
	ts, _, _, cleanup := newTestAppFull(t)
	return ts, cleanup
}

func newTestAppWithBus(t *testing.T) (*httptest.Server, *bus.EventBus, func()) {
	t.Helper()
	ts, events, _, cleanup := newTestAppFull(t)
	return ts, events, cleanup
}

func newTestAppWithServer(t *testing.T) (*httptest.Server, *Server, func()) {
	t.Helper()
	ts, _, server, cleanup := newTestAppFull(t)
	return ts, server, cleanup
}

func newTestAppFull(t *testing.T) (*httptest.Server, *bus.EventBus, *Server, func()) {
	t.Helper()
	cfg := &config.Config{
		DataDir:       t.TempDir(),
		AdminAddr:     "off",
		HTTPAddr:      "off",
		HTTPSAddr:     "off",
		ACMEDirectory: "https://example.invalid/directory",
		RingSize:      20,
	}
	db, err := model.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	master := bytes.Repeat([]byte{7}, 32)
	key, err := cryptoutil.DeriveKey(master, "test")
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := cryptoutil.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	jwtSecret, err := cryptoutil.DeriveKey(master, "jwt")
	if err != nil {
		t.Fatal(err)
	}
	events := bus.New()
	buffer := logger.NewBuffer(20)
	log := slog.New(logger.NewHandler(slog.NewTextHandler(io.Discard, nil), buffer))
	certStore, err := certmanager.NewStore(cfg.CertDir())
	if err != nil {
		t.Fatal(err)
	}
	certs, err := certmanager.NewManager(cfg, db, events, log, cipher, certStore)
	if err != nil {
		t.Fatal(err)
	}
	sysCtx, stopSysInfo := context.WithCancel(context.Background())
	sysInfo := sysinfo.Start(sysCtx, time.Minute, cfg.DataDir)
	server := NewServer(cfg, db, events, log, buffer, cipher, certs,
		ddns.NewManager(cfg, db, events, log, cipher),
		tunnel.NewManager(cfg, db, events, log, cipher), sysInfo,
		updater.NewWithOptions(log, updater.Options{
			Executable: filepath.Join(t.TempDir(), "go-build", "api.test"),
		}), jwtSecret)

	ts := httptest.NewServer(server.Handler())
	cleanup := func() {
		stopSysInfo()
		ts.Close()
		events.Close()
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	}
	return ts, events, server, cleanup
}

const (
	testAdminUsername = "admin"
	testAdminPassword = "admin123456"
)

// ensureSetup completes the first-run wizard once per test server.
func ensureSetup(t *testing.T, ts *httptest.Server) {
	t.Helper()
	status, envelope := doJSON(t, ts, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"username": testAdminUsername,
		"password": testAdminPassword,
	})
	if status != http.StatusOK && status != http.StatusConflict {
		t.Fatalf("setup status=%d message=%s", status, envelope.Message)
	}
}

func login(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	ensureSetup(t, ts)
	status, envelope := doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": testAdminUsername,
		"password": testAdminPassword,
	})
	if status != http.StatusOK {
		t.Fatalf("login status=%d message=%s", status, envelope.Message)
	}
	var result struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(envelope.Data, &result); err != nil {
		t.Fatal(err)
	}
	return result.Token
}

func wsTicket(t *testing.T, ts *httptest.Server, token string) string {
	t.Helper()
	status, envelope := doJSON(t, ts, http.MethodPost, "/api/v1/auth/ws-ticket", token, nil)
	if status != http.StatusOK {
		t.Fatalf("ws ticket status=%d message=%s", status, envelope.Message)
	}
	var result struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(envelope.Data, &result); err != nil {
		t.Fatal(err)
	}
	return result.Ticket
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func doJSON(t *testing.T, ts *httptest.Server, method, path, token string, payload any) (int, envelope) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, ts.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var env envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp.StatusCode, env
}

func TestAuthAndDashboard(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()

	status, _ := doJSON(t, ts, http.MethodGet, "/api/v1/dashboard/stats", "", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d", status)
	}
	ensureSetup(t, ts)
	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": testAdminUsername, "password": "wrong",
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("wrong password status=%d", status)
	}

	token := login(t, ts)
	status, env := doJSON(t, ts, http.MethodGet, "/api/v1/dashboard/stats", token, nil)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("stats status=%d env=%+v", status, env)
	}
	var stats map[string]any
	if err := json.Unmarshal(env.Data, &stats); err != nil {
		t.Fatal(err)
	}
	if stats["hosts"].(float64) != 0 {
		t.Fatalf("hosts=%v", stats["hosts"])
	}
}

func TestSystemInfo(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()

	status, _ := doJSON(t, ts, http.MethodGet, "/api/v1/system/info", "", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d", status)
	}

	token := login(t, ts)
	status, env := doJSON(t, ts, http.MethodGet, "/api/v1/system/info", token, nil)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("system info status=%d env=%+v", status, env)
	}
	var info struct {
		Version string `json:"version"`
		Host    struct {
			Hostname string `json:"hostname"`
			Cores    int    `json:"cores"`
			Platform string `json:"platform"`
		} `json:"host"`
		Metrics struct {
			MemTotal  uint64 `json:"mem_total"`
			DiskTotal uint64 `json:"disk_total"`
		} `json:"metrics"`
		Process struct {
			PID       int    `json:"pid"`
			GoVersion string `json:"go_version"`
		} `json:"process"`
	}
	if err := json.Unmarshal(env.Data, &info); err != nil {
		t.Fatal(err)
	}
	if info.Version == "" || info.Process.GoVersion == "" || info.Process.PID == 0 {
		t.Fatalf("unexpected process info: %+v", info)
	}
	if info.Host.Cores < 1 {
		t.Fatalf("cores=%d", info.Host.Cores)
	}
	if info.Metrics.MemTotal == 0 {
		t.Fatalf("mem total=0")
	}
	if info.Metrics.DiskTotal == 0 {
		t.Fatalf("disk total=0")
	}
}

func TestProviderMaskingAndHostFlags(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/providers", token, map[string]any{
		"name":   "CF",
		"vendor": "cloudflare",
		"credentials": map[string]string{
			"api_token": "super-secret-token",
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("provider status=%d message=%s", status, env.Message)
	}
	var provider struct {
		ID          uint              `json:"id"`
		Credentials map[string]string `json:"credentials"`
	}
	if err := json.Unmarshal(env.Data, &provider); err != nil {
		t.Fatal(err)
	}
	if provider.Credentials["api_token"] != "********" {
		t.Fatalf("credentials not masked: %#v", provider.Credentials)
	}

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/gateway/hosts", token, map[string]any{
		"enabled":         false,
		"domain":          "flags.example.com",
		"route_type":      "static_site",
		"target":          t.TempDir(),
		"static_spa":      false,
		"compress_gzip":   false,
		"enable_tls":      false,
		"force_https":     false,
		"skip_tls_verify": false,
	})
	if status != http.StatusCreated {
		t.Fatalf("host status=%d message=%s", status, env.Message)
	}
	var host map[string]any
	if err := json.Unmarshal(env.Data, &host); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"enabled", "compress_gzip", "enable_tls", "force_https", "skip_tls_verify"} {
		if host[key] != false {
			t.Fatalf("%s = %v, want false", key, host[key])
		}
	}

	status, _ = doJSON(t, ts, http.MethodDelete, "/api/v1/providers/"+itoa(provider.ID), token, nil)
	if status != http.StatusOK {
		t.Fatalf("provider delete status=%d", status)
	}
}

func TestDdnsAcceptsWildcardDomain(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/providers", token, map[string]any{
		"name":   "CF",
		"vendor": "cloudflare",
		"credentials": map[string]string{
			"api_token": "token",
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("provider status=%d message=%s", status, env.Message)
	}
	var provider struct {
		ID uint `json:"id"`
	}
	if err := json.Unmarshal(env.Data, &provider); err != nil {
		t.Fatal(err)
	}

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/ddns", token, map[string]any{
		"name":        "wildcard",
		"enabled":     false,
		"provider_id": provider.ID,
		"domain":      "*.example.com",
		"ip_version":  "ipv6",
		"ip_source":   "interface",
		"source_val":  "en0",
	})
	if status != http.StatusCreated {
		t.Fatalf("ddns status=%d message=%s", status, env.Message)
	}
	var task struct {
		Domain string `json:"domain"`
	}
	if err := json.Unmarshal(env.Data, &task); err != nil {
		t.Fatal(err)
	}
	if task.Domain != "*.example.com" {
		t.Fatalf("domain = %q, want *.example.com", task.Domain)
	}
}

func TestCertificateUploadAndListing(t *testing.T) {
	ts, server, cleanup := newTestAppWithServer(t)
	defer cleanup()
	token := login(t, ts)
	certPEM, keyPEM := testPEM(t, "manual.example.com")

	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/certs", token, map[string]any{
		"domains":     "manual.example.com",
		"source_type": "manual",
		"cert_pem":    certPEM,
		"key_pem":     keyPEM,
	})
	if status != http.StatusCreated {
		t.Fatalf("cert status=%d message=%s", status, env.Message)
	}
	var cert map[string]any
	if err := json.Unmarshal(env.Data, &cert); err != nil {
		t.Fatal(err)
	}
	if cert["has_key"] != true {
		t.Fatal("has_key should be true")
	}
	if cert["cert_pem"] != strings.TrimSpace(certPEM) {
		t.Fatal("cert_pem should be returned")
	}
	if _, exposed := cert["key_pem"]; exposed {
		t.Fatal("private key leaked in response")
	}

	id := uint(cert["id"].(float64))
	dir := filepath.Join(server.cfg.CertDir(), strconv.FormatUint(uint64(id), 10))
	for _, name := range []string{"cert.pem", "key.pem"} {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("certificate file %s: %v", path, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s permissions = %v, want 0600", path, info.Mode().Perm())
		}
	}

	var columns []struct {
		Name string `gorm:"column:name"`
	}
	if err := server.db.Raw("PRAGMA table_info(certificates)").Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	for _, column := range columns {
		if column.Name == "cert_pem" || column.Name == "key_pem" {
			t.Fatalf("certificate material column %q still exists", column.Name)
		}
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/certs", token, nil)
	if status != http.StatusOK || !strings.Contains(string(env.Data), "manual.example.com") {
		t.Fatalf("cert list status=%d body=%s", status, env.Data)
	}
	if !strings.Contains(string(env.Data), "BEGIN CERTIFICATE") {
		t.Fatalf("cert list should include the certificate chain: %s", env.Data)
	}

	status, env = doJSON(t, ts, http.MethodDelete, "/api/v1/certs/"+strconv.FormatUint(uint64(id), 10), token, nil)
	if status != http.StatusOK {
		t.Fatalf("delete status=%d message=%s", status, env.Message)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("certificate files should be removed, stat error = %v", err)
	}
}

func TestTunnelValidationAndFrontendFallback(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/tunnels", token, map[string]any{
		"name":        "frp",
		"enabled":     false,
		"tunnel_type": "frp",
		"server_cfg":  map[string]any{"server_addr": "frp.example.com", "server_port": 7000},
		"proxies_cfg": []map[string]any{
			{
				"name":       "nas-tcp",
				"type":       "tcp",
				"localIP":    "192.168.1.50",
				"localPort":  5000,
				"remotePort": 15000,
			},
			{
				"name":              "router-http",
				"type":              "http",
				"localIP":           "192.168.1.1",
				"localPort":         80,
				"customDomains":     []string{"router.example.com"},
				"hostHeaderRewrite": "192.168.1.1",
			},
			{
				"name":      "nas-https",
				"type":      "https",
				"localIP":   "[fd00::10]",
				"localPort": 5001,
				"subdomain": "nas",
			},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("tunnel status=%d message=%s", status, env.Message)
	}

	for _, badProxy := range []map[string]any{
		{"name": "with-port", "type": "tcp", "localIP": "192.168.1.50:8080", "localPort": 8080, "remotePort": 18080},
		{"name": "with-scheme", "type": "tcp", "localIP": "http://192.168.1.50", "localPort": 8080, "remotePort": 18080},
		{"name": "no-domain", "type": "http", "localIP": "192.168.1.50", "localPort": 8080},
		{"name": "bad-sub", "type": "http", "localIP": "192.168.1.50", "localPort": 8080, "subdomain": "a.b"},
	} {
		status, env = doJSON(t, ts, http.MethodPost, "/api/v1/tunnels", token, map[string]any{
			"name":        "bad-frp",
			"enabled":     false,
			"tunnel_type": "frp",
			"server_cfg":  map[string]any{"server_addr": "frp.example.com", "server_port": 7000},
			"proxies_cfg": []map[string]any{badProxy},
		})
		if status != http.StatusBadRequest {
			t.Fatalf("expected 400 for proxy %v, got status=%d message=%s", badProxy, status, env.Message)
		}
	}

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/tunnels", token, map[string]any{
		"name":        "bad",
		"tunnel_type": "cf_tunnel",
		"server_cfg":  map[string]any{},
		"proxies_cfg": []map[string]any{},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("bad tunnel status=%d body=%s", status, env.Message)
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/some/spa/route", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("frontend fallback status=%d type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/missing", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("api 404 status=%d", resp.StatusCode)
	}
}

func itoa(value uint) string {
	return strconv.FormatUint(uint64(value), 10)
}

func testPEM(t *testing.T, domain string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: domain},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(90 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{domain},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return string(certPEM), string(keyPEM)
}

func TestWebSocketLogSnapshot(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/logs?ticket=" + url.QueryEscape(wsTicket(t, ts, token))
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var message struct {
		Type    string `json:"type"`
		Entries []any  `json:"entries"`
	}
	if err := conn.ReadJSON(&message); err != nil {
		t.Fatal(err)
	}
	if message.Type != "snapshot" {
		t.Fatalf("first message type=%q", message.Type)
	}
}

func TestProviderVendors(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	cases := []struct {
		input   string
		vendor  string
		creds   map[string]string
		maskKey string
	}{
		{
			input:   "huawei",
			vendor:  "huaweicloud",
			creds:   map[string]string{"access_key_id": "ak", "access_key_secret": "sk", "region": "cn-south-1"},
			maskKey: "access_key_secret",
		},
		{
			input:   "aws",
			vendor:  "route53",
			creds:   map[string]string{"access_key_id": "ak", "access_key_secret": "sk"},
			maskKey: "access_key_secret",
		},
		{
			input:   "godaddy",
			vendor:  "godaddy",
			creds:   map[string]string{"api_key": "key", "api_secret": "secret"},
			maskKey: "api_secret",
		},
		{
			input:   "namecheap",
			vendor:  "namecheap",
			creds:   map[string]string{"api_user": "user", "api_key": "key"},
			maskKey: "api_key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			status, env := doJSON(t, ts, http.MethodPost, "/api/v1/providers", token, map[string]any{
				"name":        tc.vendor,
				"vendor":      tc.input,
				"credentials": tc.creds,
			})
			if status != http.StatusCreated {
				t.Fatalf("status=%d message=%s", status, env.Message)
			}
			var provider struct {
				Vendor      string            `json:"vendor"`
				Credentials map[string]string `json:"credentials"`
			}
			if err := json.Unmarshal(env.Data, &provider); err != nil {
				t.Fatal(err)
			}
			if provider.Vendor != tc.vendor {
				t.Fatalf("vendor=%q, want %q", provider.Vendor, tc.vendor)
			}
			if provider.Credentials[tc.maskKey] != "********" {
				t.Fatalf("credentials not masked: %#v", provider.Credentials)
			}
			if tc.vendor == "huaweicloud" && provider.Credentials["region"] != "cn-south-1" {
				t.Fatalf("region should stay readable: %#v", provider.Credentials)
			}
		})
	}
}

func TestProviderRejectsIncompleteCredentials(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/providers", token, map[string]any{
		"name":        "GoDaddy",
		"vendor":      "godaddy",
		"credentials": map[string]string{"api_key": "key"},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status=%d message=%s", status, env.Message)
	}
}

func TestWebSocketTunnelStatus(t *testing.T) {
	ts, events, cleanup := newTestAppWithBus(t)
	defer cleanup()
	token := login(t, ts)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/tunnels?ticket=" + url.QueryEscape(wsTicket(t, ts, token))
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var snapshot struct {
		Type    string `json:"type"`
		Tunnels []any  `json:"tunnels"`
	}
	if err := conn.ReadJSON(&snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Type != "snapshot" {
		t.Fatalf("first message type=%q", snapshot.Type)
	}

	events.Publish(bus.TopicTunnelStatus, tunnel.StatusEvent{ID: 42, Status: "error: token mismatch"})
	var update struct {
		Type   string `json:"type"`
		ID     uint   `json:"id"`
		Status string `json:"status"`
	}
	if err := conn.ReadJSON(&update); err != nil {
		t.Fatal(err)
	}
	if update.Type != "status" || update.ID != 42 || update.Status != "error: token mismatch" {
		t.Fatalf("unexpected status event: %#v", update)
	}
}

func TestWebSocketResourceEvents(t *testing.T) {
	ts, events, cleanup := newTestAppWithBus(t)
	defer cleanup()
	token := login(t, ts)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/events?ticket=" + url.QueryEscape(wsTicket(t, ts, token))
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	events.Publish(bus.TopicGatewayReload, nil)
	var message struct {
		Type     string `json:"type"`
		Resource string `json:"resource"`
	}
	if err := conn.ReadJSON(&message); err != nil {
		t.Fatal(err)
	}
	if message.Type != "invalidate" || message.Resource != "hosts" {
		t.Fatalf("unexpected event: %#v", message)
	}

	events.Publish(bus.TopicResourceChanged, bus.ResourceChange{Resource: "ddns"})
	if err := conn.ReadJSON(&message); err != nil {
		t.Fatal(err)
	}
	if message.Type != "invalidate" || message.Resource != "ddns" {
		t.Fatalf("unexpected event: %#v", message)
	}
}
