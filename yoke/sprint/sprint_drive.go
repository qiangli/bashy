package main

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/spf13/cobra"
)

func newSprintDriveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:                "drive [sprint|status|queue] [flags]",
		Short:              "Drive a sprint from backlog to done over the sprint verbs",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, a := range args {
				if a == "-h" || a == "--help" {
					return cmd.Help()
				}
			}
			self := os.Getenv("BASHY_ADAPTER_SELF")
			if self == "" {
				self = os.Getenv("BASHY_SELF")
			}
			if self == "" {
				self = "bashy"
			}
			c := exec.CommandContext(cmd.Context(), self, append([]string{"sprint", "drive"}, args...)...)
			c.Stdin = cmd.InOrStdin()
			c.Stdout = cmd.OutOrStdout()
			c.Stderr = cmd.ErrOrStderr()
			c.Env = append(os.Environ(), "BASHY_ADAPTER_INPROC=1")
			if err := c.Run(); err != nil {
				code := 1
				if exitErr, ok := err.(*exec.ExitError); ok {
					code = exitErr.ExitCode()
				}
				return &sprintReportedError{err: fmt.Errorf("sprint drive exited %d", code), code: code}
			}
			return nil
		},
	}
	cmd.Flags().Bool("json", false, "emit machine-readable JSON summary")
	return cmd
}
