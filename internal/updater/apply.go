package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
)

var (
	restartDelay         = 300 * time.Millisecond
	retryBackoff         = 500 * time.Millisecond
	downloadStallTimeout = 45 * time.Second
	maxStallRetries      = 3
	maxDownloadAttempts  = 8
)

// Apply starts downloading and installing the given release. It validates the
// target against the same check result the browser saw, then returns
// immediately; download progress is exposed through State. The last observable
// phase in the old process is "restarting".
func (m *Manager) Apply(tag string) (State, error) {
	if m.supportReason != "" {
		return m.State(), errors.New(m.supportReason)
	}
	if m.sourceErr != nil {
		return m.State(), m.sourceErr
	}
	parsed, ok := version.ParseTag(tag)
	if !ok {
		return m.State(), errors.New("目标版本号无效")
	}
	target := parsed.Tag

	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	if current := m.State(); current.active() {
		return current, errors.New("已有更新任务在进行中，请等待它完成")
	}

	result := m.Check(context.Background(), false)
	if result.Latest == nil || result.Latest.Tag != target {
		result = m.Check(context.Background(), true)
	}
	if result.Latest == nil || result.Latest.Tag != target {
		if result.Error != "" {
			return m.State(), errors.New(result.Error)
		}
		return m.State(), errors.New("目标版本已不是最新发布，请重新检查更新")
	}
	if !result.HasUpdate {
		return m.State(), errors.New("当前已是最新版本")
	}

	m.mu.Lock()
	cached := m.cached
	m.mu.Unlock()
	if cached == nil || cached.manifest == nil || cached.asset == nil || cached.manifest.Tag != target {
		return m.State(), errors.New("该版本没有适用于当前平台的安装包")
	}

	asset := *cached.asset
	partial := m.partialBytes(asset)
	state := State{
		Phase:       PhaseDownloading,
		Tag:         target,
		Received:    partial,
		Total:       int64Ptr(asset.Archive.Size),
		Resumed:     partial > 0,
		ResumedFrom: partial,
		StartedAt:   nowMillis(),
	}
	m.setState(state)
	m.log.Warn("update started",
		"tag", target,
		"archive", asset.Archive.Name,
		"size", asset.Archive.Size,
		"resumed_from", partial,
	)

	go m.runApply(target, asset)
	return state, nil
}

func (m *Manager) runApply(tag string, asset Asset) {
	archivePath, err := m.downloadArchive(tag, asset)
	if err != nil {
		m.fail(tag, asset, err)
		return
	}

	m.setPhase(PhaseVerifying, tag, asset)
	binaryPath, err := m.extractExecutable(archivePath, asset)
	// Once the verified archive has been unpacked (or proved unreadable),
	// remove the temporary archive before either installing or reporting error.
	removeQuietly(archivePath)
	if err != nil {
		m.fail(tag, asset, err)
		return
	}

	m.setPhase(PhaseInstalling, tag, asset)
	if err := installBinary(binaryPath, m.executable); err != nil {
		removeQuietly(binaryPath)
		m.fail(tag, asset, err)
		return
	}

	m.setPhase(PhaseRestarting, tag, asset)
	m.log.Warn("update installed, restarting", "tag", tag, "executable", m.executable)
	// Give the apply response time to leave the server before shutdown begins.
	time.Sleep(restartDelay)
	select {
	case m.restart <- struct{}{}:
	default:
	}
}

func (m *Manager) fail(tag string, asset Asset, err error) {
	partial := m.partialBytes(asset)
	m.mu.Lock()
	state := m.state.clone()
	state.Phase = PhaseError
	state.Tag = tag
	state.Received = partial
	state.Speed = 0
	if partial == 0 {
		state.Resumed = false
		state.ResumedFrom = 0
	}
	if state.Total == nil && asset.Archive.Size > 0 {
		state.Total = int64Ptr(asset.Archive.Size)
	}
	state.Error = err.Error()
	m.lastProgressAt = time.Time{}
	m.state = state
	m.mu.Unlock()
	m.log.Error("update failed", "tag", tag, "received", partial, "error", err)
}

func (m *Manager) setState(state State) {
	m.mu.Lock()
	m.state = state
	if state.Phase == PhaseDownloading {
		m.lastProgressAt = nowTime()
	} else {
		m.lastProgressAt = time.Time{}
	}
	m.mu.Unlock()
}

func (m *Manager) setPhase(phase, tag string, asset Asset) {
	m.mu.Lock()
	startedAt := m.state.StartedAt
	resumed := m.state.Resumed
	resumedFrom := m.state.ResumedFrom
	m.state = State{
		Phase:       phase,
		Tag:         tag,
		Received:    asset.Archive.Size,
		Total:       int64Ptr(asset.Archive.Size),
		Speed:       0,
		Resumed:     resumed,
		ResumedFrom: resumedFrom,
		StartedAt:   startedAt,
	}
	m.lastProgressAt = time.Time{}
	m.mu.Unlock()
}

func (m *Manager) setDownloadProgress(tag string, received, total, speed int64, resumed bool, resumedFrom int64) {
	m.mu.Lock()
	state := m.state.clone()
	advanced := received > state.Received || m.lastProgressAt.IsZero()
	state.Phase = PhaseDownloading
	state.Tag = tag
	state.Received = received
	state.Total = int64Ptr(total)
	state.Speed = max(0, speed)
	state.Resumed = resumed
	state.ResumedFrom = resumedFrom
	m.state = state
	if advanced && speed > 0 {
		m.lastProgressAt = nowTime()
	} else if speed == 0 {
		m.lastProgressAt = time.Time{}
	}
	m.mu.Unlock()
}

func (m *Manager) downloadURL(tag string, asset Asset) string {
	original := fmt.Sprintf("%s/%s/releases/download/%s/%s",
		m.baseURL, m.repo, url.PathEscape(tag), asset.Archive.Name)
	if m.mirror != "" {
		return m.mirror + original
	}
	return original
}

func archivePartName(asset Asset) string {
	digest := strings.ToLower(strings.TrimSpace(asset.Archive.SHA256))
	if len(digest) > 24 {
		digest = digest[:24]
	}
	if digest == "" {
		digest = "archive"
	}
	return updateTempPrefix + digest + ".part"
}

func (m *Manager) archivePartPath(asset Asset) string {
	return filepath.Join(filepath.Dir(m.executable), archivePartName(asset))
}

func (m *Manager) partialBytes(asset Asset) int64 {
	if m.executable == "" || asset.Archive.Size <= 0 {
		return 0
	}
	info, err := os.Stat(m.archivePartPath(asset))
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	size := info.Size()
	if size <= 0 || size > asset.Archive.Size {
		return 0
	}
	return size
}

func (m *Manager) cleanupOtherTempFiles(keepName string) {
	if m.executable == "" {
		return
	}
	directory := filepath.Dir(m.executable)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, updateTempPrefix) || name == keepName {
			continue
		}
		removeQuietly(filepath.Join(directory, name))
	}
}

type speedMeter struct {
	startAt     time.Time
	startBytes  int64
	sampleAt    time.Time
	sampleBytes int64
	smoothed    float64
}

func newSpeedMeter(now time.Time, initialBytes int64) *speedMeter {
	return &speedMeter{
		startAt:     now,
		startBytes:  initialBytes,
		sampleAt:    now,
		sampleBytes: initialBytes,
	}
}

func (s *speedMeter) observe(now time.Time, received int64) bool {
	dt := now.Sub(s.sampleAt).Seconds()
	minWindow := progressInterval.Seconds()
	if s.smoothed <= 0 {
		minWindow = 0.05
	}
	if dt < minWindow {
		return false
	}
	delta := received - s.sampleBytes
	if dt > 0 && delta >= 0 {
		inst := float64(delta) / dt
		if s.smoothed <= 0 {
			s.smoothed = inst
		} else {
			alpha := 1 - math.Exp(-dt)
			s.smoothed = s.smoothed*(1-alpha) + inst*alpha
		}
	}
	s.sampleAt = now
	s.sampleBytes = received
	return true
}

func (s *speedMeter) finish(now time.Time, received int64) int64 {
	if s.smoothed <= 0 && received > s.startBytes {
		dt := math.Max(now.Sub(s.startAt).Seconds(), 0.001)
		s.smoothed = float64(received-s.startBytes) / dt
		return s.currentBPS()
	}
	if delta := received - s.sampleBytes; delta > 0 {
		if dt := now.Sub(s.sampleAt).Seconds(); dt >= 0.05 {
			inst := float64(delta) / dt
			alpha := 1 - math.Exp(-dt)
			s.smoothed = s.smoothed*(1-alpha) + inst*alpha
		}
	}
	return s.currentBPS()
}

func (s *speedMeter) currentBPS() int64 {
	if s.smoothed <= 0 || math.IsNaN(s.smoothed) || math.IsInf(s.smoothed, 0) {
		return 0
	}
	return int64(math.Round(s.smoothed))
}

type attemptOutcome struct {
	offset            int64
	etag              string
	resumed           bool
	resumedFrom       int64
	done              bool
	sliceComplete     bool
	resetWithoutRange bool
	retryable         bool
	deletePart        bool
	err               error
}

func (m *Manager) downloadArchive(tag string, asset Asset) (string, error) {
	if asset.Archive.Size <= 0 || asset.Archive.Size > maxArchiveSize {
		return "", errors.New("安装包大小超出允许范围，已中止")
	}
	expected := asset.Archive.Size
	partPath := m.archivePartPath(asset)
	m.cleanupOtherTempFiles(filepath.Base(partPath))

	file, err := os.OpenFile(partPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", fmt.Errorf("无法在程序目录创建更新临时文件（请检查目录写权限）：%w", err)
	}
	closed := false
	deletePart := false
	defer func() {
		if !closed {
			_ = file.Close()
		}
		if deletePart {
			removeQuietly(partPath)
		}
	}()

	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("读取更新临时文件状态失败：%w", err)
	}
	offset := info.Size()
	if offset > expected {
		if err := resetFile(file); err != nil {
			return "", fmt.Errorf("重置更新临时文件失败：%w", err)
		}
		offset = 0
	} else if offset == expected {
		ok, err := verifyFileSHA256(file, expected, asset.Archive.SHA256)
		if err == nil && ok {
			m.setDownloadProgress(tag, expected, expected, 0, true, expected)
			closed = true
			if err := file.Close(); err != nil {
				return "", fmt.Errorf("写入更新临时文件失败：%w", err)
			}
			return partPath, nil
		}
		if err := resetFile(file); err != nil {
			return "", fmt.Errorf("重置更新临时文件失败：%w", err)
		}
		offset = 0
	}

	resumed := offset > 0
	resumedFrom := offset
	etag := ""
	rangeFallbackUsed := false
	retryImmediate := false
	stallFailures := 0

	requestCtx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
	defer cancel()

	m.setDownloadProgress(tag, offset, expected, 0, resumed, resumedFrom)

	for attempt := 0; attempt < maxDownloadAttempts; attempt++ {
		if attempt > 0 && !retryImmediate {
			backoff := retryBackoff * time.Duration(1<<min(max(stallFailures-1, 0), 3))
			select {
			case <-time.After(backoff):
			case <-requestCtx.Done():
				_ = file.Sync()
				return "", errors.New("下载安装包超时，请检查网络后重试")
			}
		}
		retryImmediate = false

		outcome := m.downloadAttempt(
			requestCtx,
			file,
			tag,
			asset,
			offset,
			expected,
			etag,
			resumed,
			resumedFrom,
			!rangeFallbackUsed,
		)
		if outcome.resetWithoutRange {
			if err := resetFile(file); err != nil {
				return "", fmt.Errorf("重置更新临时文件失败：%w", err)
			}
			offset = 0
			etag = ""
			resumed = false
			resumedFrom = 0
			rangeFallbackUsed = true
			retryImmediate = true
			m.setDownloadProgress(tag, 0, expected, 0, false, 0)
			continue
		}

		madeProgress := outcome.offset > offset
		offset = outcome.offset
		etag = outcome.etag
		resumed = outcome.resumed
		resumedFrom = outcome.resumedFrom

		if outcome.done {
			break
		}
		if outcome.sliceComplete && offset < expected {
			stallFailures = 0
			retryImmediate = true
			continue
		}
		if outcome.deletePart {
			deletePart = true
			return "", outcome.err
		}
		if !outcome.retryable {
			_ = file.Sync()
			return "", outcome.err
		}

		m.setDownloadProgress(tag, offset, expected, 0, resumed, resumedFrom)
		if madeProgress {
			stallFailures = 0
		} else {
			stallFailures++
		}
		if stallFailures > maxStallRetries || attempt == maxDownloadAttempts-1 {
			_ = file.Sync()
			m.log.Warn("download interrupted, keeping partial archive for resume",
				"tag", tag,
				"received", offset,
				"expected", expected,
				"error", outcome.err,
			)
			return "", outcome.err
		}
		m.log.Warn("download interrupted, resuming with HTTP Range",
			"tag", tag,
			"offset", offset,
			"expected", expected,
			"attempt", attempt+1,
			"error", outcome.err,
		)
	}

	if offset != expected {
		_ = file.Sync()
		return "", fmt.Errorf("安装包不完整：应为 %d 字节，实际 %d 字节", expected, offset)
	}

	ok, err := verifyFileSHA256(file, expected, asset.Archive.SHA256)
	if err != nil {
		return "", fmt.Errorf("校验更新临时文件失败：%w", err)
	}
	if !ok {
		deletePart = true
		return "", errors.New("安装包校验失败（sha256 不匹配），已放弃安装")
	}
	if err := file.Sync(); err != nil {
		return "", fmt.Errorf("写入更新临时文件失败：%w", err)
	}
	closed = true
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("写入更新临时文件失败：%w", err)
	}
	return partPath, nil
}

func (m *Manager) downloadAttempt(
	parentCtx context.Context,
	file *os.File,
	tag string,
	asset Asset,
	offset, expected int64,
	etag string,
	resumed bool,
	resumedFrom int64,
	allowRange bool,
) attemptOutcome {
	base := attemptOutcome{
		offset:      offset,
		etag:        etag,
		resumed:     resumed,
		resumedFrom: resumedFrom,
	}

	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		base.err = fmt.Errorf("定位更新临时文件失败：%w", err)
		return base
	}

	attemptCtx, attemptCancel := context.WithCancel(parentCtx)
	defer attemptCancel()

	stallTimer := time.AfterFunc(downloadStallTimeout, attemptCancel)
	defer stallTimer.Stop()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, m.downloadURL(tag, asset), nil)
	if err != nil {
		base.err = errors.New("无法创建安装包下载请求")
		return base
	}
	req.Header.Set("User-Agent", userAgent+"/"+m.current.Version)
	req.Header.Set("Accept-Encoding", "identity")
	requestedRange := allowRange && offset > 0
	if requestedRange {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		if etag != "" {
			req.Header.Set("If-Range", etag)
		}
	}

	resp, err := m.client.Do(req)
	if err != nil {
		if errors.Is(parentCtx.Err(), context.DeadlineExceeded) {
			base.err = errors.New("下载安装包超时，请检查网络后重试")
			return base
		}
		if isRedirectPolicyError(err) {
			base.err = unwrapURLPolicyError(err)
			return base
		}
		m.log.Warn("download update archive request failed", "offset", offset, "error", err)
		base.retryable = true
		if offset > 0 {
			base.err = errors.New("下载安装包中断，请检查网络后重试")
		} else {
			base.err = errors.New("无法连接 GitHub 下载安装包，请检查网络后重试")
		}
		return base
	}
	defer resp.Body.Close()
	stallTimer.Reset(downloadStallTimeout)

	if !m.trustedURL(resp.Request.URL.String()) {
		base.err = errors.New("下载地址不在允许的域名内，已中止")
		return base
	}

	targetEnd := expected
	switch resp.StatusCode {
	case http.StatusPartialContent:
		rangeEnd, ok := parseValidContentRange(resp.Header.Get("Content-Range"), offset, expected)
		if !ok || (resp.ContentLength >= 0 && resp.ContentLength != rangeEnd-offset+1) {
			if requestedRange {
				base.resetWithoutRange = true
				return base
			}
			base.err = errors.New("下载服务器返回的分片范围无效，已中止")
			return base
		}
		targetEnd = rangeEnd + 1
		if offset > 0 && !base.resumed {
			base.resumed = true
			base.resumedFrom = offset
		}
		if headerETag := strongETag(resp.Header.Get("ETag")); headerETag != "" {
			base.etag = headerETag
		}

	case http.StatusOK:
		if offset > 0 {
			if err := resetFile(file); err != nil {
				base.err = fmt.Errorf("重置更新临时文件失败：%w", err)
				return base
			}
			offset = 0
			base.offset = 0
			base.resumed = false
			base.resumedFrom = 0
		}
		if resp.ContentLength >= 0 && resp.ContentLength != expected {
			base.deletePart = true
			base.err = fmt.Errorf("安装包不完整：应为 %d 字节，实际 %d 字节", expected, resp.ContentLength)
			return base
		}
		if headerETag := strongETag(resp.Header.Get("ETag")); headerETag != "" {
			base.etag = headerETag
		}

	case http.StatusRequestedRangeNotSatisfiable:
		if requestedRange {
			base.resetWithoutRange = true
			return base
		}
		base.err = fmt.Errorf("下载安装包失败（HTTP %d）", resp.StatusCode)
		return base

	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		base.retryable = true
		base.err = fmt.Errorf("下载安装包失败（HTTP %d）", resp.StatusCode)
		return base

	default:
		if resp.StatusCode >= http.StatusInternalServerError {
			base.retryable = true
		}
		base.err = fmt.Errorf("下载安装包失败（HTTP %d）", resp.StatusCode)
		return base
	}

	now := nowTime()
	meter := newSpeedMeter(now, offset)
	received := offset
	lastEmit := now
	m.setDownloadProgress(tag, received, expected, 0, base.resumed, base.resumedFrom)

	buffer := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			stallTimer.Reset(downloadStallTimeout)
			if received+int64(n) > targetEnd || received+int64(n) > expected {
				base.deletePart = true
				base.err = errors.New("安装包超过清单声明的大小，已中止")
				return base
			}
			if _, writeErr := file.Write(buffer[:n]); writeErr != nil {
				base.offset = received
				base.err = fmt.Errorf("写入更新临时文件失败：%w", writeErr)
				return base
			}
			received += int64(n)
			base.offset = received
			tick := nowTime()
			firstChunk := received == offset+int64(n)
			sampled := meter.observe(tick, received)
			if firstChunk || sampled || tick.Sub(lastEmit) >= progressInterval {
				lastEmit = tick
				m.setDownloadProgress(tag, received, expected, meter.currentBPS(), base.resumed, base.resumedFrom)
			}
		}
		if readErr == io.EOF {
			if received == expected {
				finalSpeed := meter.finish(nowTime(), received)
				m.setDownloadProgress(tag, received, expected, finalSpeed, base.resumed, base.resumedFrom)
				base.done = true
				return base
			}
			if received == targetEnd && targetEnd < expected {
				finalSpeed := meter.finish(nowTime(), received)
				m.setDownloadProgress(tag, received, expected, finalSpeed, base.resumed, base.resumedFrom)
				base.sliceComplete = true
				return base
			}
			_ = file.Sync()
			base.retryable = true
			base.err = fmt.Errorf("安装包不完整：应为 %d 字节，实际 %d 字节", expected, received)
			return base
		}
		if readErr != nil {
			_ = file.Sync()
			if errors.Is(parentCtx.Err(), context.DeadlineExceeded) {
				base.err = errors.New("下载安装包超时，请检查网络后重试")
				return base
			}
			base.retryable = true
			base.err = errors.New("下载安装包中断，请检查网络后重试")
			return base
		}
	}
}

func resetFile(file *os.File) error {
	if err := file.Truncate(0); err != nil {
		return err
	}
	_, err := file.Seek(0, io.SeekStart)
	return err
}

func verifyFileSHA256(file *os.File, expectedSize int64, expectedHex string) (bool, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	hasher := sha256.New()
	n, err := io.Copy(hasher, io.LimitReader(file, expectedSize+1))
	if err != nil {
		return false, err
	}
	if n != expectedSize {
		return false, nil
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	return strings.EqualFold(digest, expectedHex), nil
}

// parseValidContentRange validates an HTTP 206 Content-Range header against
// the requested start offset and expected archive size, returning the
// inclusive end byte of the response slice.
func parseValidContentRange(raw string, expectedStart, expectedTotal int64) (int64, bool) {
	text := strings.TrimSpace(raw)
	if len(text) < 6 || !strings.EqualFold(text[:6], "bytes ") {
		return 0, false
	}
	spec := strings.TrimSpace(text[6:])
	rangePart, totalPart, ok := strings.Cut(spec, "/")
	if !ok {
		return 0, false
	}
	startText, endText, ok := strings.Cut(strings.TrimSpace(rangePart), "-")
	if !ok {
		return 0, false
	}
	start, err := strconv.ParseInt(strings.TrimSpace(startText), 10, 64)
	if err != nil || start != expectedStart {
		return 0, false
	}
	end, err := strconv.ParseInt(strings.TrimSpace(endText), 10, 64)
	if err != nil || end < start || end >= expectedTotal {
		return 0, false
	}
	totalPart = strings.TrimSpace(totalPart)
	if totalPart != "*" {
		total, err := strconv.ParseInt(totalPart, 10, 64)
		if err != nil || total != expectedTotal {
			return 0, false
		}
	}
	return end, true
}

func strongETag(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "W/") || strings.HasPrefix(trimmed, "w/") {
		return ""
	}
	return trimmed
}

func isRedirectPolicyError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "允许的域名") || strings.Contains(msg, "重定向次数过多")
}

func unwrapURLPolicyError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return urlErr.Err
	}
	return err
}

func (m *Manager) extractExecutable(archivePath string, asset Asset) (string, error) {
	if asset.Archive.Kind == "zip" {
		return m.extractZip(archivePath, asset)
	}
	return m.extractTarGz(archivePath, asset)
}

func (m *Manager) extractTarGz(archivePath string, asset Asset) (string, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return "", fmt.Errorf("打开安装包失败：%w", err)
	}
	defer file.Close()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return "", fmt.Errorf("安装包不是合法的 tar.gz：%w", err)
	}
	defer gzipReader.Close()

	reader := tar.NewReader(gzipReader)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("读取安装包失败：%w", err)
		}
		if header.Name != asset.Name {
			continue
		}
		if !header.FileInfo().Mode().IsRegular() {
			return "", fmt.Errorf("安装包中的 %s 不是普通文件", asset.Name)
		}
		return m.writeExecutable(reader, asset)
	}
	return "", fmt.Errorf("安装包里没有找到 %s", asset.Name)
}

func (m *Manager) extractZip(archivePath string, asset Asset) (string, error) {
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("安装包不是合法的 zip：%w", err)
	}
	defer archive.Close()

	for _, file := range archive.File {
		if file.Name != asset.Name || file.FileInfo().IsDir() {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return "", fmt.Errorf("读取安装包失败：%w", err)
		}
		path, err := m.writeExecutable(reader, asset)
		_ = reader.Close()
		return path, err
	}
	return "", fmt.Errorf("安装包里没有找到 %s", asset.Name)
}

func (m *Manager) writeExecutable(source io.Reader, asset Asset) (string, error) {
	if asset.Size > maxExecutableSize {
		return "", errors.New("可执行文件超过大小上限，已中止")
	}
	directory := filepath.Dir(m.executable)
	file, err := os.CreateTemp(directory, ".starm-edge-update-*.bin")
	if err != nil {
		return "", fmt.Errorf("无法在程序目录创建更新临时文件（请检查目录写权限）：%w", err)
	}
	path := file.Name()
	success := false
	defer func() {
		_ = file.Close()
		if !success {
			_ = os.Remove(path)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hasher), io.LimitReader(source, asset.Size+1))
	if err != nil {
		return "", fmt.Errorf("解压可执行文件失败：%w", err)
	}
	if written != asset.Size {
		return "", fmt.Errorf("可执行文件不完整：应为 %d 字节，实际 %d 字节", asset.Size, written)
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(digest, asset.SHA256) {
		return "", errors.New("可执行文件校验失败（sha256 不匹配），已放弃安装")
	}
	if err := file.Chmod(0o755); err != nil {
		return "", fmt.Errorf("设置可执行权限失败：%w", err)
	}
	if err := file.Sync(); err != nil {
		return "", fmt.Errorf("写入更新临时文件失败：%w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("写入更新临时文件失败：%w", err)
	}
	if err := assertExecutableHeader(path, m.platform); err != nil {
		return "", err
	}
	success = true
	return path, nil
}

func assertExecutableHeader(path, platform string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("读取可执行文件失败：%w", err)
	}
	defer file.Close()

	head := make([]byte, 4)
	if _, err := io.ReadFull(file, head); err != nil {
		return errors.New("下载的文件不是当前平台的可执行程序（可能被代理或镜像替换），已放弃安装")
	}
	hexHead := hex.EncodeToString(head)
	switch {
	case strings.HasPrefix(platform, "linux-"):
		if hexHead == "7f454c46" {
			return nil
		}
	case strings.HasPrefix(platform, "darwin-"):
		switch hexHead {
		case "cffaedfe", "feedfacf", "cefaedfe", "feedface", "cafebabe", "bebafeca", "cafebabf", "bfbafeca":
			return nil
		}
	case strings.HasPrefix(platform, "windows-"):
		if strings.HasPrefix(hexHead, "4d5a") {
			return nil
		}
	}
	return errors.New("下载的文件不是当前平台的可执行程序（可能被代理或镜像替换），已放弃安装")
}
