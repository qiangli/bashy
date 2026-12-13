// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package adapter

import (
	"os/exec"

	"github.com/qiangli/bashy/yoke/internal/commandcobra"
)

var (
	StripAdapterEnv   = commandcobra.StripAdapterEnv
	BashySelf         = commandcobra.BashySelf
	InvokedAs         = commandcobra.InvokedAs
	DisableCompletion = commandcobra.DisableCompletion
	RunCobra          = commandcobra.RunCobra
	RunCobraArgs      = commandcobra.RunCobraArgs
)

func init() {
	StripAdapterEnv()
}

// SetupShell lets Yoke run a tool's launch setup in the Bashy process that
// invoked this adapter. A directly invoked adapter can still use Bashy on PATH.
func SetupShell() (string, error) {
	if self := BashySelf(); self != "" {
		return self, nil
	}
	return exec.LookPath("bashy")
}
