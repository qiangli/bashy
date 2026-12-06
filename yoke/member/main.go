package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	_ "github.com/qiangli/yoke/pkg/accounts/builtin"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/spf13/cobra"
)

func newMemberCmd() *cobra.Command {
	cmd := fleet.NewMemberCmd()
	cmd.AddCommand(social.NewCircleStoreCmd())
	return cmd
}

func main() {
	os.Exit(adapter.RunCobra(newMemberCmd(), "bashy member:", fleet.ExitCode))
}
