package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	_ "github.com/qiangli/yoke/pkg/accounts/builtin"
	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/spf13/cobra"

	// Sets gomod.GoCommand, so `fleet update` downloads with bashy's own Go
	// and works on a computer that has none.
	_ "github.com/qiangli/yoke/external/gotoolchain"
)

func newCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "fleet",
		Short: "Update the catalog of agents, tools and models; manage the local agent pool and satellite credentials",
	}
	root.AddCommand(fleet.NewMasterTokenCmd(), agentpool.NewCommand(resources.AgentPoolOpener(adapter.SetupShell)))
	root.AddCommand(fleet.NewCatalogCmds()...)
	return root
}

func main() {
	os.Exit(adapter.RunCobra(newCmd(), "bashy fleet:", fleet.ExitCode))
}
