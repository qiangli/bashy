// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/spf13/cobra"
)

// runExternalCobra is the in-process front door for external tool commands.
func runExternalCobra(cmd *cobra.Command, args []string) int {
	delegate, guardErr := nextDelegation(cmd.Name())
	if guardErr != nil {
		fmt.Fprintln(os.Stderr, guardErr)
		return 126
	}
	defer delegate.enter()()
	return executeExternalCobra(cmd, args)
}

// executeExternalCobra applies common options (via setCobraArgs), silences
// Cobra's error/usage wrapper on *exec.ExitError, and maps bashy's own
// failures (non-ExitError) to exit code 1.
func executeExternalCobra(cmd *cobra.Command, args []string) int {
	return executeExternalCobraContext(context.Background(), cmd, args)
}

func executeExternalCobraContext(ctx context.Context, cmd *cobra.Command, args []string) int {
	if ctx == nil {
		ctx = context.Background()
	}
	setCobraArgs(cmd, args)
	run := cmd.RunE
	if run != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			err := run(c, args)
			if _, ok := err.(*exec.ExitError); ok || (ctx.Err() != nil && errors.Is(err, ctx.Err())) {
				c.SilenceErrors, c.SilenceUsage = true, true
			}
			return err
		}
	}
	err := cmd.ExecuteContext(ctx)
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return sigtermExitCode()
	}
	switch err.(type) {
	case nil, *exec.ExitError:
		return childExitStatus(err)
	default:
		return 1
	}
}
