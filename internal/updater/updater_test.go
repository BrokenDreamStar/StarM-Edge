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
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func useFastUpdaterTimers(t *testing.T) {
	t.Helper()
	oldRestart, oldRetry := restartDelay, retryBackoff
	restartDelay = 10 * time.Millisecond
	retryBackoff = 5 * time.Millisecond
	t.Cleanup(func() {
		restartDelay = oldRestart
		retryBackoff = oldRetry
	})
}

func TestApplyResumesInterruptedStreamAutomatically(t *testing.T) {
	useFastUpdaterTimers(t)

	oldExecutable := []byte{0x7f, 'E', 'L', 'F', 'o', 'l', 'd'}
	newExecutable := append([]byte{0x7f, 'E', 'L', 'F'}, bytes.Repeat([]byte("resume-payload-"), 4096)...)
	archive := buildArchive(t, "v1.0.1", "linux-amd64", newExecutable)
	manifest := buildManifest(t, "v1.0.1", "linux-amd64", newExecutable, archive)
	asset := manifest.Assets[0]
	cut := len(archive) / 2

	var archiveCalls atomic.Int32
	var bytesServed atomic.Int64
	var sawRangeHeader atomic.Value

	mux := http.NewServeMux()
	mux.HandleFunc("/owner/repo/releases/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(manifestJSON(t, manifest))
	})
	archivePath := "/owner/repo/releases/download/" + manifest.Tag + "/" + asset.Archive.Name
	mux.HandleFunc(archivePath, func(w http.ResponseWriter, r *http.Request) {
		call := archiveCalls.Add(1)
		if call == 1 {
			// Stream the first half using chunked transfer and cut the response short.
			flusher, _ := w.(http.Flusher)
			w.WriteHeader(http.StatusOK)
			n, _ := w.Write(archive[:cut])
			bytesServed.Add(int64(n))
			if flusher != nil {
				flusher.Flush()
			}
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		sawRangeHeader.Store(r.Header.Get("Range"))
		bytesServed.Add(int64(len(archive) - cut))
		http.ServeContent(w, r, asset.Archive.Name, time.Unix(0, 0), bytes.NewReader(archive))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	target := filepath.Join(t.TempDir(), "starm-edge")
	if err := os.WriteFile(target, oldExecutable, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)

	if _, err := manager.Apply("v1.0.1"); err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	select {
	case <-manager.Restart():
	case <-time.After(5 * time.Second):
		t.Fatalf("update did not finish, state=%+v", manager.State())
	}

	wantRange := fmt.Sprintf("bytes=%d-", cut)
	if got, _ := sawRangeHeader.Load().(string); got != wantRange {
		t.Fatalf("Range header = %q, want %q", got, wantRange)
	}
	if bytesServed.Load() != int64(len(archive)) {
		t.Fatalf("total bytes served = %d, want exact archive size %d", bytesServed.Load(), len(archive))
	}
	finalState := manager.State()
	if !finalState.Resumed || finalState.ResumedFrom != int64(cut) {
		t.Fatalf("expected resumed state from %d, got %+v", cut, finalState)
	}
	installed, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installed, newExecutable) {
		t.Fatal("installed executable does not match expected binary")
	}
	if _, err := os.Stat(manager.archivePartPath(asset)); !os.IsNotExist(err) {
		t.Fatalf("temporary part file should be removed after install, stat err=%v", err)
	}
}

func TestApplyPersistsPartialFileAcrossFailedAttemptsAndResumes(t *testing.T) {
	useFastUpdaterTimers(t)

	oldExecutable := []byte{0x7f, 'E', 'L', 'F', 'o', 'l', 'd'}
	newExecutable := append([]byte{0x7f, 'E', 'L', 'F'}, bytes.Repeat([]byte("cross-attempt-"), 4096)...)
	archive := buildArchive(t, "v1.0.1", "linux-amd64", newExecutable)
	manifest := buildManifest(t, "v1.0.1", "linux-amd64", newExecutable, archive)
	asset := manifest.Assets[0]
	cut := (len(archive) * 2) / 5

	var healthy atomic.Bool
	var sentFirstChunk atomic.Bool
	var resumeRange atomic.Value

	mux := http.NewServeMux()
	mux.HandleFunc("/owner/repo/releases/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(manifestJSON(t, manifest))
	})
	archivePath := "/owner/repo/releases/download/" + manifest.Tag + "/" + asset.Archive.Name
	mux.HandleFunc(archivePath, func(w http.ResponseWriter, r *http.Request) {
		if !healthy.Load() {
			if !sentFirstChunk.Swap(true) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(archive[:cut])
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				if hj, ok := w.(http.Hijacker); ok {
					if conn, _, err := hj.Hijack(); err == nil {
						_ = conn.Close()
					}
				}
				return
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		resumeRange.Store(r.Header.Get("Range"))
		http.ServeContent(w, r, asset.Archive.Name, time.Unix(0, 0), bytes.NewReader(archive))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	target := filepath.Join(t.TempDir(), "starm-edge")
	if err := os.WriteFile(target, oldExecutable, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)

	if _, err := manager.Apply("v1.0.1"); err != nil {
		t.Fatalf("first Apply returned error: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && manager.State().Phase != PhaseError {
		time.Sleep(10 * time.Millisecond)
	}
	errState := manager.State()
	if errState.Phase != PhaseError {
		t.Fatalf("expected error phase after outage, got %+v", errState)
	}
	if errState.Received != int64(cut) {
		t.Fatalf("error state received = %d, want %d", errState.Received, cut)
	}

	// Cached Check should immediately reflect the persisted partial download size.
	cachedCheck := manager.Check(context.Background(), false)
	if cachedCheck.Latest == nil || cachedCheck.Latest.DownloadedBytes != int64(cut) {
		t.Fatalf("cached check downloaded_bytes = %+v, want %d", cachedCheck.Latest, cut)
	}

	// Restore network and start Apply a second time: must resume from cut.
	healthy.Store(true)
	initialState, err := manager.Apply("v1.0.1")
	if err != nil {
		t.Fatalf("second Apply returned error: %v", err)
	}
	if !initialState.Resumed || initialState.Received != int64(cut) || initialState.ResumedFrom != int64(cut) {
		t.Fatalf("second Apply initial state did not report resume: %+v", initialState)
	}

	select {
	case <-manager.Restart():
	case <-time.After(5 * time.Second):
		t.Fatalf("resumed update did not finish, state=%+v", manager.State())
	}

	wantRange := fmt.Sprintf("bytes=%d-", cut)
	if got, _ := resumeRange.Load().(string); got != wantRange {
		t.Fatalf("second Apply Range header = %q, want %q", got, wantRange)
	}
	installed, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installed, newExecutable) {
		t.Fatal("resumed installation produced wrong binary")
	}
}

func TestApplyFallsBackWhenServerIgnoresRangeOrReturns416(t *testing.T) {
	useFastUpdaterTimers(t)

	for _, mode := range []string{"ignore_200", "status_416"} {
		t.Run(mode, func(t *testing.T) {
			oldExecutable := []byte{0x7f, 'E', 'L', 'F', 'o', 'l', 'd'}
			newExecutable := append([]byte{0x7f, 'E', 'L', 'F'}, bytes.Repeat([]byte("fallback-"), 1024)...)
			archive := buildArchive(t, "v1.0.1", "linux-amd64", newExecutable)
			manifest := buildManifest(t, "v1.0.1", "linux-amd64", newExecutable, archive)
			asset := manifest.Assets[0]

			mux := http.NewServeMux()
			mux.HandleFunc("/owner/repo/releases/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(manifestJSON(t, manifest))
			})
			archivePath := "/owner/repo/releases/download/" + manifest.Tag + "/" + asset.Archive.Name
			mux.HandleFunc(archivePath, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "" && mode == "status_416" {
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				}
				// Even if Range was sent in ignore_200 mode, return 200 with full body.
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(archive)
			})
			server := httptest.NewServer(mux)
			defer server.Close()

			target := filepath.Join(t.TempDir(), "starm-edge")
			if err := os.WriteFile(target, oldExecutable, 0o755); err != nil {
				t.Fatal(err)
			}
			manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)

			// Seed stale/corrupted partial bytes; fallback must overwrite from 0 cleanly.
			if err := os.WriteFile(manager.archivePartPath(asset), []byte("stale-partial-prefix"), 0o600); err != nil {
				t.Fatal(err)
			}

			if _, err := manager.Apply("v1.0.1"); err != nil {
				t.Fatalf("Apply returned error: %v", err)
			}
			select {
			case <-manager.Restart():
			case <-time.After(5 * time.Second):
				t.Fatalf("fallback update did not finish, state=%+v", manager.State())
			}

			installed, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(installed, newExecutable) {
				t.Fatal("fallback installation corrupted binary")
			}
		})
	}
}

func TestDownloadSpeedReportingAndStallDecay(t *testing.T) {
	useFastUpdaterTimers(t)

	var clockMu sync.Mutex
	fakeNow := time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC)
	oldNowTime := nowTime
	nowTime = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return fakeNow
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		fakeNow = fakeNow.Add(d)
		clockMu.Unlock()
	}
	t.Cleanup(func() { nowTime = oldNowTime })

	oldExecutable := []byte{0x7f, 'E', 'L', 'F', 'o', 'l', 'd'}
	newExecutable := append([]byte{0x7f, 'E', 'L', 'F'}, bytes.Repeat([]byte("speed-test-"), 8192)...)
	archive := buildArchive(t, "v1.0.1", "linux-amd64", newExecutable)
	manifest := buildManifest(t, "v1.0.1", "linux-amd64", newExecutable, archive)
	asset := manifest.Assets[0]
	firstCut := len(archive) / 3
	secondCut := (len(archive) * 2) / 3

	firstReady := make(chan struct{})
	sendSecond := make(chan struct{})
	secondReady := make(chan struct{})
	resumeStream := make(chan struct{})
	var sendSecondOnce, resumeOnce sync.Once
	triggerSecond := func() { sendSecondOnce.Do(func() { close(sendSecond) }) }
	triggerResume := func() { resumeOnce.Do(func() { close(resumeStream) }) }
	t.Cleanup(func() {
		triggerSecond()
		triggerResume()
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/owner/repo/releases/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(manifestJSON(t, manifest))
	})
	archivePath := "/owner/repo/releases/download/" + manifest.Tag + "/" + asset.Archive.Name
	mux.HandleFunc(archivePath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write(archive[:firstCut])
		if flusher != nil {
			flusher.Flush()
		}
		close(firstReady)
		<-sendSecond
		advanceClock(250 * time.Millisecond)
		_, _ = w.Write(archive[firstCut:secondCut])
		if flusher != nil {
			flusher.Flush()
		}
		close(secondReady)
		<-resumeStream
		advanceClock(250 * time.Millisecond)
		_, _ = w.Write(archive[secondCut:])
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	target := filepath.Join(t.TempDir(), "starm-edge")
	if err := os.WriteFile(target, oldExecutable, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := testManager(t, server.URL, "v1.0.0", "linux-amd64", target)

	if _, err := manager.Apply("v1.0.1"); err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}

	<-firstReady
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && manager.State().Received < int64(firstCut) {
		time.Sleep(5 * time.Millisecond)
	}
	triggerSecond()

	<-secondReady
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && manager.State().Received < int64(secondCut) {
		time.Sleep(5 * time.Millisecond)
	}
	activeState := manager.State()
	if activeState.Phase != PhaseDownloading || activeState.Speed <= 0 {
		t.Fatalf("expected positive download speed while streaming, got %+v", activeState)
	}

	// Simulate a 3.5s socket stall: State().Speed must decay to 0.
	advanceClock(3500 * time.Millisecond)
	stalledState := manager.State()
	if stalledState.Speed != 0 {
		t.Fatalf("expected stalled download speed to decay to 0, got %d", stalledState.Speed)
	}

	triggerResume()
	select {
	case <-manager.Restart():
	case <-time.After(5 * time.Second):
		t.Fatalf("update did not finish, state=%+v", manager.State())
	}
	if got := manager.State().Speed; got != 0 {
		t.Fatalf("post-download speed = %d, want 0", got)
	}
}
