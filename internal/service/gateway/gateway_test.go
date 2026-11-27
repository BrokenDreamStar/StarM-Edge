package gateway

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
)

func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"App.Example.com:8080": "app.example.com",
		"example.com.":         "example.com",
		"[::1]:8080":           "::1",
		"":                     "",
	}
	for raw, want := range cases {
		if got := normalizeHost(raw); got != want {
			t.Errorf("normalizeHost(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestStaticHandlerSPAGzipAndTraversal(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<html>hello</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "app.js"), []byte("console.log('ok')"), 0o600); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(filepath.Dir(root), "secret.txt")
	_ = os.WriteFile(secret, []byte("TOP_SECRET"), 0o600)

	handler, err := newStaticHandler(model.GatewayHost{
		RouteType:    "static_site",
		Target:       root,
		StaticSPA:    true,
		CompressGzip: true,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/missing/route", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("status=%d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	reader, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(reader)
	if !strings.Contains(string(body), "hello") {
		t.Fatalf("unexpected body %q", body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("asset status=%d body=%q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/../secret.txt", nil)
	handler.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "TOP_SECRET") {
		t.Fatal("path traversal escaped the document root")
	}
}

func TestReverseProxyHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Seen-Forwarded-Host", r.Header.Get("X-Forwarded-Host"))
		w.Header().Set("X-Seen-Real-IP", r.Header.Get("X-Real-IP"))
		w.Header().Set("X-Seen-Test", r.Header.Get("X-Test"))
		_, _ = w.Write([]byte("proxied"))
	}))
	defer upstream.Close()

	proxy, err := newReverseProxy(model.GatewayHost{
		Domain:        "app.example.com",
		RouteType:     "reverse_proxy",
		Target:        upstream.URL,
		SkipTLSVerify: true,
		CustomHeaders: `{"X-Test":"yes"}`,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://app.example.com/", nil)
	req.RemoteAddr = "203.0.113.9:4321"
	proxy.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "proxied" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Seen-Forwarded-Host") != "app.example.com" {
		t.Fatalf("forwarded host = %q", rec.Header().Get("X-Seen-Forwarded-Host"))
	}
	if rec.Header().Get("X-Seen-Real-IP") != "203.0.113.9" {
		t.Fatalf("real ip = %q", rec.Header().Get("X-Seen-Real-IP"))
	}
	if rec.Header().Get("X-Seen-Test") != "yes" {
		t.Fatalf("custom header = %q", rec.Header().Get("X-Seen-Test"))
	}
}

func TestServeHTTPForcesHTTPS(t *testing.T) {
	manager := &Manager{routes: map[string]*hostEntry{
		"secure.example.com": {
			rule:    model.GatewayHost{Domain: "secure.example.com", EnableTLS: true, ForceHTTPS: true},
			handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
		},
	}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://secure.example.com/path?q=1", nil)
	manager.serveHTTP(rec, req)
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("status=%d", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "https://secure.example.com/path?q=1" {
		t.Fatalf("location=%q", location)
	}
}

func TestTCPForwarding(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		conn, err := target.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.Copy(conn, conn)
	}()

	port := freePort(t)
	db, err := model.Open(filepath.Join(t.TempDir(), "streams.db"))
	if err != nil {
		t.Fatal(err)
	}
	row := model.StreamForward{
		Name:       "echo",
		Enabled:    true,
		Protocol:   "tcp",
		ListenPort: port,
		TargetAddr: target.Addr().String(),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	manager := NewStreamManager(&config.Config{}, db, bus.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer manager.Shutdown()

	var conn net.Conn
	for i := 0; i < 20; i++ {
		conn, err = net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping" {
		t.Fatalf("echo = %q", buf)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestUDPForwarding(t *testing.T) {
	target, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, err := target.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = target.WriteTo(append([]byte("echo:"), buf[:n]...), addr)
		}
	}()

	port := freeUDPPort(t)
	db, err := model.Open(filepath.Join(t.TempDir(), "udp.db"))
	if err != nil {
		t.Fatal(err)
	}
	row := model.StreamForward{
		Name:       "udp echo",
		Enabled:    true,
		Protocol:   "udp",
		ListenPort: port,
		TargetAddr: target.LocalAddr().String(),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	manager := NewStreamManager(&config.Config{}, db, bus.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer manager.Shutdown()

	conn, err := net.Dial("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("pong")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(buf[:n]) != "echo:pong" {
		t.Fatalf("response = %q", buf[:n])
	}
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	return pc.LocalAddr().(*net.UDPAddr).Port
}
