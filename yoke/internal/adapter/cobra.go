// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package adapter

import "github.com/qiangli/bashy/yoke/internal/commandcobra"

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
