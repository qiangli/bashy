package membernotify

import (
	"context"
	"encoding/json"
	"fmt"
	"os/user"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/userprefs"
)

var waitingNow = time.Now

// hostPerson is the person whose desktop this is, whoever runs the command.
func hostPerson() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	name := u.Username
	return strings.ToLower(name[strings.LastIndex(name, `\`)+1:]), nil
}

// waitingFile holds the person's choice apart from the routes, so replacing
// the routes never turns the notice back on.
const waitingFile = "waiting.json"

type waitingSetting struct {
	On     *bool `json:"on,omitempty"` // nil: not chosen
	routes preferences
}

func readWaiting() (*state.Store, waitingSetting, error) {
	var w waitingSetting
	person, err := hostPerson()
	if err != nil {
		return nil, w, err
	}
	store, err := state.Open("notify", person)
	if err != nil {
		return nil, w, err
	}
	if w, err = readData[waitingSetting](store, waitingFile); err != nil {
		return store, w, err
	}
	w.routes, err = readData[preferences](store, preferencesFile)
	return store, w, err
}

// on reports the setting: the person's choice, else on unless they chose
// routes without the desktop.
func (w waitingSetting) on() bool {
	if w.On != nil {
		return *w.On
	}
	return w.routes.Routes == nil || slices.Contains(w.routes.Routes, "desktop")
}

func (w waitingSetting) quiet(now time.Time) bool {
	if w.routes.QuietHours != nil {
		return w.routes.QuietHours.contains(now)
	}
	qw, zone, err := userprefs.EffectiveQuietWindow("")
	if err != nil || qw.Off {
		return false
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || loc == nil {
		loc = time.Local
	}
	return qw.Contains(now.In(loc))
}

// WaitNotice returns the sender of desktop notices for a terminal that waits
// for the person, or nil where the desktop route is not available.
func WaitNotice() func(context.Context, string) error {
	r := routesForHost("")["desktop"]
	if !r.available {
		return nil
	}
	return func(ctx context.Context, text string) error {
		_, w, err := readWaiting()
		if err != nil || !w.on() || w.quiet(waitingNow()) {
			return err
		}
		return r.send(ctx, Item{Subject: text})
	}
}

func waitingCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "waiting [on|off]",
		Short: "Show or set the desktop notice for a terminal that waits for you",
		Long: `When an agent's terminal waits for an answer and the chat page is not in
front, this computer shows one notice for that question. It names the agent
only. The setting belongs to the person whose computer this is; quiet hours
from notify routes apply. Without an argument, show the setting.`,
		Args:      cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
		ValidArgs: []string{"on", "off"},
		RunE: func(c *cobra.Command, args []string) error {
			store, w, err := readWaiting()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				on := args[0] == "on"
				w.On = &on
				if err := writeData(store, waitingFile, w); err != nil {
					return err
				}
			}
			on, quiet := w.on(), w.quiet(waitingNow())
			if asJSON {
				return json.NewEncoder(c.OutOrStdout()).Encode(map[string]bool{"on": on, "quiet_hours_now": quiet})
			}
			word := "off; turn it on with bashy notify waiting on"
			if on {
				word = "on; turn it off with bashy notify waiting off"
				if quiet {
					word += " (silent now: your quiet hours)"
				}
			}
			_, err = fmt.Fprintln(c.OutOrStdout(), "Notice for a waiting terminal: "+word)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the setting as JSON")
	return cmd
}
