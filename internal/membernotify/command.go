package membernotify

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/qiangli/bashy/internal/mcpcard"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/todo"
)

// Mount adds the member-facing commands to the existing notify verb.
func Mount(root *cobra.Command, executable string) {
	routes := routesForHost(executable)
	root.Long += `

Use notify status to see your pending approvals, unread rooms and tasks.
Choose delivery routes with notify routes --apply, then run notify deliver
--watch on the host with your Meet, approval and task records. For a local
browser view of delivered alerts, run notify status --web --serve.

Use notify open KIND REF to review an item at its source. Approve and deny
take the reviewed approval's token. Use notify reply ROOM TEXT for a
one-line reply in a native room that can accept posts without a model.`
	root.AddCommand(statusCmd(), routesCmd(routes), deliverCmd(routes), waitingCmd(), openCmd(),
		decisionCmd("approve", ask.VerdictAllow), decisionCmd("deny", ask.VerdictDeny), replyCmd())
}

func replyCmd() *cobra.Command {
	var requestID string
	cmd := &cobra.Command{
		Use:   "reply ROOM TEXT",
		Short: "Post a short reply to an open room",
		Args:  cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, args []string) error {
			member, err := memberIdentity()
			if err != nil {
				return err
			}
			return reply(c.Context(), localReply(requestID), member, args[0], args[1])
		},
	}
	cmd.Flags().StringVar(&requestID, "request-id", "", "reuse this ID when retrying the same reply")
	return cmd
}

func memberIdentity() (string, error) {
	member, err := bus.ResolveAuthoredActor("")
	if err == nil && (member == "" || member == "anonymous") {
		err = fmt.Errorf("a local member identity is required")
	}
	return strings.ToLower(member), err
}

func statusCmd() *cobra.Command {
	var asJSON, web, card, html, serve bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show your pending approvals, mentions, unread rooms and tasks",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			member, err := memberIdentity()
			if err != nil {
				return err
			}
			load := func() (status, error) {
				current, err := snapshot(member, time.Now())
				if err != nil || !web {
					return current, err
				}
				store, err := state.Open("notify", member)
				if err != nil {
					return current, err
				}
				current.Pending, err = webItems(store, current.Pending)
				return current, err
			}
			if serve {
				return serveStatus(c.Context(), c.OutOrStdout(), load)
			}
			current, err := load()
			if err != nil {
				return err
			}
			view := statusCard(current)
			switch {
			case card:
				meta, err := view.Meta()
				if err != nil {
					return err
				}
				return json.NewEncoder(c.OutOrStdout()).Encode(map[string]any{
					"content":           []map[string]string{{"type": "text", "text": view.Text()}},
					"structuredContent": map[string]mcpcard.Card{"card": view},
					"_meta":             meta,
				})
			case html:
				page, err := view.HTML()
				if err != nil {
					return err
				}
				_, err = io.WriteString(c.OutOrStdout(), page)
				return err
			default:
				return writeStatus(c.OutOrStdout(), current, asJSON)
			}
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit pending items as JSON")
	cmd.Flags().BoolVar(&web, "web", false, "show only alerts delivered to the web route")
	cmd.Flags().BoolVar(&card, "card", false, "emit a V3 card result with text fallback")
	cmd.Flags().BoolVar(&html, "html", false, "render the V3 status card as HTML")
	cmd.Flags().BoolVar(&serve, "serve", false, "serve a live status card in a browser on this machine")
	cmd.MarkFlagsMutuallyExclusive("card", "html", "json", "serve")
	return cmd
}

func statusCard(current status) mcpcard.Card {
	card := mcpcard.Card{Kind: "notify", Parts: []string{"status"}, Title: "Waiting for you"}
	if len(current.Pending) == 0 {
		card.Note = "Nothing pending"
	}
	for _, item := range current.Pending {
		locator := item.Ref
		if item.Seq != 0 {
			locator += fmt.Sprintf(" · message %d", item.Seq)
		}
		card.Fields = append(card.Fields, mcpcard.Field{Label: item.Subject, Value: locator})
	}
	return card
}

func writeStatus(w io.Writer, current status, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(current)
	}
	if len(current.Pending) == 0 {
		_, err := fmt.Fprintln(w, "Nothing pending.")
		return err
	}
	for _, item := range current.Pending {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", item.Kind, item.Ref, item.Subject); err != nil {
			return err
		}
	}
	return nil
}

func routesCmd(routes map[string]route) *cobra.Command {
	var apply, asJSON bool
	cmd := &cobra.Command{
		Use:   "routes",
		Short: "List or set your alert routes and quiet preferences",
		Long: `List routes and the current member's delivery preferences. With --apply,
read the replacement preferences as JSON from stdin. The same preferences file
can be shaped through the notify app's private Bashy app-data store.

Example preferences:
  {"routes":["web","desktop"],"quiet_hours":{"start":"22:00","end":"07:00","zone":"UTC"},"muted_rooms":[]}

Use stable Meet room IDs in muted_rooms. Select an empty routes array to
disable all deliveries. The phone route uses the installed ntfy command and
its current user configuration.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			member, err := memberIdentity()
			if err != nil {
				return err
			}
			store, err := state.Open("notify", member)
			if err != nil {
				return err
			}
			p, err := readData[preferences](store, preferencesFile)
			if apply {
				p, err = applyPreferences(c.InOrStdin(), store, routes)
			}
			if err != nil {
				return err
			}
			type listedRoute struct {
				Name      string `json:"name"`
				Available bool   `json:"available"`
				Selected  bool   `json:"selected"`
			}
			names := make([]string, 0, len(routes))
			for name := range routes {
				names = append(names, name)
			}
			slices.Sort(names)
			list := make([]listedRoute, 0, len(routes))
			for _, name := range names {
				route := routes[name]
				available := route.available && (route.ready == nil || route.ready(c.Context()))
				list = append(list, listedRoute{name, available, slices.Contains(p.Routes, name)})
			}
			if asJSON {
				return json.NewEncoder(c.OutOrStdout()).Encode(struct {
					Routes      []listedRoute `json:"routes"`
					Preferences preferences   `json:"preferences"`
				}{list, p})
			}
			for _, r := range list {
				fmt.Fprintf(c.OutOrStdout(), "%s\tavailable=%t\tselected=%t\n", r.Name, r.Available, r.Selected)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "read replacement preferences from stdin")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit routes and preferences as JSON")
	return cmd
}

func applyPreferences(input io.Reader, store *state.Store, routes map[string]route) (preferences, error) {
	var p preferences
	decoder := json.NewDecoder(io.LimitReader(input, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&p); err != nil {
		return p, err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return p, fmt.Errorf("expected one preferences object")
	}
	if err := p.validate(routes); err != nil {
		return p, err
	}
	return p, writeData(store, preferencesFile, p)
}

func deliverCmd(routes map[string]route) *cobra.Command {
	var watch bool
	var bypass string
	cmd := &cobra.Command{
		Use:   "deliver",
		Short: "Deliver pending alerts on your selected routes",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			member, err := memberIdentity()
			if err != nil {
				return err
			}
			reason, err := overrideReason(bypass)
			if err != nil {
				return err
			}
			if c.Flags().Changed("override") {
				if reason == "" || watch {
					return fmt.Errorf("--override requires a reason and applies to a single delivery pass")
				}
				if err := room.Emit(room.Event{Type: "notify.override", Actor: member, Topic: "quiet-and-mute", Body: reason}); err != nil {
					return err
				}
			}
			store, err := state.Open("notify", member)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(c.Context(), os.Interrupt)
			defer stop()
			run := func() error {
				p, err := readData[preferences](store, preferencesFile)
				if err != nil {
					return err
				}
				now := time.Now()
				current, err := snapshot(member, now)
				if err != nil {
					return err
				}
				return deliver(ctx, store, p, routes, current.Pending, now, reason != "")
			}
			if !watch {
				return run()
			}
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				if err := run(); err != nil && ctx.Err() == nil {
					fmt.Fprintln(c.ErrOrStderr(), err)
				}
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
				}
			}
		},
	}
	cmd.Flags().BoolVar(&watch, "watch", false, "continue checking for new alerts")
	cmd.Flags().StringVar(&bypass, "override", "", "log a reason and bypass quiet hours and room mute once")
	return cmd
}

func openCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "open KIND REF",
		Short: "Open a pending item's source",
		Args:  cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, args []string) error {
			member, err := memberIdentity()
			if err != nil {
				return err
			}
			current, err := snapshot(member, time.Now())
			if err != nil {
				return err
			}
			for _, item := range current.Pending {
				if item.Kind != args[0] || item.Ref != args[1] {
					continue
				}
				switch item.Kind {
				case "approval":
					return openSource(c, ask.NewApproveCmd(), "show", item.Ref)
				case "task":
					store, err := todo.UserStore(member)
					if err != nil {
						return err
					}
					task, err := todo.ResolveRef(store, item.Ref)
					if err != nil {
						return err
					}
					_, err = fmt.Fprintf(c.OutOrStdout(), "%s\n%s\n", task.Title, task.Body)
					return err
				default:
					return openSource(c, meet.NewMeetCmd(), "brief", item.Room, "--as", member)
				}
			}
			return fmt.Errorf("no matching pending item for this member")
		},
	}
}

func openSource(c, source *cobra.Command, args ...string) error {
	source.SetArgs(args)
	source.SetOut(c.OutOrStdout())
	source.SetErr(c.ErrOrStderr())
	return source.ExecuteContext(c.Context())
}

func decisionCmd(name, verdict string) *cobra.Command {
	return &cobra.Command{
		Use:   name + " ID TOKEN",
		Short: "Record a reviewed approval decision",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			member, err := memberIdentity()
			if err != nil {
				return err
			}
			return decide(member, args[0], args[1], verdict)
		},
	}
}
