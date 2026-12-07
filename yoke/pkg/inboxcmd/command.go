package inboxcmd

import (
	"fmt"
	"io"

	"github.com/qiangli/bashy/yoke/internal/commandcobra"
)

// Run mirrors the agentos `case "inbox"` contract: silent exits stay
// silent, everything else is reported as "bashy inbox: ERR", and the exit
// status comes from inboxCommandExitCode.
func Run(args []string, stdout, stderr io.Writer) int {
	wireMessageBoard()
	cmd := newUnifiedInboxCmd()
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	return commandcobra.RunCobraArgs(cmd, args, "", func(err error) int {
		if !inboxSilentExit(err) {
			fmt.Fprintf(stderr, "bashy inbox: %v\n", err)
		}
		return inboxCommandExitCode(err)
	})
}
