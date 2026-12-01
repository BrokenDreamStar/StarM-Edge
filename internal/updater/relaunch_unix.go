//go:build !windows

package updater

import (
	"os"
	"syscall"
)

// Relaunch replaces the current process image with the newly installed
// binary. Keeping the same PID means systemd, launchd or a terminal session
// still supervises the server, and active listeners are gone before the new
// image binds them. It only returns on failure.
func Relaunch() error {
	executable, err := CurrentExecutable()
	if err != nil {
		return err
	}
	args := append([]string{executable}, os.Args[1:]...)
	return syscall.Exec(executable, args, os.Environ())
}

// HandleRestartHelper is only needed on Windows; Unix restarts in place.
func HandleRestartHelper() bool { return false }
