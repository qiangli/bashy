package agentos

import (
	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/team"
	"github.com/qiangli/yoke/pkg/teamctl"
)

// newTeamCmd joins the chain of command with the verbs that stop and start all
// agents of this computer: those reach live sessions, which package team cannot import.
func newTeamCmd() *cobra.Command {
	cmd := team.NewTeamCmd()
	cmd.AddCommand(teamctl.Commands()...)
	return cmd
}
