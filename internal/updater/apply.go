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
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
)

var restartDelay = 300 * time.Millisecond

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
	state := State{
		Phase:     PhaseDownloading,
		Tag:       target,
		Total:     int64Ptr(asset.Archive.Size),
		StartedAt: nowMillis(),
	}
	m.setState(state)
	m.log.Warn("update started", "tag", target, "archive", asset.Archive.Name, "size", asset.Archive.Size)

	go m.runApply(target, asset)
	return state, nil
}

func (m *Manager) runApply(tag string, asset Asset) {
	archivePath := ""
	binaryPath := ""
	defer func() {
		if archivePath != "" {
			removeQuietly(archivePath)
		}
		if binaryPath != "" {
			removeQuietly(binaryPath)
		}
	}()

	var err error
	archivePath, err = m.downloadArchive(tag, asset)
	if err != nil {
		m.fail(tag, asset, err)
		return
	}

	m.setPhase(PhaseVerifying, tag, asset)
	binaryPath, err = m.extractExecutable(archivePath, asset)
	if err != nil {
		m.fail(tag, asset, err)
		return
	}

	m.setPhase(PhaseInstalling, tag, asset)
	if err := installBinary(binaryPath, m.executable); err != nil {
		m.fail(tag, asset, err)
		return
	}
	binaryPath = ""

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
	m.mu.Lock()
	state := m.state.clone()
	state.Phase = PhaseError
	state.Tag = tag
	if state.Total == nil && asset.Archive.Size > 0 {
		state.Total = int64Ptr(asset.Archive.Size)
	}
	state.Error = err.Error()
	m.state = state
	m.mu.Unlock()
	m.log.Error("update failed", "tag", tag, "error", err)
}

func (m *Manager) setState(state State) {
	m.mu.Lock()
	m.state = state
	m.mu.Unlock()
}

func (m *Manager) setPhase(phase, tag string, asset Asset) {
	state := State{
		Phase:     phase,
		Tag:       tag,
		Total:     int64Ptr(asset.Archive.Size),
		StartedAt: m.State().StartedAt,
	}
	m.setState(state)
}

func (m *Manager) setProgress(tag string, received, total int64) {
	m.mu.Lock()
	state := m.state.clone()
	state.Phase = PhaseDownloading
	state.Tag = tag
	state.Received = received
	state.Total = int64Ptr(total)
	m.state = state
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

func (m *Manager) downloadArchive(tag string, asset Asset) (string, error) {
	if asset.Archive.Size <= 0 || asset.Archive.Size > maxArchiveSize {
		return "", errors.New("安装包大小超出允许范围，已中止")
	}
	directory := filepath.Dir(m.executable)
	file, err := os.CreateTemp(directory, ".starm-edge-update-*.part")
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

	requestCtx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, m.downloadURL(tag, asset), nil)
	if err != nil {
		return "", errors.New("无法创建安装包下载请求")
	}
	req.Header.Set("User-Agent", userAgent+"/"+m.current.Version)

	resp, err := m.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
			return "", errors.New("下载安装包超时，请检查网络后重试")
		}
		m.log.Warn("download update archive", "error", err)
		return "", errors.New("无法连接 GitHub 下载安装包，请检查网络后重试")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载安装包失败（HTTP %d）", resp.StatusCode)
	}
	if !m.trustedURL(resp.Request.URL.String()) {
		return "", errors.New("下载地址不在允许的域名内，已中止")
	}

	expected := asset.Archive.Size
	total := expected
	m.setProgress(tag, 0, total)

	hasher := sha256.New()
	buffer := make([]byte, 64*1024)
	var received int64
	lastEmit := time.Now()
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			if received+int64(n) > expected {
				return "", errors.New("安装包超过清单声明的大小，已中止")
			}
			if _, writeErr := file.Write(buffer[:n]); writeErr != nil {
				return "", fmt.Errorf("写入更新临时文件失败：%w", writeErr)
			}
			_, _ = hasher.Write(buffer[:n])
			received += int64(n)
			if time.Since(lastEmit) >= progressInterval {
				lastEmit = time.Now()
				m.setProgress(tag, received, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", errors.New("下载安装包中断，请检查网络后重试")
		}
	}
	m.setProgress(tag, received, total)

	if received != expected {
		return "", fmt.Errorf("安装包不完整：应为 %d 字节，实际 %d 字节", expected, received)
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(digest, asset.Archive.SHA256) {
		return "", errors.New("安装包校验失败（sha256 不匹配），已放弃安装")
	}
	if err := file.Sync(); err != nil {
		return "", fmt.Errorf("写入更新临时文件失败：%w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("写入更新临时文件失败：%w", err)
	}
	success = true
	return path, nil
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
