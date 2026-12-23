package agentos

import (
	"github.com/qiangli/yoke/pkg/prune/rods"
	"github.com/spf13/cobra"
)

// roomCmd is the room verb. The room has no day-to-day verb of its own
// (chat sessions is its face); what it needs here is the prune rod, so a
// stale member card can be reclaimed by hand after a preview.
func roomCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "room",
		Short:         "the live session room",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.AddCommand(rods.NewRoomPruneCommand())
	cmd.CompletionOptions.DisableDefaultCmd = true
	return cmd
}
