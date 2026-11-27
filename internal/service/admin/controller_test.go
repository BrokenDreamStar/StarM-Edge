package admin

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func localClient() *http.Client {
	return &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
}

func assertBody(t *testing.T, url, want string) {
	t.Helper()
	response, err := localClient().Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || string(body) != want {
		t.Fatalf("GET %s status=%d body=%q", url, response.StatusCode, body)
	}
}

func waitDialFails(t *testing.T, port int) {
	t.Helper()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", address, 200*time.Millisecond)
		if err != nil {
			return
		}
		_ = conn.Close()
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("old listener %s still accepts connections", address)
}

func TestControllerServesAndRebinds(t *testing.T) {
	db, err := model.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	firstPort := freePort(t)
	cfg := &config.Config{AdminAddr: fmt.Sprintf("127.0.0.1:%d", firstPort)}
	controller, err := New(cfg, db, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "admin-ok")
	}), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if err := controller.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = controller.Shutdown(context.Background())
	}()

	state := controller.State()
	if !state.Enabled || state.Port != firstPort || state.TLS || state.Address != cfg.AdminAddr {
		t.Fatalf("unexpected state: %+v", state)
	}
	assertBody(t, "http://"+cfg.AdminAddr+"/", "admin-ok")

	secondPort := freePort(t)
	changed, err := controller.ChangePort(secondPort)
	if err != nil {
		t.Fatal(err)
	}
	if !changed.Enabled || changed.Port != secondPort {
		t.Fatalf("unexpected changed state: %+v", changed)
	}
	assertBody(t, "http://127.0.0.1:"+strconv.Itoa(secondPort)+"/", "admin-ok")
	waitDialFails(t, firstPort)

	saved, ok, err := model.LoadAdminListenPort(db)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || saved != secondPort {
		t.Fatalf("persisted port=%d ok=%v", saved, ok)
	}

	reloaded, err := New(&config.Config{AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t))}, db,
		http.NotFoundHandler(), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if state := reloaded.State(); state.Port != secondPort {
		t.Fatalf("saved port should win after restart: %+v", state)
	}
}

func TestControllerRejectsUnavailablePort(t *testing.T) {
	db, err := model.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	cfg := &config.Config{AdminAddr: fmt.Sprintf("127.0.0.1:%d", port)}
	controller, err := New(cfg, db, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "still-ok")
	}), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if err := controller.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = controller.Shutdown(context.Background())
	}()

	for _, invalid := range []int{0, -1, 65536} {
		if _, err := controller.ChangePort(invalid); err == nil {
			t.Fatalf("invalid port %d was accepted", invalid)
		}
	}

	blocked, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	blockedPort := blocked.Addr().(*net.TCPAddr).Port
	if _, err := controller.ChangePort(blockedPort); err == nil {
		t.Fatalf("occupied port %d was accepted", blockedPort)
	}
	_ = blocked.Close()

	assertBody(t, "http://"+cfg.AdminAddr+"/", "still-ok")
	if state := controller.State(); state.Port != port {
		t.Fatalf("failed change should keep the old port: %+v", state)
	}
}

func TestControllerDisabled(t *testing.T) {
	db, err := model.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	controller, err := New(&config.Config{AdminAddr: "off"}, db, http.NotFoundHandler(), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if state := controller.State(); state.Enabled || state.Port != 0 {
		t.Fatalf("unexpected disabled state: %+v", state)
	}
	if err := controller.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.ChangePort(3000); err == nil {
		t.Fatal("disabled controller should reject port changes")
	}
	if err := controller.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}
