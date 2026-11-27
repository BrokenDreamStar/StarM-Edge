package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

func fetchBackup(t *testing.T, ts *httptest.Server, token string) (backupDocument, http.Header) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/settings/backup", nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("backup status=%d", resp.StatusCode)
	}
	var doc backupDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	return doc, resp.Header
}

func createTestProvider(t *testing.T, ts *httptest.Server, token, name, apiToken string) uint {
	t.Helper()
	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/providers", token, map[string]any{
		"name":   name,
		"vendor": "cloudflare",
		"credentials": map[string]string{
			"api_token": apiToken,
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
	return provider.ID
}

func createTestHost(t *testing.T, ts *httptest.Server, token, domain, target string, certID *uint) uint {
	t.Helper()
	payload := map[string]any{
		"enabled":        true,
		"domain":         domain,
		"route_type":     "reverse_proxy",
		"target":         target,
		"custom_headers": `{"X-Backup-Test":"1"}`,
	}
	if certID != nil {
		payload["cert_id"] = *certID
	}
	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/gateway/hosts", token, payload)
	if status != http.StatusCreated {
		t.Fatalf("host status=%d message=%s", status, env.Message)
	}
	var host struct {
		ID uint `json:"id"`
	}
	if err := json.Unmarshal(env.Data, &host); err != nil {
		t.Fatal(err)
	}
	return host.ID
}

func TestBackupExportRequiresAuth(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/settings/backup", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated backup status=%d, want 401", resp.StatusCode)
	}
}

func TestBackupReplaceRoundTrip(t *testing.T) {
	ts, server, cleanup := newTestAppWithServer(t)
	defer cleanup()
	token := login(t, ts)

	providerID := createTestProvider(t, ts, token, "Cloudflare", "secret-token")
	certPEM, keyPEM := testPEM(t, "backup.example.com")
	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/certs", token, map[string]any{
		"domains":     "backup.example.com",
		"source_type": "manual",
		"cert_pem":    certPEM,
		"key_pem":     keyPEM,
	})
	if status != http.StatusCreated {
		t.Fatalf("cert status=%d message=%s", status, env.Message)
	}
	var cert struct {
		ID uint `json:"id"`
	}
	if err := json.Unmarshal(env.Data, &cert); err != nil {
		t.Fatal(err)
	}
	hostID := createTestHost(t, ts, token, "backup.example.com", "http://127.0.0.1:8080", &cert.ID)

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/gateway/streams", token, map[string]any{
		"name":        "SSH",
		"enabled":     true,
		"protocol":    "tcp",
		"listen_port": 2222,
		"target_addr": "192.168.1.5:22",
	})
	if status != http.StatusCreated {
		t.Fatalf("stream status=%d message=%s", status, env.Message)
	}

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/ddns", token, map[string]any{
		"name":        "home",
		"enabled":     false,
		"provider_id": providerID,
		"domain":      "home.example.com",
		"ip_version":  "ipv4",
		"ip_source":   "interface",
		"source_val":  "en0",
	})
	if status != http.StatusCreated {
		t.Fatalf("ddns status=%d message=%s", status, env.Message)
	}

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/tunnels", token, map[string]any{
		"name":        "edge",
		"enabled":     false,
		"tunnel_type": "frp",
		"server_cfg":  map[string]any{"server_addr": "frp.example.com", "server_port": 7000},
		"proxies_cfg": []map[string]any{},
	})
	if status != http.StatusCreated {
		t.Fatalf("tunnel status=%d message=%s", status, env.Message)
	}

	doc, header := fetchBackup(t, ts, token)
	if doc.Format != backupFormat || doc.Version != backupVersion {
		t.Fatalf("backup header = %q v%d", doc.Format, doc.Version)
	}
	if !strings.Contains(header.Get("Content-Disposition"), "starm-edge-backup-") {
		t.Fatalf("content-disposition = %q", header.Get("Content-Disposition"))
	}
	if len(doc.Providers) != 1 || len(doc.Hosts) != 1 || len(doc.Streams) != 1 ||
		len(doc.Certificates) != 1 || len(doc.Ddns) != 1 || len(doc.Tunnels) != 1 {
		t.Fatalf("unexpected backup counts: %+v", doc)
	}
	if !strings.Contains(string(doc.Providers[0].Credentials), "secret-token") {
		t.Fatalf("provider credentials should be exported in plaintext: %s", doc.Providers[0].Credentials)
	}
	if !strings.Contains(doc.Certificates[0].CertPEM, "BEGIN CERTIFICATE") ||
		!strings.Contains(doc.Certificates[0].KeyPEM, "PRIVATE KEY") {
		t.Fatal("certificate material missing from backup")
	}

	// Extra rows that are absent from the backup must disappear on replace.
	createTestHost(t, ts, token, "extra.example.com", "http://127.0.0.1:9090", nil)
	extraPEM, extraKey := testPEM(t, "extra.example.com")
	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/certs", token, map[string]any{
		"domains":     "extra.example.com",
		"source_type": "manual",
		"cert_pem":    extraPEM,
		"key_pem":     extraKey,
	})
	if status != http.StatusCreated {
		t.Fatalf("extra cert status=%d message=%s", status, env.Message)
	}
	var extraCert struct {
		ID uint `json:"id"`
	}
	if err := json.Unmarshal(env.Data, &extraCert); err != nil {
		t.Fatal(err)
	}

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/settings/import?mode=replace", token, doc)
	if status != http.StatusOK {
		t.Fatalf("replace import status=%d message=%s", status, env.Message)
	}
	var result backupImportResult
	if err := json.Unmarshal(env.Data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Mode != "replace" || result.Imported.Hosts != 1 || result.Imported.Certificates != 1 {
		t.Fatalf("unexpected import result: %+v", result)
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/gateway/hosts", token, nil)
	if status != http.StatusOK {
		t.Fatalf("host list status=%d", status)
	}
	var hosts []model.GatewayHost
	if err := json.Unmarshal(env.Data, &hosts); err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 1 || hosts[0].Domain != "backup.example.com" {
		t.Fatalf("hosts after replace = %+v", hosts)
	}
	if hosts[0].ID != hostID || hosts[0].CertID == nil || *hosts[0].CertID != cert.ID {
		t.Fatalf("host identity or certificate binding changed: %+v", hosts[0])
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/certs", token, nil)
	if status != http.StatusOK {
		t.Fatalf("cert list status=%d", status)
	}
	if !strings.Contains(string(env.Data), "BEGIN CERTIFICATE") {
		t.Fatal("certificate files were not restored")
	}
	if strings.Contains(string(env.Data), "extra.example.com") {
		t.Fatal("extra certificate survived replace import")
	}
	if _, err := os.Stat(filepath.Join(server.cfg.CertDir(), strconv.FormatUint(uint64(extraCert.ID), 10))); !os.IsNotExist(err) {
		t.Fatalf("extra certificate directory still exists: %v", err)
	}
	if _, _, err := server.certs.Store().Load(cert.ID); err != nil {
		t.Fatalf("restored certificate files: %v", err)
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/providers", token, nil)
	if status != http.StatusOK {
		t.Fatalf("provider list status=%d", status)
	}
	if !strings.Contains(string(env.Data), "********") || strings.Contains(string(env.Data), "secret-token") {
		t.Fatalf("provider secrets must stay masked after import: %s", env.Data)
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/tunnels", token, nil)
	if status != http.StatusOK {
		t.Fatalf("tunnel list status=%d", status)
	}
	var tunnels []tunnelView
	if err := json.Unmarshal(env.Data, &tunnels); err != nil {
		t.Fatal(err)
	}
	if len(tunnels) != 1 || tunnels[0].Status != "stopped" || tunnels[0].Enabled {
		t.Fatalf("unexpected tunnel after replace: %+v", tunnels)
	}
}

func TestBackupMergeUpdatesExistingAndAddsNew(t *testing.T) {
	ts, server, cleanup := newTestAppWithServer(t)
	defer cleanup()
	token := login(t, ts)

	providerID := createTestProvider(t, ts, token, "Cloudflare", "old-token")
	createTestHost(t, ts, token, "keep.example.com", "http://127.0.0.1:8080", nil)
	createTestHost(t, ts, token, "untouched.example.com", "http://127.0.0.1:8081", nil)

	doc, _ := fetchBackup(t, ts, token)
	if len(doc.Hosts) != 2 || len(doc.Providers) != 1 {
		t.Fatalf("unexpected backup: %+v", doc)
	}

	doc.Hosts[0].Target = "http://127.0.0.1:9090"
	doc.Hosts = append(doc.Hosts, model.GatewayHost{
		ID:        99,
		Enabled:   true,
		Domain:    "new.example.com",
		RouteType: "reverse_proxy",
		Target:    "http://127.0.0.1:7070",
	})
	var credentials map[string]string
	if err := json.Unmarshal(doc.Providers[0].Credentials, &credentials); err != nil {
		t.Fatal(err)
	}
	credentials["api_token"] = "new-token"
	doc.Providers[0].Credentials, _ = json.Marshal(credentials)

	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/settings/import?mode=merge", token, doc)
	if status != http.StatusOK {
		t.Fatalf("merge import status=%d message=%s", status, env.Message)
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/gateway/hosts", token, nil)
	if status != http.StatusOK {
		t.Fatalf("host list status=%d", status)
	}
	var hosts []model.GatewayHost
	if err := json.Unmarshal(env.Data, &hosts); err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 3 {
		t.Fatalf("hosts after merge = %d, want 3", len(hosts))
	}
	targets := map[string]string{}
	for _, host := range hosts {
		targets[host.Domain] = host.Target
	}
	if targets["keep.example.com"] != "http://127.0.0.1:9090" {
		t.Fatalf("existing host not updated: %+v", targets)
	}
	if targets["new.example.com"] != "http://127.0.0.1:7070" {
		t.Fatalf("new host not created: %+v", targets)
	}
	if targets["untouched.example.com"] != "http://127.0.0.1:8081" {
		t.Fatalf("unrelated host changed: %+v", targets)
	}

	var provider model.Provider
	if err := server.db.First(&provider, providerID).Error; err != nil {
		t.Fatal(err)
	}
	plain, err := server.cipher.Decrypt(provider.Credentials)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plain), "new-token") {
		t.Fatalf("provider credentials not updated: %s", plain)
	}
}

func TestBackupImportRejectsInvalidDocuments(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	cases := []struct {
		name    string
		doc     map[string]any
		message string
	}{
		{
			name:    "wrong format",
			doc:     map[string]any{"format": "other", "version": backupVersion},
			message: "不是 StarM-Edge 备份文件",
		},
		{
			name:    "wrong version",
			doc:     map[string]any{"format": backupFormat, "version": 99},
			message: "不支持的备份格式版本",
		},
		{
			name: "duplicate provider names",
			doc: map[string]any{
				"format":  backupFormat,
				"version": backupVersion,
				"providers": []map[string]any{
					{"id": 1, "name": "CF", "vendor": "cloudflare", "credentials": map[string]string{"api_token": "a"}},
					{"id": 2, "name": "CF", "vendor": "cloudflare", "credentials": map[string]string{"api_token": "b"}},
				},
			},
			message: "重复",
		},
		{
			name: "host references missing certificate",
			doc: map[string]any{
				"format":  backupFormat,
				"version": backupVersion,
				"hosts": []map[string]any{{
					"id": 1, "domain": "missing.example.com", "route_type": "reverse_proxy",
					"target": "http://127.0.0.1:8080", "cert_id": 9,
				}},
			},
			message: "引用了不存在的证书",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, env := doJSON(t, ts, http.MethodPost, "/api/v1/settings/import?mode=merge", token, tc.doc)
			if status != http.StatusBadRequest {
				t.Fatalf("status=%d message=%s", status, env.Message)
			}
			if !strings.Contains(env.Message, tc.message) {
				t.Fatalf("message=%q, want contains %q", env.Message, tc.message)
			}
		})
	}
}

func TestBackupMergeRemapsTunnelProvider(t *testing.T) {
	ts, server, cleanup := newTestAppWithServer(t)
	defer cleanup()
	token := login(t, ts)
	createTestProvider(t, ts, token, "existing", "existing-token")

	doc := backupDocument{
		Format:  backupFormat,
		Version: backupVersion,
		Providers: []backupProvider{{
			ID:          10,
			Name:        "imported",
			Vendor:      "cloudflare",
			Credentials: json.RawMessage(`{"api_token":"imported-token"}`),
		}},
		Tunnels: []model.Tunnel{{
			ID:         20,
			Name:       "cf",
			Enabled:    false,
			TunnelType: "cf_tunnel",
			ServerCfg:  `{"provider_id":10,"account_id":"account","tunnel_id":"tunnel"}`,
			ProxiesCfg: `[{"hostname":"cf.example.com","service":"http://127.0.0.1:8080"}]`,
		}},
	}
	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/settings/import?mode=merge", token, doc)
	if status != http.StatusOK {
		t.Fatalf("merge import status=%d message=%s", status, env.Message)
	}

	var imported model.Provider
	if err := server.db.First(&imported, "name = ?", "imported").Error; err != nil {
		t.Fatal(err)
	}
	if imported.ID == 10 {
		t.Fatalf("provider ID should have been reassigned, got %d", imported.ID)
	}
	var tunnel model.Tunnel
	if err := server.db.First(&tunnel, "name = ?", "cf").Error; err != nil {
		t.Fatal(err)
	}
	var serverCfg struct {
		ProviderID uint `json:"provider_id"`
	}
	if err := json.Unmarshal([]byte(tunnel.ServerCfg), &serverCfg); err != nil {
		t.Fatal(err)
	}
	if serverCfg.ProviderID != imported.ID {
		t.Fatalf("tunnel provider_id = %d, want %d", serverCfg.ProviderID, imported.ID)
	}
}

func TestBackupMergeMatchesCertificateDomainsRegardlessOfOrder(t *testing.T) {
	ts, cleanup := newTestApp(t)
	defer cleanup()
	token := login(t, ts)

	certPEM, keyPEM := testPEM(t, "a.example.com")
	status, env := doJSON(t, ts, http.MethodPost, "/api/v1/certs", token, map[string]any{
		"domains":     "b.example.com,a.example.com",
		"source_type": "manual",
		"cert_pem":    certPEM,
		"key_pem":     keyPEM,
	})
	if status != http.StatusCreated {
		t.Fatalf("cert status=%d message=%s", status, env.Message)
	}
	var created struct {
		ID uint `json:"id"`
	}
	if err := json.Unmarshal(env.Data, &created); err != nil {
		t.Fatal(err)
	}

	doc, _ := fetchBackup(t, ts, token)
	if len(doc.Certificates) != 1 {
		t.Fatalf("certificate count = %d, want 1", len(doc.Certificates))
	}
	doc.Certificates[0].Domains = "a.example.com,b.example.com"

	status, env = doJSON(t, ts, http.MethodPost, "/api/v1/settings/import?mode=merge", token, doc)
	if status != http.StatusOK {
		t.Fatalf("merge import status=%d message=%s", status, env.Message)
	}

	status, env = doJSON(t, ts, http.MethodGet, "/api/v1/certs", token, nil)
	if status != http.StatusOK {
		t.Fatalf("cert list status=%d", status)
	}
	var certs []struct {
		ID uint `json:"id"`
	}
	if err := json.Unmarshal(env.Data, &certs); err != nil {
		t.Fatal(err)
	}
	if len(certs) != 1 || certs[0].ID != created.ID {
		t.Fatalf("certificate was duplicated instead of matched: %+v", certs)
	}
}
