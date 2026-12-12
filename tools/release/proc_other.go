//go:build !linux && !darwin

package main

import (
	"os"
	"os/exec"
	"time"
)

func newSession(cmd *exec.Cmd)     {}
func terminateGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }
func killGroup(cmd *exec.Cmd)      { _ = cmd.Process.Kill() }

func exitStatus(e *exec.ExitError) int { return e.ExitCode() }

func accessTime(fi os.FileInfo) time.Time { return fi.ModTime() }

func lutimes(path string, atime, mtime time.Time) error {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	return os.Chtimes(path, atime, mtime)
}
