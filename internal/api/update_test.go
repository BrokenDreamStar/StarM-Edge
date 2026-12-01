package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestUpdateEndpointsRequireAuthAndReportState(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()

	status, _ := doJSON(t, ts, http.MethodGet, "/api/v1/system/update/check", "", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated update check status=%d", status)
	}

	token := login(t, ts)
	status, env := doJSON(t, ts, http.MethodGet, "/api/v1/system/update/check", token, nil)
	if status != http.StatusOK {
		t.Fatalf("update check status=%d message=%s", status, env.Message)
	}
	var check struct {
		Current struct {
			Supported bool   `json:"supported"`
			Platform  string `json:"platform"`
		} `json:"current"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(env.Data, &check); err != nil {
		t.Fatal(err)
	}
	if check.Current.Supported {
		t.Fatal("go test binary must not report self-update support")
	}
	if check.Current.Platform == "" {
		t.Fatal("platform should still be reported")
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/system/update/status", token, nil)
	if status != http.StatusOK {
		t.Fatalf("update status status=%d message=%s", status, env.Message)
	}
	var state struct {
		Phase string `json:"phase"`
	}
	if err := json.Unmarshal(env.Data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Phase != "idle" {
		t.Fatalf("initial update phase=%q", state.Phase)
	}

	status, _ = doJSON(t, ts, http.MethodPost, "/api/v1/system/update/apply", token, map[string]string{"tag": ""})
	if status != http.StatusBadRequest {
		t.Fatalf("empty apply tag status=%d", status)
	}
}
