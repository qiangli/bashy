//go:build !windows

package agentos

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func sigtermSignals() []os.Signal { return []os.Signal{syscall.SIGTERM} }

func sigtermExitCode() int { return 128 + int(syscall.SIGTERM) }

func configureOptionalChildCancel(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return cmd.Process.Signal(syscall.SIGTERM)
	}
	cmd.WaitDelay = 5 * time.Second
}
