package agentos

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/spf13/cobra"
)

func dispatchSprintDrive(args []string) int {
	clearAdapterTrampolineEnv()
	if rec, ok := registeredLookup("sprint-drive"); ok {
		return runRegisteredFrontDoor(rec, args)
	}
	return runCommandAdapter("examples", "sprint-drive", "sprint-drive", args)
}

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
			if cmd.OutOrStdout() == os.Stdout && cmd.ErrOrStderr() == os.Stderr && cmd.InOrStdin() == os.Stdin {
				if code := dispatchSprintDrive(args); code != 0 {
					return &sprintReportedError{err: fmt.Errorf("sprint drive exited %d", code), code: code}
				}
				return nil
			}
			self, err := os.Executable()
			if err != nil || self == "" {
				self = "bashy"
			}
			c := exec.CommandContext(cmd.Context(), self, append([]string{"sprint", "drive"}, args...)...)
			c.Stdin = cmd.InOrStdin()
			c.Stdout = cmd.OutOrStdout()
			c.Stderr = cmd.ErrOrStderr()
			if err := c.Run(); err != nil {
				code := 1
				if exitErr, ok := err.(*exec.ExitError); ok {
					code = exitErr.ExitCode()
				}
				return &sprintReportedError{err: err, code: code}
			}
			return nil
		},
	}
	cmd.Flags().Bool("json", false, "emit machine-readable JSON summary")
	return cmd
}
