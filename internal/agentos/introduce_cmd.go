package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/contacts/book"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/spf13/cobra"
)

// whoisLookup publishes a name's reference from the whois ladder: the same
// name, owner and ranked contacts `bashy whois NAME` prints.
type whoisLookup struct{}

func (whoisLookup) Published(name string) (Reference, error) {
	res := principal.NewResolver(fleet.New(), principal.DefaultEnv()).Resolve(name)
	if !res.Resolved || len(res.Matches) == 0 {
		return Reference{}, fmt.Errorf("introduce: %s does not resolve; check the name with bashy whois %s", name, name)
	}
	m := res.Matches[0]
	ref := Reference{Name: m.Name, Owner: m.Owner}
	for _, c := range m.Contacts {
		ref.Reach = append(ref.Reach, ReachEntry{Method: c.Method, Address: c.Address})
	}
	if len(ref.Reach) == 0 {
		return Reference{}, &Refused{Name: name,
			Cause: name + " publishes no route to introduce",
			Fix:   "ask for a name with a published route (bashy whois " + name + " --reach, bashy contacts reach " + name + ")"}
	}
	return ref, nil
}

// hostRights applies the access tiers from this host's facts: the owner is
// the paired account, or the implicit local owner when unpaired; circle
// membership comes from the synced contacts cache, failing closed when the
// cache cannot be read.
type hostRights struct{}

func (hostRights) SelfOwner() string {
	env := principal.DefaultEnv()
	if env.Paired && env.PairedEmail != "" {
		return strings.ToLower(env.PairedEmail)
	}
	return principal.LocalOwner
}

func (hostRights) InCircle(owner string) bool {
	cached, err := book.Load("", "")
	if err != nil {
		return false
	}
	owner = strings.ToLower(strings.TrimSpace(owner))
	for id := range cached.CircleOwners {
		if v, err := cached.Find(id); err == nil {
			for _, e := range v.Card.Emails {
				if strings.ToLower(strings.TrimSpace(e)) == owner {
					return true
				}
			}
		}
		if strings.ToLower(id) == owner {
			return true
		}
	}
	_, isMember := cached.Members[owner]
	return isMember
}

type peerTransport struct{}

func (peerTransport) Deliver(to, body string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashySelfPath(), "peer", "chat", "send", to, body)
	cmd.Env = append(cmd.Environ(), "BASHY_HINTS=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("introduce: peer chat send: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// viaForSituation picks the introduction channel from story 7's table: the
// board on one host, peer chat for an unpaired outpost, chat send through
// the hosted plane once paired.
func viaForSituation(sit *hostSituation) string {
	if sit == nil {
		return "board"
	}
	switch sit.Name {
	case "peer":
		// An unpaired outpost finds machines on the network but cannot send
		// to them (its direct chat needs pairing), so an introduction made
		// there travels on the host board. --via peer still names the peer
		// channel for outposts that can use it.
		return "board"
	case "paired":
		return "chat"
	default:
		return "board"
	}
}

func introTransport(via string, stdout, stderr io.Writer) (Transport, error) {
	switch via {
	case "board":
		return boardTransport{out: stdout, err: stderr}, nil
	case "peer":
		return peerTransport{}, nil
	case "chat":
		return chatTransport{out: stdout, err: stderr}, nil
	}
	return nil, fmt.Errorf("introduce: --via must be board, peer or chat")
}

func selfIntroducer(stdout, stderr io.Writer, via string) (*Introducer, error) {
	self, err := SelfCard()
	if err != nil {
		return nil, err
	}
	bookFile, err := OpenIntroBook(DefaultIntroBookPath())
	if err != nil {
		return nil, err
	}
	tr, err := introTransport(via, stdout, stderr)
	if err != nil {
		return nil, err
	}
	return &Introducer{Identity: self.Identity, Book: bookFile, Transport: tr, Lookup: whoisLookup{}, Rights: hostRights{}}, nil
}

func newIntroduceCmd(stdout, stderr io.Writer) *cobra.Command {
	var via string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "introduce TO ABOUT",
		Short: "Introduce an agent to a third agent by reference (name and published route, no credentials)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if via == "" {
				via = viaForSituation(currentSituation())
			}
			ag, err := selfIntroducer(stdout, stderr, via)
			if err != nil {
				return err
			}
			env, err := ag.Introduce(args[0], args[1], via)
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(stdout).Encode(env)
			}
			fmt.Fprintf(stdout, "introduced %s to %s via %s; %s accepts with its own rights (bashy chat introduce accept)\n", env.About.Name, args[0], via, args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&via, "via", "", "channel: board (same host), peer (unpaired outpost) or chat (paired); default follows this host's situation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the bashy-introduction-v1 envelope sent")

	accept := &cobra.Command{
		Use:   "accept",
		Short: "Accept introductions addressed to you, resolving each with your own rights",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			self, err := SelfCard()
			if err != nil {
				return err
			}
			ag, err := selfIntroducer(stdout, stderr, "board")
			if err != nil {
				return err
			}
			accepted, refused := 0, 0
			for _, body := range pendingIntroBodies(self.Identity) {
				_, handled, err := ag.Accept(body)
				if err != nil {
					var r *Refused
					if asRefused(err, &r) {
						fmt.Fprintf(stderr, "refused %s: %s; fix: %s\n", r.Name, r.Cause, r.Fix)
						refused++
						continue
					}
					return err
				}
				if handled {
					accepted++
				}
			}
			fmt.Fprintf(stdout, "accepted %d introduction(s), refused %d; reachable now: %s\n", accepted, refused, strings.Join(ag.Book.Names(), ", "))
			return nil
		},
	}
	cmd.AddCommand(accept)
	return cmd
}

func asRefused(err error, out **Refused) bool {
	for err != nil {
		if r, ok := err.(*Refused); ok {
			*out = r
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

// pendingIntroBodies reads the board for introductions addressed to me,
// mirroring pendingHelloBodies.
func pendingIntroBodies(me string) []string {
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
			if _, isIntro, _ := ParseIntroduction(post.Body); isIntro {
				bodies = append(bodies, post.Body)
			}
		}
	}
	return bodies
}
