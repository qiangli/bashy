// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Package adapter is the minimal legal import bridge for optional/<cmd>
// standalone adapters: custom/ and optional/ are separate Go modules, and
// the actual mechanism (custom/internal/adapter) is an internal package
// only custom/ code may import. This non-internal re-export lets optional/
// (via a local-path replace in its go.mod) depend on the one mechanism
// retained under custom/, instead of carrying a second copy of it.
package adapter

import (
	"os"
	"testing"

	internal "github.com/qiangli/bashy/custom/internal/adapter"
	"github.com/spf13/cobra"
)

// RegistryEntry re-exports custom/internal/adapter.RegistryEntry verbatim
// (a type alias, so fields and methods are identical).
type RegistryEntry = internal.RegistryEntry

func StripAdapterEnv() { internal.StripAdapterEnv() }

func BashySelf() string { return internal.BashySelf() }

func InvokedAs(def string) string { return internal.InvokedAs(def) }

func DisableCompletion(cmd *cobra.Command) { internal.DisableCompletion(cmd) }

func RunCobra(cmd *cobra.Command, errPrefix string, exitCode func(error) int) int {
	return internal.RunCobra(cmd, errPrefix, exitCode)
}

func RunCobraArgs(cmd *cobra.Command, args []string, errPrefix string, exitCode func(error) int) int {
	return internal.RunCobraArgs(cmd, args, errPrefix, exitCode)
}

func ChildExitStatus(err error) int { return internal.ChildExitStatus(err) }

func AdaptKubeEnvironment() { internal.AdaptKubeEnvironment() }

func NativeArgsOnWindows(args []string) []string { return internal.NativeArgsOnWindows(args) }

func ForwardSignals(p *os.Process) func() { return internal.ForwardSignals(p) }

// AssertStandaloneDeps forwards to the one implementation in
// custom/internal/adapter, which allows both the custom/ and optional/
// self-package roots and the mechanism's own (internal and bridge) import
// paths.
func AssertStandaloneDeps(t *testing.T, selfEntry string, allowedExtPkgs ...string) {
	t.Helper()
	internal.AssertStandaloneDeps(t, selfEntry, allowedExtPkgs...)
}
