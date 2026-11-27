package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	adminconsole "github.com/BrokenDreamStar/StarM-Edge/internal/service/admin"
)

func unusedPort(t *testing.T) int {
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

func waitPortClosed(t *testing.T, port int) {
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
	t.Fatalf("port %d still accepts connections", port)
}

func getHealth(t *testing.T, port int) {
	t.Helper()
	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/health", port))
	if err != nil {
		t.Fatalf("GET health on %d: %v", port, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("health on %d status=%d", port, response.StatusCode)
	}
}

func TestAdminPortSettings(t *testing.T) {
	ts, server, cleanup := newTestAppWithServer(t)
	defer cleanup()

	firstPort := unusedPort(t)
	controller, err := adminconsole.New(
		&config.Config{AdminAddr: fmt.Sprintf("127.0.0.1:%d", firstPort)},
		server.db,
		server.Handler(),
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	server.SetAdminController(controller)
	if err := controller.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = controller.Shutdown(context.Background())
	}()

	token := login(t, ts)

	status, env := doJSON(t, ts, http.MethodGet, "/api/v1/settings/security", token, nil)
	if status != http.StatusOK {
		t.Fatalf("get settings status=%d message=%s", status, env.Message)
	}
	var settings securitySettingsResponse
	if err := json.Unmarshal(env.Data, &settings); err != nil {
		t.Fatal(err)
	}
	if !settings.Admin.Enabled || settings.Admin.Port != firstPort {
		t.Fatalf("unexpected admin state: %+v", settings.Admin)
	}

	if status, _ := doJSON(t, ts, http.MethodPut, "/api/v1/settings/admin-port", token, map[string]int{"port": 0}); status != http.StatusBadRequest {
		t.Fatalf("invalid port status=%d", status)
	}

	secondPort := unusedPort(t)
	status, env = doJSON(t, ts, http.MethodPut, "/api/v1/settings/admin-port", token, map[string]int{"port": secondPort})
	if status != http.StatusOK {
		t.Fatalf("update port status=%d message=%s", status, env.Message)
	}
	var state adminconsole.State
	if err := json.Unmarshal(env.Data, &state); err != nil {
		t.Fatal(err)
	}
	if !state.Enabled || state.Port != secondPort {
		t.Fatalf("unexpected state: %+v", state)
	}
	getHealth(t, secondPort)
	waitPortClosed(t, firstPort)

	saved, ok, err := model.LoadAdminListenPort(server.db)
	if err != nil || !ok || saved != secondPort {
		t.Fatalf("persisted port=%d ok=%v err=%v", saved, ok, err)
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/settings/security", token, nil)
	if status != http.StatusOK {
		t.Fatalf("get settings after change status=%d", status)
	}
	if err := json.Unmarshal(env.Data, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Admin.Port != secondPort {
		t.Fatalf("settings did not reflect new port: %+v", settings.Admin)
	}
}
