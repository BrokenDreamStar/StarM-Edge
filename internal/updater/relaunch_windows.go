//go:build windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	helperEnv       = "STARM_EDGE_UPDATE_HELPER"
	helperPIDEnv    = "STARM_EDGE_UPDATE_PARENT_PID"
	createNewGroup  = 0x00000200
	detachedProcess = 0x00000008
)

// Relaunch starts a detached helper copy of the new binary. Windows cannot
// replace a running executable in place, and the new server cannot bind the
// same ports while the old process is still alive, so the helper waits for
// this process to exit before starting the real server.
func Relaunch() error {
	executable, err := CurrentExecutable()
	if err != nil {
		return err
	}
	command := exec.Command(executable, os.Args[1:]...)
	command.Dir = currentDir()
	command.Env = append(childEnv(), helperEnv+"=1", helperPIDEnv+"="+strconv.Itoa(os.Getpid()))
	command.Stdin = nil
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewGroup | detachedProcess,
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("无法启动更新重启进程：%w", err)
	}
	return nil
}

// HandleRestartHelper must be called before configuration parsing. It waits
// for the old server to release its ports, then starts the new server and
// lets the helper exit.
func HandleRestartHelper() bool {
	if strings.TrimSpace(os.Getenv(helperEnv)) != "1" {
		return false
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(os.Getenv(helperPIDEnv))); err == nil && pid > 0 {
		handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
		if err == nil {
			_, _ = windows.WaitForSingleObject(handle, windows.INFINITE)
			_ = windows.CloseHandle(handle)
		}
	}

	executable, err := CurrentExecutable()
	if err != nil {
		os.Exit(1)
	}
	command := exec.Command(executable, os.Args[1:]...)
	command.Dir = currentDir()
	command.Env = childEnv()
	command.Stdin = nil
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewGroup | detachedProcess,
	}
	if err := command.Start(); err != nil {
		os.Exit(1)
	}
	return true
}

func childEnv() []string {
	out := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		name := entry
		if index := strings.IndexByte(entry, '='); index >= 0 {
			name = entry[:index]
		}
		if strings.EqualFold(name, helperEnv) || strings.EqualFold(name, helperPIDEnv) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func currentDir() string {
	directory, err := os.Getwd()
	if err != nil {
		return ""
	}
	return directory
}
