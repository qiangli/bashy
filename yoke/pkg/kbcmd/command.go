package kbcmd

import (
	"io"

	"github.com/qiangli/bashy/yoke/internal/commandcobra"
)

// Run executes the knowledge command with standalone wiring.
func Run(args []string, stdout, stderr io.Writer) int {
	cmd := newKBCmd()
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	return commandcobra.RunCobraArgs(cmd, args, "bashy kb:", kbExitCode)
}
