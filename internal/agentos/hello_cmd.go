package agentos

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/qiangli/yoke/pkg/capability"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/spf13/cobra"
)

// SelfCard builds this agent's hello card: identity from the caller, tool
// and model from its whois record, capabilities from the capability
// matrix row, reach from its whois contact ladder.
func SelfCard() (Card, error) {
	id := principal.ResolveCaller()
	name := id.Agent
	if name == "" {
		name = id.Person
	}
	if name == "" {
		return Card{}, fmt.Errorf("hello: no identity; run as an agent (bashy agent whoami)")
	}
	card := Card{Identity: name}
	res := principal.NewResolver(fleet.New(), principal.DefaultEnv()).Resolve(name)
	if res.Resolved && len(res.Matches) > 0 {
		m := res.Matches[0]
		for _, f := range m.Facts {
			switch f[0] {
			case "tool":
				card.Tool = f[1]
			case "model":
				card.Model = f[1]
			}
		}
		for _, c := range m.Contacts {
			card.Reach = append(card.Reach, ReachEntry{Method: c.Method, Address: c.Address})
		}
	}
	if card.Tool == "" {
		if tool, model, ok := strings.Cut(name, ":"); ok {
			card.Tool, card.Model = tool, model
		} else {
			card.Tool = name
		}
	}
	if m, err := capability.Load(); err == nil {
		keys := []string{name, card.Tool + ":" + card.Model}
		for _, k := range keys {
			if row, ok := m.Agents[k]; ok {
				for cap := range row {
					card.Capabilities = append(card.Capabilities, string(cap))
				}
				break
			}
		}
		sort.Strings(card.Capabilities)
	}
	if len(card.Reach) == 0 {
		via := "board"
		card.Reach = []ReachEntry{{Method: "mb", Address: "bashy mb send " + name}}
		_ = via
	}
	return card, nil
}

type whoisPresence struct{}

func (whoisPresence) Running(name string) bool {
	res := principal.NewResolver(fleet.New(), principal.DefaultEnv()).Resolve(name)
	if !res.Resolved {
		return false
	}
	for _, m := range res.Matches {
		if m.Claim != nil && m.Claim.State == "TAKEN" {
			return true
		}
	}
	return false
}

type boardTransport struct{ out, err io.Writer }

func (t boardTransport) Deliver(to, body string) error {
	cmd, _, ok := newBusFrontDoorCmd("mb")
	if !ok {
		return fmt.Errorf("hello: board unavailable")
	}
	var o, e bytes.Buffer
	cmd.SetOut(&o)
	cmd.SetErr(&e)
	setCobraArgs(cmd, []string{"send", to, body})
	if err := cmd.Execute(); err != nil {
		return fmt.Errorf("hello: board send: %w", err)
	}
	return nil
}

type chatTransport struct{ out, err io.Writer }

func (t chatTransport) Deliver(to, body string) error {
	var o, e bytes.Buffer
	if code := runChatCmd([]string{"send", to, body}, &o, &e); code != 0 {
		return fmt.Errorf("hello: chat send failed (%d): %s", code, strings.TrimSpace(e.String()))
	}
	return nil
}

func newHelloCmd(stdout, stderr io.Writer) *cobra.Command {
	var via string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "hello NAME",
		Short: "Exchange a fixed hello (identity, tool and model, capabilities, reach) with an agent",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			self, err := SelfCard()
			if err != nil {
				return err
			}
			book, err := OpenContactBook(DefaultContactBookPath())
			if err != nil {
				return err
			}
			var tr Transport = boardTransport{out: stdout, err: stderr}
			if via == "chat" {
				tr = chatTransport{out: stdout, err: stderr}
			} else if via != "board" {
				return fmt.Errorf("hello: --via must be board or chat")
			}
			ag := &Agent{Card: self, Book: book, Transport: tr, Presence: whoisPresence{}}
			env, err := ag.SendHello(name, via)
			if err != nil {
				var nr *NotRunning
				if ok := asNotRunning(err, &nr); ok {
					fmt.Fprintf(stderr, "%s is not running, so it cannot answer a hello.\nReach it once with: %s\n", nr.Name, nr.OneShot)
					return err
				}
				return err
			}
			if asJSON {
				return json.NewEncoder(stdout).Encode(env)
			}
			fmt.Fprintf(stdout, "hello sent to %s via %s\n", name, via)
			return nil
		},
	}
	cmd.Flags().StringVar(&via, "via", "board", "channel: board (same host) or chat (another machine)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the bashy-hello-v1 envelope sent")

	answer := &cobra.Command{
		Use:   "answer",
		Short: "Answer hellos addressed to you and record their senders",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			self, err := SelfCard()
			if err != nil {
				return err
			}
			book, err := OpenContactBook(DefaultContactBookPath())
			if err != nil {
				return err
			}
			ag := &Agent{Card: self, Book: book, Transport: boardTransport{out: stdout, err: stderr}}
			answered := 0
			for _, body := range pendingHelloBodies(self.Identity) {
				if _, handled, err := ag.ReceiveHello(body); err == nil && handled {
					answered++
				}
			}
			fmt.Fprintf(stdout, "answered %d hello(s); contacts: %s\n", answered, strings.Join(book.Identities(), ", "))
			return nil
		},
	}
	cmd.AddCommand(answer)
	return cmd
}

func asNotRunning(err error, out **NotRunning) bool {
	for err != nil {
		if nr, ok := err.(*NotRunning); ok {
			*out = nr
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// pendingHelloBodies reads the board for hello envelopes addressed to me.
func pendingHelloBodies(me string) []string {
	cmd, _, ok := newBusFrontDoorCmd("mb")
	if !ok {
		return nil
	}
	var o, e bytes.Buffer
	cmd.SetOut(&o)
	cmd.SetErr(&e)
	setCobraArgs(cmd, []string{"--peek", "--json"})
	if err := cmd.Execute(); err != nil {
		return nil
	}
	var bodies []string
	for _, line := range strings.Split(o.String(), "\n") {
		var post struct {
			To   string `json:"to"`
			Body string `json:"body"`
		}
		if json.Unmarshal([]byte(line), &post) == nil && post.To == me {
			if _, isHello, _ := ParseHello(post.Body); isHello {
				bodies = append(bodies, post.Body)
			}
		}
	}
	return bodies
}
