package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
)

const (
	manifestTimeout   = 20 * time.Second
	downloadTimeout   = 10 * time.Minute
	checkCacheTTL     = 60 * time.Second
	maxManifestBytes  = 1 << 20
	maxExecutableSize = 256 << 20
	maxArchiveSize    = 512 << 20
	progressInterval  = 200 * time.Millisecond
)

var (
	repoPattern      = regexp.MustCompile("^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$")
	errGitHubOffline = errors.New("github unreachable")
)

// Options overrides the production defaults. Tests use it to point the
// updater at a local httptest release server and a temporary executable.
type Options struct {
	BaseURL    string
	Repo       string
	Mirror     string
	Client     *http.Client
	Current    version.ReleaseVersion
	Platform   string
	Executable string
}

type cachedCheck struct {
	at       time.Time
	result   CheckResult
	manifest *Manifest
	asset    *Asset
}

// Manager owns update checks, the single in-flight update job and the
// process restart signal. There is deliberately at most one updater per
// process: two concurrent replacements of the same executable cannot be made
// safe.
type Manager struct {
	log    *slog.Logger
	client *http.Client

	baseURL string
	repo    string
	mirror  string

	current       version.ReleaseVersion
	platform      string
	executable    string
	supportReason string
	sourceErr     error

	applyMu        sync.Mutex
	checkMu        sync.Mutex
	mu             sync.Mutex
	cached         *cachedCheck
	state          State
	lastProgressAt time.Time
	restart        chan struct{}
}

// New builds a Manager from the default sources and the running binary.
func New(log *slog.Logger) *Manager {
	return NewWithOptions(log, Options{})
}

// NewWithOptions builds a Manager with explicit overrides, primarily for
// tests and for forks that set the source through environment variables.
func NewWithOptions(log *slog.Logger, opts Options) *Manager {
	if log == nil {
		log = slog.Default()
	}

	baseURL := strings.TrimSpace(opts.BaseURL)
	if baseURL == "" {
		baseURL = envOr("STARM_EDGE_UPDATE_BASE", defaultBaseURL)
	}
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = envOr("STARM_EDGE_UPDATE_REPO", defaultRepo)
	}
	mirror := strings.TrimSpace(opts.Mirror)
	if mirror == "" {
		mirror = strings.TrimSpace(os.Getenv("STARM_EDGE_UPDATE_MIRROR"))
	}

	current := opts.Current
	if current.Tag == "" {
		current = version.Current()
	}
	platform := strings.TrimSpace(opts.Platform)
	platformOK := platform != ""
	if platform == "" {
		platform, platformOK = version.PlatformKey(runtime.GOOS, runtime.GOARCH)
	}

	executable := strings.TrimSpace(opts.Executable)
	var executableErr error
	if executable == "" {
		executable, executableErr = CurrentExecutable()
	}

	manager := &Manager{
		log:        log,
		baseURL:    strings.TrimRight(baseURL, "/"),
		repo:       repo,
		mirror:     strings.TrimRight(mirror, "/"),
		current:    current,
		platform:   platform,
		executable: executable,
		restart:    make(chan struct{}, 1),
		state:      State{Phase: PhaseIdle},
	}

	switch {
	case !platformOK:
		manager.supportReason = "当前平台不支持自动更新"
	case executableErr != nil:
		manager.supportReason = "当前运行方式不支持自动更新"
	case isDevelopmentRuntime(executable):
		manager.supportReason = "当前运行方式不支持自动更新"
	}
	manager.sourceErr = manager.validateSource()

	if opts.Client != nil {
		manager.client = opts.Client
	} else {
		manager.client = &http.Client{}
	}
	if manager.client.CheckRedirect == nil {
		manager.client.CheckRedirect = manager.redirectPolicy
	}
	return manager
}

// Check returns the latest release and whether it is newer than the running
// build. Successful results are cached for 60 seconds; force bypasses the
// cache so a manual "check again" always reflects GitHub immediately.
func (m *Manager) Check(ctx context.Context, force bool) CheckResult {
	if ctx == nil {
		ctx = context.Background()
	}

	m.checkMu.Lock()
	defer m.checkMu.Unlock()

	m.mu.Lock()
	if !force && m.cached != nil && time.Since(m.cached.at) < checkCacheTTL {
		result := m.cached.result.clone()
		asset := m.cached.asset
		m.mu.Unlock()
		if result.Latest != nil && asset != nil {
			result.Latest.DownloadedBytes = m.partialBytes(*asset)
		}
		return result
	}
	m.mu.Unlock()

	result := m.baseCheckResult()
	if !result.Current.Supported {
		m.cache(result, nil, nil)
		return result
	}
	if err := m.sourceErr; err != nil {
		m.log.Warn("update source invalid", "error", err)
		result.Error = "检查失败"
		return result
	}

	manifest, err := m.fetchManifest(ctx)
	if err != nil {
		result.Error = checkErrorMessage(err)
		m.log.Warn("update check failed", "error", err)
		return result
	}

	latest, ok := version.ParseTag(manifest.Tag)
	if !ok {
		m.log.Warn("release tag invalid", "tag", manifest.Tag)
		result.Error = "检查失败"
		return result
	}
	asset := manifest.AssetFor(m.platform)
	result.Latest = &LatestInfo{
		Tag:         manifest.Tag,
		Version:     manifest.Version,
		PublishedAt: manifest.PublishedAt,
		HTMLURL:     m.releaseURL(manifest.Tag),
	}
	if asset != nil {
		result.Latest.AssetName = asset.Archive.Name
		result.Latest.AssetSize = asset.Archive.Size
		result.Latest.DownloadedBytes = m.partialBytes(*asset)
	}
	result.HasUpdate = version.IsNewer(latest, m.current)
	if result.HasUpdate && asset == nil {
		m.log.Warn("latest release has no matching asset", "tag", manifest.Tag, "platform", m.platform)
		result.Error = "检查失败"
	}
	m.cache(result, manifest, asset)
	return result
}

// State returns a copy of the progress snapshot. When a download stalls on a
// blocked socket read, the reported transfer rate decays smoothly to zero so
// the UI does not display a frozen speed from earlier packets.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := m.state.clone()
	if copied.Phase == PhaseDownloading && copied.Speed > 0 && !m.lastProgressAt.IsZero() {
		idle := nowTime().Sub(m.lastProgressAt)
		switch {
		case idle >= 3*time.Second:
			copied.Speed = 0
		case idle >= time.Second:
			copied.Speed = int64(math.Round(float64(copied.Speed) * math.Exp(-idle.Seconds())))
		}
	}
	return copied
}

// Restart reports a successful install that requires the process to restart.
func (m *Manager) Restart() <-chan struct{} { return m.restart }

func (m *Manager) baseCheckResult() CheckResult {
	supported := m.supportReason == ""
	return CheckResult{
		Current: CurrentInfo{
			Version:   m.current.Version,
			Release:   m.current.Tag,
			Platform:  m.platform,
			Supported: supported,
			PID:       os.Getpid(),
		},
		CheckedAt:   nowMillis(),
		ReleasesURL: m.releaseURL(""),
		Error:       m.supportReason,
	}
}

// checkErrorMessage deliberately exposes only two user-level outcomes. The
// concrete reason (missing manifest, HTTP status, JSON validation, proxy or TLS
// failure) is written to the server log instead of the console.
func checkErrorMessage(err error) string {
	if errors.Is(err, errGitHubOffline) {
		return "无法连接 GitHub"
	}
	return "检查失败"
}

func (m *Manager) cache(result CheckResult, manifest *Manifest, asset *Asset) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if result.Error != "" && result.Latest == nil {
		return
	}
	m.cached = &cachedCheck{at: time.Now(), result: result.clone(), manifest: manifest, asset: asset}
}

func (m *Manager) releaseURL(tag string) string {
	base := fmt.Sprintf("%s/%s/releases", m.baseURL, m.repo)
	if tag == "" {
		return base + "/latest"
	}
	return base + "/tag/" + url.PathEscape(tag)
}

func (m *Manager) fetchManifest(ctx context.Context) (*Manifest, error) {
	requestCtx, cancel := context.WithTimeout(ctx, manifestTimeout)
	defer cancel()

	endpoint := fmt.Sprintf("%s/%s/releases/latest/download/latest.json", m.baseURL, m.repo)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("无法创建更新检查请求")
	}
	req.Header.Set("User-Agent", userAgent+"/"+m.current.Version)

	resp, err := m.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: 检查更新超时", errGitHubOffline)
		}
		return nil, fmt.Errorf("%w: %v", errGitHubOffline, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("最新发布没有附带 latest.json")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("GitHub 拒绝访问（HTTP %d）", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("下载 latest.json 失败（HTTP %d）", resp.StatusCode)
	}
	if !m.trustedURL(resp.Request.URL.String()) {
		return nil, errors.New("更新清单地址不在允许的域名内")
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: 读取 latest.json 失败：%v", errGitHubOffline, err)
	}
	if len(raw) > maxManifestBytes {
		return nil, errors.New("latest.json 超过大小上限")
	}
	manifest, err := ParseManifest(raw)
	if err != nil {
		return nil, fmt.Errorf("更新清单不合法：%w", err)
	}
	return manifest, nil
}

func (m *Manager) validateSource() error {
	if _, err := normalizeSourceURL(m.baseURL, "STARM_EDGE_UPDATE_BASE"); err != nil {
		return err
	}
	if !repoPattern.MatchString(m.repo) || m.repo == "/" {
		return fmt.Errorf("更新仓库配置非法：%q（应形如 owner/name）", m.repo)
	}
	for _, part := range strings.Split(m.repo, "/") {
		if part == "." || part == ".." {
			return fmt.Errorf("更新仓库配置非法：%q", m.repo)
		}
	}
	if m.mirror != "" {
		if _, err := normalizeSourceURL(m.mirror, "STARM_EDGE_UPDATE_MIRROR"); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) redirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("下载重定向次数过多")
	}
	if !m.trustedURL(req.URL.String()) {
		return errors.New("下载地址不在允许的域名内，已中止")
	}
	return nil
}

func (m *Manager) trustedURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Hostname() == "" {
		return false
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "github.com" || strings.HasSuffix(host, ".githubusercontent.com") {
		return true
	}
	for _, source := range []string{m.baseURL, m.mirror} {
		if source == "" {
			continue
		}
		sourceURL, err := url.Parse(source)
		if err == nil && strings.EqualFold(sourceURL.Hostname(), host) {
			return true
		}
	}
	return false
}

func normalizeSourceURL(raw, label string) (string, error) {
	text := strings.TrimSpace(raw)
	parsed, err := url.Parse(text)
	if err != nil || parsed.Hostname() == "" {
		return "", fmt.Errorf("%s 配置非法：%q", label, raw)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%s 配置非法：%q", label, raw)
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return "", fmt.Errorf("%s 必须使用 https（本机回环可用 http）：%q", label, raw)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return strings.TrimRight(parsed.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	trimmed := strings.Trim(host, "[]")
	if strings.EqualFold(trimmed, "localhost") {
		return true
	}
	ip := net.ParseIP(trimmed)
	return ip != nil && ip.IsLoopback()
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
