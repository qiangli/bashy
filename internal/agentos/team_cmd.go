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
	teamctl.Register(cmd)
	cmd.Long = cmd.Short + `.

The personal assistant seat is whichever vendor assistant session is active.
You can work directly with an agent without a team. Run bashy team show to
see who holds each role here. The personal assistant and steward stay available
to you and delegate delivery unless you explicitly ask that role to do a
specific task itself. Missing roles give other sessions no extra authority.

Run bashy skill show team for delegation, handovers and personal requests.`
	return cmd
}
