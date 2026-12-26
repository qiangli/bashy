//go:build windows

package agentos

import (
	"context"
	"os/exec"
)

func sigtermExitCode() int { return 0 }

func signalOptionalChildReady() {}

func dropOptionalChildReady() {}

func startOptionalChildSignalForward(_ *exec.Cmd) (func(), func() bool, func()) {
	return func() {}, func() bool { return false }, func() {}
}

func optionalChildContext(parent context.Context) (context.Context, func() bool, func()) {
	return parent, func() bool { return false }, func() {}
}
