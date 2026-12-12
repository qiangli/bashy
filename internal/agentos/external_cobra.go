// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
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
	setCobraArgs(cmd, args)
	run := cmd.RunE
	cmd.RunE = func(c *cobra.Command, args []string) error {
		err := run(c, args)
		if _, ok := err.(*exec.ExitError); ok {
			c.SilenceErrors, c.SilenceUsage = true, true
		}
		return err
	}
	err := cmd.Execute()
	switch err.(type) {
	case nil, *exec.ExitError:
		return childExitStatus(err)
	default:
		return 1
	}
}
