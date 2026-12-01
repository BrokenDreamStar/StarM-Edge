package updater

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const updateTempPrefix = ".starm-edge-update-"

// CurrentExecutable returns the absolute, symlink-resolved path of the
// running binary. Updating the resolved target is important when the
// administrator starts StarM-Edge through /usr/local/bin or another symlink.
func CurrentExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	if absolute, err := filepath.Abs(executable); err == nil {
		executable = absolute
	}
	return executable, nil
}

// isDevelopmentRuntime detects the temporary binary produced by go run. That
// file disappears with the build directory, so replacing and re-execing it
// would not produce a usable server.
func isDevelopmentRuntime(path string) bool {
	normalized := filepath.ToSlash(path)
	return strings.Contains(normalized, "/go-build") ||
		strings.Contains(normalized, "/go-build@") ||
		strings.Contains(normalized, "/__debug_bin")
}

// installBinary replaces the target executable with the verified temporary
// file. Renaming the old file first works on both POSIX and Windows while the
// old process is still running; a failure after the backup is moved puts the
// original back so the installation directory is never left without a binary.
func installBinary(tempPath, targetPath string) error {
	if filepath.Clean(tempPath) == filepath.Clean(targetPath) {
		return errors.New("更新临时文件与目标文件相同")
	}

	mode := os.FileMode(0o755)
	if info, err := os.Stat(targetPath); err == nil {
		mode = info.Mode().Perm()
	}
	if mode == 0 {
		mode = 0o755
	}
	// The running binary must remain executable even if it was installed with
	// an unusual mode; add the owner execute bit without widening other bits.
	if mode&0o100 == 0 {
		mode |= 0o100
	}
	// chmod is best effort on Windows (only the read-only bit is meaningful).
	_ = os.Chmod(tempPath, mode)

	backup := targetPath + ".old"
	removeQuietly(backup)
	if err := os.Rename(targetPath, backup); err != nil {
		return fmt.Errorf("无法替换程序文件（%s）：%v。请检查运行用户对该目录的写权限", targetPath, err)
	}
	if err := os.Rename(tempPath, targetPath); err != nil {
		_ = os.Rename(backup, targetPath)
		return fmt.Errorf("写入新版本失败：%v", err)
	}
	syncDir(filepath.Dir(targetPath))
	return nil
}

// CleanupStaleFiles removes the rollback copy and abandoned download files
// after a new version has started successfully. A new version that cannot
// start never reaches this point, so its .old file stays available for manual
// recovery.
func CleanupStaleFiles(log *slog.Logger) {
	if log == nil {
		log = slog.Default()
	}
	executable, err := CurrentExecutable()
	if err != nil || isDevelopmentRuntime(executable) {
		return
	}

	backup := executable + ".old"
	if _, err := os.Stat(backup); err == nil {
		if err := os.Remove(backup); err != nil {
			log.Warn("remove update backup", "path", backup, "error", err)
		} else {
			log.Info("removed previous update backup", "path", backup)
		}
	}

	directory := filepath.Dir(executable)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), updateTempPrefix) {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		if err := os.Remove(path); err != nil {
			log.Warn("remove stale update file", "path", path, "error", err)
		}
	}
}

// Rollback restores the .old file left by a successful install. It is used
// only when re-exec fails, so the administrator can start a working binary
// again without downloading the previous release manually.
func Rollback() error {
	executable, err := CurrentExecutable()
	if err != nil {
		return err
	}
	backup := executable + ".old"
	if _, err := os.Stat(backup); err != nil {
		return fmt.Errorf("没有可回滚的备份：%w", err)
	}
	if err := os.Rename(backup, executable); err == nil {
		syncDir(filepath.Dir(executable))
		return nil
	}

	// Windows cannot rename over a running file; move the failed binary aside
	// first and only delete it after the backup is in place.
	failed := executable + ".failed"
	removeQuietly(failed)
	if err := os.Rename(executable, failed); err != nil {
		return fmt.Errorf("回滚失败：%w", err)
	}
	if err := os.Rename(backup, executable); err != nil {
		_ = os.Rename(failed, executable)
		return fmt.Errorf("回滚失败：%w", err)
	}
	removeQuietly(failed)
	syncDir(filepath.Dir(executable))
	return nil
}

func removeQuietly(path string) {
	_ = os.Remove(path)
}

func syncDir(directory string) {
	file, err := os.Open(directory)
	if err != nil {
		return
	}
	_ = file.Sync()
	_ = file.Close()
}
