package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	_ "github.com/qiangli/yoke/pkg/accounts/builtin"
	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/spf13/cobra"
)

func newCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "fleet",
		Short: "Manage the local agent pool and satellite credentials",
	}
	root.AddCommand(fleet.NewMasterTokenCmd(), agentpool.NewCommand(resources.AgentPoolOpener(adapter.SetupShell)))
	return root
}

func main() {
	os.Exit(adapter.RunCobra(newCmd(), "bashy fleet:", fleet.ExitCode))
}
