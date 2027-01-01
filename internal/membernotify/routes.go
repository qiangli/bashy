package membernotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/userprefs"
)

const (
	preferencesFile = "preferences.json"
	deliveriesFile  = "deliveries.json"
)

type preferences struct {
	Routes     []string    `json:"routes"`
	QuietHours *quietHours `json:"quiet_hours,omitempty"`
	MutedRooms []string    `json:"muted_rooms,omitempty"`
}

type quietHours struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Zone  string `json:"zone"`
}

func (q quietHours) contains(now time.Time) bool {
	zone, err := time.LoadLocation(q.Zone)
	if err != nil || zone == nil {
		zone = time.Local
	}
	hour := now.In(zone).Format("15:04")
	if q.Start > q.End {
		return hour >= q.Start || hour < q.End
	}
	return hour >= q.Start && hour < q.End
}

func effectiveQuietHours(p preferences) *quietHours {
	if p.QuietHours != nil {
		return p.QuietHours
	}
	qw, zone, err := userprefs.EffectiveQuietWindow("")
	if err != nil || qw.Off {
		return nil
	}
	return &quietHours{Start: qw.Start, End: qw.End, Zone: zone}
}

func (p preferences) validate(routes map[string]route) error {
	seen := make(map[string]bool)
	for _, name := range p.Routes {
		if seen[name] {
			return fmt.Errorf("route %q is listed twice", name)
		}
		if r, ok := routes[name]; !ok || !r.available {
			return fmt.Errorf("route %q is unavailable", name)
		}
		seen[name] = true
	}
	if q := p.QuietHours; q != nil {
		for _, value := range []string{q.Start, q.End} {
			parsed, err := time.Parse("15:04", value)
			if err != nil || parsed.Format("15:04") != value {
				return fmt.Errorf("quiet hours require HH:MM times")
			}
		}
		if q.Zone == "" || q.Zone == "Local" {
			return fmt.Errorf("quiet hours require an explicit time zone")
		}
		if _, err := time.LoadLocation(q.Zone); err != nil {
			return fmt.Errorf("invalid quiet-hours time zone: %w", err)
		}
		if q.Start == q.End {
			return fmt.Errorf("quiet hours must have distinct start and end times")
		}
	}
	return nil
}

type route struct {
	available bool
	ready     func(context.Context) bool
	send      func(context.Context, Item) error
}

// The device transports send the short subject. The ntfy adapter also passes
// the action reference to C3. For web the private delivery ledger is the inbox.
func routesForHost(executable string) map[string]route {
	sendDesktop := desktop(runtime.GOOS, exec.CommandContext)
	return map[string]route{
		"desktop": {
			available: runtime.GOOS == "darwin" || runtime.GOOS == "linux",
			send: func(ctx context.Context, item Item) error {
				return sendDesktop(ctx, item.Subject)
			},
		},
		"web":    {available: true},
		"ntfy":   ntfyRoute(executable, exec.CommandContext),
		"klatch": {},
	}
}

func ntfyRoute(executable string, command func(context.Context, string, ...string) *exec.Cmd) route {
	return route{
		available: true,
		ready: func(ctx context.Context) bool {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			data, err := command(ctx, executable, "ntfy", "status", "--json").Output()
			var status struct {
				Configured bool `json:"configured"`
			}
			return err == nil && json.Unmarshal(data, &status) == nil && status.Configured
		},
		send: func(ctx context.Context, item Item) error {
			alert := struct {
				Subject   string `json:"subject"`
				Kind      string `json:"kind"`
				Ref       string `json:"ref"`
				ApproveID string `json:"approve_id,omitempty"`
			}{Subject: item.Subject, Kind: item.Kind}
			switch item.Kind {
			case "approval":
				alert.Ref, alert.ApproveID = "approval:"+item.Ref, item.Ref
			case "task":
				alert.Ref = "todo:" + item.Ref
			default:
				alert.Ref = "meet:" + item.Room
			}
			data, err := json.Marshal(alert)
			if err != nil {
				return err
			}
			cmd := command(ctx, executable, "ntfy", "send", "--json")
			cmd.Stdin = bytes.NewReader(append(data, '\n'))
			output, err := cmd.Output()
			if err != nil {
				return fmt.Errorf("check your configured route with bashy ntfy status")
			}
			var receipt struct {
				OK    bool   `json:"ok"`
				State string `json:"state"`
			}
			if json.Unmarshal(output, &receipt) != nil || !receipt.OK || receipt.State != "sent" {
				return fmt.Errorf("ntfy did not confirm the publish")
			}
			return nil
		},
	}
}

func desktop(platform string, command func(context.Context, string, ...string) *exec.Cmd) func(context.Context, string) error {
	const script = `on run argv
	display notification (item 1 of argv) with title "Bashy"
end run`
	return func(ctx context.Context, subject string) error {
		switch platform {
		case "darwin":
			return command(ctx, "osascript", "-e", script, "--", subject).Run()
		case "linux":
			return command(ctx, "notify-send", "--", "Bashy", subject).Run()
		default:
			return fmt.Errorf("desktop notifications are unavailable on this platform")
		}
	}
}

type delivery struct {
	Route string `json:"route"`
	Key   string `json:"key"`
}

func readData[T any](store *state.Store, name string) (T, error) {
	var value T
	b, err := store.ReadData(name)
	if errors.Is(err, os.ErrNotExist) {
		return value, nil
	}
	if err != nil {
		return value, err
	}
	err = json.Unmarshal(b, &value)
	return value, err
}

func writeData(store *state.Store, name string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteData(name, b)
}

func deliver(ctx context.Context, store *state.Store, p preferences, routes map[string]route,
	pending []Item, now time.Time, override bool) error {
	if err := p.validate(routes); err != nil {
		return err
	}
	lock, err := lockfile.TryAcquire(filepath.Join(store.Dir(), "delivery.lock"), lockfile.Holder{})
	if err != nil {
		return err
	}
	defer lock.Release()
	log, err := readData[[]delivery](store, deliveriesFile)
	if err != nil {
		return err
	}
	active := make(map[string]bool, len(pending))
	for _, item := range pending {
		active[item.key()] = true
	}
	kept := slices.DeleteFunc(log, func(d delivery) bool {
		return !active[d.Key] || !slices.Contains(p.Routes, d.Route)
	})
	if len(kept) != len(log) {
		if err := writeData(store, deliveriesFile, kept); err != nil {
			return err
		}
	}
	seen := make(map[[2]string]bool, len(kept))
	for _, d := range kept {
		seen[[2]string{d.Route, d.Key}] = true
	}
	qh := effectiveQuietHours(p)
	quietNow := !override && qh != nil && qh.contains(now)
	var failed error
	for _, item := range pending {
		if quietNow && !item.Urgent {
			continue
		}
		if !override && item.Room != "" && slices.Contains(p.MutedRooms, item.Room) {
			continue
		}
		for _, name := range p.Routes {
			key := [2]string{name, item.key()}
			if seen[key] {
				continue
			}
			d := delivery{Route: name, Key: key[1]}
			if name != "web" {
				routeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := routes[name].send(routeCtx, item)
				cancel()
				if err != nil {
					failed = errors.Join(failed, fmt.Errorf("%s delivery failed: %w", name, err))
					continue
				}
			}
			kept = append(kept, d)
			if err := writeData(store, deliveriesFile, kept); err != nil {
				return errors.Join(failed, err)
			}
			seen[key] = true
		}
	}
	return failed
}

func webItems(store *state.Store, pending []Item) ([]Item, error) {
	log, err := readData[[]delivery](store, deliveriesFile)
	if err != nil {
		return nil, err
	}
	web := make(map[string]bool)
	for _, d := range log {
		if d.Route == "web" {
			web[d.Key] = true
		}
	}
	items := []Item{}
	for _, item := range pending {
		if web[item.key()] {
			items = append(items, item)
		}
	}
	return items, nil
}

func overrideReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > 256 || strings.ContainsAny(reason, "\r\n\x00") {
		return "", fmt.Errorf("an override requires a short, one-line reason")
	}
	return reason, nil
}
