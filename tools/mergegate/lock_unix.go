//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// lockFile takes an exclusive advisory lock that the kernel drops when this
// process ends, so a crashed gate never leaves a stale lock behind.
func lockFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("gate lock: %w\n  fix: make %s writable", err, path)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, fmt.Errorf("%w: another process holds %s", ErrBusy, path)
	}
	return func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}, nil
}

// ownGroup starts the gate in its own process group and ends the whole
// group when the gate is cancelled, so a timed-out gate leaves no engine
// client or build behind.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
