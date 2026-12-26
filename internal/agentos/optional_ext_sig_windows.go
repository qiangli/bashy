//go:build windows

package agentos

import (
	"context"
	"os/exec"
)

const optionalReadyFDEnv = "BASHY_OPTIONAL_READY_FD"

func sigtermExitCode() int { return 0 }

func signalOptionalChildReady() {}

func startOptionalChildSignalForward(_ *exec.Cmd) (func(), func() bool, func()) {
	return func() {}, func() bool { return false }, func() {}
}

func optionalChildContext(parent context.Context) (context.Context, func() bool, func()) {
	return parent, func() bool { return false }, func() {}
}
