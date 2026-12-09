// Package chatmark adds visible attribution without changing message identity,
// delivery, membership or approval rules. The mark is part of the recorded text
// so older readers and room briefs preserve it too; it is not authorization.
package chatmark

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
)

// AddSendFlag annotates only explicitly marked sends. The existing handler
// still resolves the recipient, authenticates the agent and delivers the post.
func AddSendFlag(root *cobra.Command) {
	AddFlag(root, "send")
}

// AddFlag also serves meet tell: both commands take a destination followed by text.
func AddFlag(root *cobra.Command, verb string) {
	for _, cmd := range root.Commands() {
		if cmd.Name() != verb {
			continue
		}
		var person string
		send := cmd.RunE
		cmd.Flags().StringVar(&person, "on-behalf-of", "", "mark this agent's message as on behalf of PERSON (does not grant permission)")
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("on-behalf-of") {
				return send(cmd, args)
			}
			name := strings.TrimSpace(person)
			if name == "" || strings.ContainsAny(name, "[]") || strings.ContainsFunc(name, unicode.IsControl) {
				fmt.Fprintln(cmd.ErrOrStderr(), "would refuse an empty, multiline or bracketed on-behalf label")
				return fmt.Errorf("invalid on-behalf label; run bashy %s %s --on-behalf-of 'Person name' DESTINATION TEXT with a single-line name without brackets", root.Name(), verb)
			}
			// Leave empty-message validation to the existing sender.
			body := strings.Join(args[1:], " ")
			if verb == "tell" && strings.TrimSpace(body) == "" {
				data, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("cannot read the on-behalf message: %w; retry bashy meet tell with TEXT as an argument", err)
				}
				body = string(data)
			}
			if strings.TrimSpace(body) == "" {
				return send(cmd, args)
			}
			return send(cmd, []string{args[0], "[Agent on behalf of " + name + "] " + body})
		}
	}
}
