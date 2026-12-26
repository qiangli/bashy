//go:build windows

package agentos

import (
	"os"
	"os/exec"
)

func sigtermSignals() []os.Signal { return nil }

func sigtermExitCode() int { return 0 }

func configureOptionalChildCancel(_ *exec.Cmd) {}
