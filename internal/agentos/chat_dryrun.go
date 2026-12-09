package agentos

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/qiangli/bashy/yoke/pkg/chatmark"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/spf13/cobra"
)

// runChatCmd runs `bashy chat` and returns its exit code. A --dry-run that
// parsed fine but selects a tool/band no installed agent can serve is a plan,
// not an error: it reports the unroutable reason and exits 0. Usage errors
// (bad flags, out-of-range band) and non-dry-run failures stay non-zero.
func runChatCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "introduce" {
		cmd := newIntroduceCmd(stdout, stderr)
		setCobraArgs(cmd, args[1:])
		cmd.SetOut(stdout)
		cmd.SetErr(stderr)
		cmd.SilenceErrors = true
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(stderr, "Error:", err)
			return 1
		}
		return 0
	}
	if len(args) > 0 && args[0] == "hello" {
		cmd := newHelloCmd(stdout, stderr)
		setCobraArgs(cmd, args[1:])
		cmd.SetOut(stdout)
		cmd.SetErr(stderr)
		cmd.SilenceErrors = true
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(stderr, "Error:", err)
			return 1
		}
		return 0
	}
	cmd := newBashyChatCmd()
	setCobraArgs(cmd, args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SilenceErrors = true
	err := cmd.Execute()
	if err == nil {
		return 0
	}
	if chatDryRunUnroutable(args, err) {
		fmt.Fprintf(stdout, "dry-run: plan is valid but not routable on this host: %s\n", err)
		return 0
	}
	fmt.Fprintln(stderr, "Error:", err)
	// `bashy chat command` refusals (undeclared command, caller's own
	// session) carry their own exit code; everything else stays 1.
	if code := chat.ExitCode(err); code > 1 {
		return code
	}
	return 1
}

func chatDryRunUnroutable(args []string, err error) bool {
	dry := false
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--dry-run" || a == "--dry-run=true" {
			dry = true
		}
	}
	return dry && strings.Contains(err.Error(), "chat: no operable agent matches")
}

func newBashyChatCmd() *cobra.Command {
	cmd := weave.NewOutpostChatCmd()
	chatmark.AddSendFlag(cmd)
	for _, sub := range cmd.Commands() {
		if sub.Name() != "read" {
			continue
		}
		var asJSON bool
		readText := sub.RunE
		sub.Flags().BoolVar(&asJSON, "json", false, "emit locally available chat rooms and messages as JSON")
		sub.RunE = func(cmd *cobra.Command, args []string) error {
			if !asJSON {
				return readText(cmd, args)
			}
			// Today reads its sections concurrently. Pull through the existing
			// reader before taking the snapshot instead of racing its inbox read.
			out := cmd.OutOrStdout()
			cmd.SetOut(io.Discard)
			err := readText(cmd, args)
			cmd.SetOut(out)
			if err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "chat read: sync failed (%v); showing locally available messages. Run bashy chat read to retry delivery.\n", err)
			}
			if err := readChatJSON(cmd, args); err != nil {
				return fmt.Errorf("chat read: %w; run bashy chat read to sync messages and retry bashy chat read --json", err)
			}
			return nil
		}
	}
	return cmd
}

// readChatJSON reads the structured local snapshot after the caller's intake.
func readChatJSON(cmd *cobra.Command, args []string) error {
	var peer, outpost string
	if len(args) != 0 {
		rec, err := bus.ResolveRecipient(args[0])
		if err == nil && rec.Contact != nil {
			peer = rec.Contact.ID
		} else {
			route, routeErr := bus.ResolveRemote(args[0])
			if routeErr != nil {
				return routeErr
			}
			if !route.Owned {
				return fmt.Errorf("%q does not name a contact or account chat", args[0])
			}
			outpost = route.Participant
		}
	}
	type roomView struct {
		ID      string       `json:"id"`
		Contact string       `json:"contact"`
		Events  []meet.Event `json:"events"`
	}
	rooms := []roomView{}
	add := func(snapshots []meet.ContactChatRoom, err error) error {
		for _, room := range snapshots {
			rooms = append(rooms, roomView{room.ID, room.Contact, room.Events})
		}
		return err
	}
	if outpost == "" {
		if err := add(meet.ContactChats(peer, true)); err != nil {
			return err
		}
	}
	if peer == "" {
		if err := add(meet.OutpostChats(outpost, true)); err != nil {
			return err
		}
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(rooms)
}
