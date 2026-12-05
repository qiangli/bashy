package agentos

import (
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/spf13/cobra"
)

// bashy chat and bashy meet are the names an agent is given. The chat
// server app's own name is internal and must not appear in what an agent
// reads about them: command help, flag help, or the MCP tool operand names.
func TestChatAndMeetHelpUsesOnlyTheirOwnNames(t *testing.T) {
	const internal = "klatch"
	var walk func(path string, c *cobra.Command)
	walk = func(path string, c *cobra.Command) {
		path = strings.TrimSpace(path + " " + c.Name())
		text := c.Use + "\n" + c.Short + "\n" + c.Long + "\n" + c.Example + "\n" + c.Flags().FlagUsages() + c.PersistentFlags().FlagUsages()
		if strings.Contains(strings.ToLower(text), internal) {
			t.Errorf("help for %q names the internal chat server; say bashy chat or bashy meet", path)
		}
		for _, sub := range c.Commands() {
			walk(path, sub)
		}
	}
	walk("bashy", weave.NewOutpostChatCmd())
	walk("bashy", meet.NewMeetCmd())

	for verb, spec := range socialMCPBindings {
		if !strings.HasPrefix(verb, "chat ") {
			continue
		}
		for _, operand := range spec.operands {
			if strings.Contains(strings.ToLower(operand.Name), internal) {
				t.Errorf("MCP tool for %q names the internal chat server in operand %q", verb, operand.Name)
			}
		}
	}
}
