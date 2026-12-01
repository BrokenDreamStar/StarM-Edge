package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func buildArchive(t *testing.T, tag, platform string, executable []byte) []byte {
	t.Helper()
	name := version.ExecutableName(platform)
	var buffer bytes.Buffer
	if strings.HasPrefix(platform, "windows-") {
		writer := zip.NewWriter(&buffer)
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o755)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(executable); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return buffer.Bytes()
	}

	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := tarWriter.WriteHeader(&tar.Header{
		Name:     name,
		Mode:     0o755,
		Size:     int64(len(executable)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(executable); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func buildManifest(t *testing.T, tag, platform string, executable, archive []byte) Manifest {
	t.Helper()
	parsed, ok := version.ParseTag(tag)
	if !ok {
		t.Fatalf("bad test tag %q", tag)
	}
	return Manifest{
		Schema:      ManifestSchema,
		Tag:         tag,
		Version:     parsed.Version,
		PublishedAt: "2026-01-02T03:04:05Z",
		Assets: []Asset{{
			Platform: platform,
			Name:     version.ExecutableName(platform),
			Size:     int64(len(executable)),
			SHA256:   sha256Hex(executable),
			Archive: Archive{
				Kind:   version.ArchiveKind(platform),
				Name:   version.ArchiveName(tag, platform),
				Size:   int64(len(archive)),
				SHA256: sha256Hex(archive),
			},
		}},
	}
}

func manifestJSON(t *testing.T, manifest Manifest) []byte {
	t.Helper()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newReleaseServer(t *testing.T, manifest Manifest, archive []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/owner/repo/releases/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(manifestJSON(t, manifest))
	})
	asset := manifest.Assets[0]
	archivePath := "/owner/repo/releases/download/" + manifest.Tag + "/" + asset.Archive.Name
	mux.HandleFunc(archivePath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(archive)
	})
	return httptest.NewServer(mux)
}

func testManager(t *testing.T, serverURL, tag, platform, executable string) *Manager {
	t.Helper()
	current, ok := version.ParseTag(tag)
	if !ok {
		t.Fatalf("bad current tag %q", tag)
	}
	return NewWithOptions(discardLogger(), Options{
		BaseURL:    serverURL,
		Repo:       "owner/repo",
		Current:    current,
		Platform:   platform,
		Executable: executable,
	})
}

func TestParseManifest(t *testing.T) {
	tag := "v1.5.0"
	executable := []byte("executable")
	archive := []byte("archive")
	manifest := buildManifest(t, tag, "linux-amd64", executable, archive)
	manifest.Assets = append(manifest.Assets, Asset{Platform: "plan9-mips"})

	parsed, err := ParseManifest(manifestJSON(t, manifest))
	if err != nil {
		t.Fatalf("ParseManifest returned error: %v", err)
	}
	asset := parsed.AssetFor("linux-amd64")
	if asset == nil || asset.Archive.Name != "starm-edge-v1.5.0-linux-amd64.tar.gz" {
		t.Fatalf("unexpected asset: %+v", asset)
	}

	bad := manifest
	bad.Version = "9.9.9"
	if _, err := ParseManifest(manifestJSON(t, bad)); err == nil {
		t.Fatal("version mismatch should fail")
	}

	bad = manifest
	bad.Assets = append([]Asset(nil), manifest.Assets...)
	bad.Assets[0].Archive.Name = "other.tar.gz"
	if _, err := ParseManifest(manifestJSON(t, bad)); err == nil {
		t.Fatal("wrong archive name should fail")
	}

	bad = manifest
	bad.Assets = append([]Asset(nil), manifest.Assets...)
	bad.Assets[0].SHA256 = "not-a-digest"
	if _, err := ParseManifest(manifestJSON(t, bad)); err == nil {
		t.Fatal("bad digest should fail")
	}

	unknownOnly := Manifest{
		Schema: ManifestSchema, Tag: tag, Version: "1.5.0",
		Assets: []Asset{{Platform: "plan9-mips"}},
	}
	if _, err := ParseManifest(manifestJSON(t, unknownOnly)); err == nil {
		t.Fatal("manifest with only unknown platforms should fail")
	}
}

func TestCheckUsesCacheUnlessForced(t *testing.T) {
	executable := []byte{0x7f, 'E', 'L', 'F', 'x'}
	archive := buildArchive(t, "v1.0.1", "linux-amd64", executable)
	manifest := buildManifest(t, "v1.0.1", "linux-amd64", executable, archive)

	var requests atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/owner/repo/releases/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write(manifestJSON(t, manifest))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	target := filepath.Join(t.TempDir(), "starm-edge")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)

	first := manager.Check(context.Background(), false)
	if !first.HasUpdate || first.Latest == nil || first.Latest.Tag != "v1.0.1" {
		t.Fatalf("unexpected check result: %+v", first)
	}
	second := manager.Check(context.Background(), false)
	if !second.HasUpdate {
		t.Fatalf("cached result lost update: %+v", second)
	}
	if requests.Load() != 1 {
		t.Fatalf("manifest requested %d times, want 1 (cache)", requests.Load())
	}
	manager.Check(context.Background(), true)
	if requests.Load() != 2 {
		t.Fatalf("forced check requested %d times, want 2", requests.Load())
	}
}

func TestCheckUsesFriendlyErrorMessages(t *testing.T) {
	target := filepath.Join(t.TempDir(), "starm-edge")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("network", func(t *testing.T) {
		manager := testManager(t, "http://127.0.0.1:1", "v1.0.0", "linux-amd64", target)
		result := manager.Check(context.Background(), true)
		if result.Error != "无法连接 GitHub" {
			t.Fatalf("network error = %q, want 无法连接 GitHub", result.Error)
		}
	})

	t.Run("manifest", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		defer server.Close()
		manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)
		result := manager.Check(context.Background(), true)
		if result.Error != "检查失败" {
			t.Fatalf("manifest error = %q, want 检查失败", result.Error)
		}
	})
}

func TestApplyDownloadsVerifiesAndInstalls(t *testing.T) {
	oldExecutable := []byte{0x7f, 'E', 'L', 'F', 'o', 'l', 'd'}
	newExecutable := []byte{0x7f, 'E', 'L', 'F', 'n', 'e', 'w'}
	archive := buildArchive(t, "v1.0.1", "linux-amd64", newExecutable)
	manifest := buildManifest(t, "v1.0.1", "linux-amd64", newExecutable, archive)
	server := newReleaseServer(t, manifest, archive)
	defer server.Close()

	target := filepath.Join(t.TempDir(), "starm-edge")
	if err := os.WriteFile(target, oldExecutable, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)

	oldDelay := restartDelay
	restartDelay = 10 * time.Millisecond
	t.Cleanup(func() { restartDelay = oldDelay })

	state, err := manager.Apply("v1.0.1")
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if state.Phase != PhaseDownloading || state.Tag != "v1.0.1" {
		t.Fatalf("unexpected initial state: %+v", state)
	}

	select {
	case <-manager.Restart():
	case <-time.After(5 * time.Second):
		t.Fatalf("update did not request restart, state=%+v", manager.State())
	}

	installed, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installed, newExecutable) {
		t.Fatalf("installed executable = %q, want %q", installed, newExecutable)
	}
	backup, err := os.ReadFile(target + ".old")
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if !bytes.Equal(backup, oldExecutable) {
		t.Fatalf("backup executable = %q, want %q", backup, oldExecutable)
	}
	if phase := manager.State().Phase; phase != PhaseRestarting {
		t.Fatalf("final phase = %q, want restarting", phase)
	}
}

func TestApplyRejectsBadArchiveDigest(t *testing.T) {
	oldExecutable := []byte{0x7f, 'E', 'L', 'F', 'o', 'l', 'd'}
	newExecutable := []byte{0x7f, 'E', 'L', 'F', 'n', 'e', 'w'}
	archive := buildArchive(t, "v1.0.1", "linux-amd64", newExecutable)
	manifest := buildManifest(t, "v1.0.1", "linux-amd64", newExecutable, archive)
	manifest.Assets[0].Archive.SHA256 = strings.Repeat("0", 64)
	server := newReleaseServer(t, manifest, archive)
	defer server.Close()

	target := filepath.Join(t.TempDir(), "starm-edge")
	if err := os.WriteFile(target, oldExecutable, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)

	oldDelay := restartDelay
	restartDelay = 10 * time.Millisecond
	t.Cleanup(func() { restartDelay = oldDelay })

	if _, err := manager.Apply("v1.0.1"); err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && manager.State().Phase != PhaseError {
		time.Sleep(10 * time.Millisecond)
	}
	state := manager.State()
	if state.Phase != PhaseError || !strings.Contains(state.Error, "sha256") {
		t.Fatalf("unexpected error state: %+v", state)
	}
	installed, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installed, oldExecutable) {
		t.Fatal("target executable must stay unchanged when verification fails")
	}
}

func TestExtractWindowsZip(t *testing.T) {
	executable := []byte{'M', 'Z', 0x90, 0x00, 'p', 'a', 'y', 'l', 'o', 'a', 'd'}
	archive := buildArchive(t, "v1.0.1", "windows-amd64", executable)
	archivePath := filepath.Join(t.TempDir(), "update.zip")
	if err := os.WriteFile(archivePath, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := buildManifest(t, "v1.0.1", "windows-amd64", executable, archive)
	target := filepath.Join(t.TempDir(), "starm-edge.exe")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	manager := testManager(t, "http://127.0.0.1:1", "v1.0.0", "windows-amd64", target)

	extracted, err := manager.extractExecutable(archivePath, manifest.Assets[0])
	if err != nil {
		t.Fatalf("extractExecutable: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(extracted) })
	got, err := os.ReadFile(extracted)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, executable) {
		t.Fatalf("extracted executable = %v, want %v", got, executable)
	}
}
