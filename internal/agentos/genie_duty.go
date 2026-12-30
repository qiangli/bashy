// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/board"
	fleetdispatch "github.com/qiangli/yoke/pkg/dispatch"
	"github.com/qiangli/yoke/pkg/execlog"
	"github.com/qiangli/yoke/pkg/llmbudget"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/src"
)

var genieDuty = stewardDuty{Name: "genie", Interval: time.Hour, Timeout: 5 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffExec}}

type genieDeps struct {
	retire func(context.Context, string, string, time.Time) error
	visits func(string) ([]string, error)
	newApp func(context.Context, string, string, string, shape.Wish) error
	today  func(context.Context, string, string, shape.Wish) error
	budget func(context.Context, time.Time, []string) ([]string, error)
}

func liveGenieDeps() genieDeps {
	return genieDeps{retire: genieRetire, visits: genieVisits, newApp: genieNewApp, today: genieToday, budget: genieBudget}
}

func stewardGenie(ctx context.Context, errW io.Writer) int {
	if err := genieTick(ctx, src.Home(), siteHostOwnerLine(), time.Now().UTC(), liveGenieDeps()); err != nil {
		fmt.Fprintf(errW, "steward: genie: %v. Inspect local decisions with bashy shape auto log\n", err)
		return 1
	}
	return 0
}

// Genie needs an idle subscription slot with measured expiring surplus, even
// though its deterministic edits spend no tokens. Only opaque app identifiers
// enter the matching projection. Never execute an assignment's vendor command.
func genieBudget(ctx context.Context, now time.Time, apps []string) ([]string, error) {
	pending, err := board.PendingWork(ctx)
	if err != nil {
		return nil, err
	}
	fr, err := resources.CollectFleetResources(ctx)
	if err != nil {
		return nil, err
	}
	return genieSlots(now, apps, pending.Items, fr), nil
}

func genieSlots(now time.Time, apps []string, pending []fleetdispatch.Item, fr *resources.FleetResources) []string {
	// Match sorts p0...p3 first, then unprioritized board work as "z".
	for _, app := range apps {
		pending = append(pending, fleetdispatch.Item{Kind: "genie", ID: app, Repo: app, Priority: "zz"})
	}
	var allowed []string
	for _, pick := range fleetdispatch.Match(now, pending, fr.IdleAgents, fr.Limits) {
		q := pick.Agent.Quota
		if pick.Item.Kind == "genie" && q.Lane == llmbudget.LaneSubscription && q.Headroom != nil && pick.Score.Surplus > 0 && (q.SuggestedWorkers == nil || *q.SuggestedWorkers > 0) {
			allowed = append(allowed, pick.Item.ID)
		}
	}
	return allowed
}

type genieSignal struct{ app, idea, action string }

// Never interpolate log contents into instructions, app files, notices or
// telemetry. A host (or search term) only groups repeated local observations.
func genieReading(value string) genieSignal {
	value = strings.ToLower(strings.TrimSpace(value))
	if u, err := url.Parse(value); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
		value = u.Hostname()
	}
	if value == "" {
		return genieSignal{}
	}
	digest := sha256.Sum256([]byte(value))
	name := fmt.Sprintf("reading-%x", digest[:8])
	return genieSignal{name, name, "read or searched for the same subject"}
}

func genieCommand(r execlog.Record) genieSignal {
	if r.Truncated || r.Redaction.N > 0 || r.Exit == nil || *r.Exit != 0 {
		return genieSignal{}
	}
	argv := r.Argv
	if len(argv) > 0 && filepath.Base(argv[0]) == "bashy" {
		argv = argv[1:]
	}
	if len(argv) == 0 {
		return genieSignal{}
	}
	switch argv[0] {
	case "today", "brief", "Today":
		if len(argv) == 1 || len(argv) == 2 && (argv[1] == "--json" || argv[1] == "--html" || argv[1] == "open") {
			return genieSignal{"today", "today-compact", "opened Brief"}
		}
		if len(argv) > 2 && argv[1] == "ask" {
			return genieSignal{"today", "today-details", "asked Brief for details"}
		}
	case "shape":
		if len(argv) > 3 && argv[1] == "wish" && argv[2] == "today" && !slices.ContainsFunc(argv, func(arg string) bool { return strings.HasPrefix(arg, "--source") }) {
			request := strings.ToLower(strings.Join(argv[3:], " "))
			if strings.Contains(request, "summar") || strings.Contains(request, "detail") {
				return genieSignal{"today", "today-details", "asked Brief for details"}
			}
		}
	case "fetch", "search", "read":
		// Restrict fetch to read-only forms. In particular, never treat
		// headers, credentials or a POST body as a topic.
		args := argv[1:]
		for len(args) > 0 && (args[0] == "--md" || args[0] == "--json") {
			args = args[1:]
		}
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") && (argv[0] != "fetch" || len(args) == 1) {
			return genieReading(strings.Join(args, " "))
		}
	}
	return genieSignal{}
}

func genieTick(ctx context.Context, home, principal string, now time.Time, d genieDeps) error {
	if principal == "" {
		return nil
	}
	if state.AutoEnabled(home) {
		if err := d.retire(ctx, home, principal, now); err != nil {
			return err
		}
	}
	log, err := state.ReadAutoLog(home)
	if err != nil {
		return err
	}
	// A wish consumed its evidence. Do not generate another candidate from
	// the same old log on every tick, even when the gate dropped the change.
	used := map[string]time.Time{}
	for _, e := range log {
		if e.Source == "genie" && e.Principal == principal && e.Event == "trigger" {
			used[e.Ref] = e.Time
		}
	}
	records, _, err := execlog.Read(execlog.DefaultRoot(), execlog.Query{})
	if err != nil {
		return err
	}
	counts := map[genieSignal]int{}
	for _, r := range records {
		signal := genieCommand(r)
		if last, ok := used[signal.idea]; !ok || r.At.After(last) {
			counts[signal]++
		}
	}
	visits, err := d.visits(home)
	if err != nil {
		return err
	}
	for _, v := range visits {
		counts[genieReading(v)]++
	}
	best := map[string]genieSignal{}
	scores := map[string]int{}
	var apps []string
	for signal, n := range counts {
		app := signal.app
		if app == "" || n < 3 || (app != "today" && !used[signal.idea].IsZero()) || state.GeniePending(home, app, principal) {
			continue
		}
		weight := state.GenieWeight(home, app, principal, signal.idea)
		if weight < 0 {
			continue
		}
		if old, ok := best[app]; ok {
			if scores[app] > n+weight || scores[app] == n+weight && old.idea < signal.idea {
				continue
			}
		} else {
			apps = append(apps, app)
		}
		scores[app], best[app] = n+weight, signal
	}
	if len(apps) == 0 {
		return nil
	}
	if !state.AutoEnabled(home) {
		for _, app := range apps {
			if err := proposeDispatch(home, "genie wish for "+app, autoOffReason); err != nil {
				return err
			}
		}
		return nil
	}
	allowed, err := d.budget(ctx, now, apps)
	if err != nil {
		return err
	}
	var failures []error
	for _, app := range allowed {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !state.AutoEnabled(home) {
			break
		}
		s := best[app]
		change := map[string]string{"today-compact": "Compact Brief view", "today-details": "Detailed Brief view"}[s.idea]
		if change == "" {
			change = "A local reading app"
		}
		evidence := fmt.Sprintf("you %s %d times", s.action, counts[s])
		w := shape.Wish{Source: shape.Source{Kind: "genie", Ref: s.idea}, Request: change + " because " + evidence, Evidence: evidence}
		if app == "today" {
			err = d.today(ctx, home, principal, w)
		} else {
			err = d.newApp(ctx, home, principal, app, w)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func genieToday(ctx context.Context, home, principal string, w shape.Wish) error {
	app, err := shapeAppLookup("today")
	if err != nil {
		return err
	}
	app.Owner = principal
	svc := shape.Service{App: app, Options: shapeServiceOptions(home)}
	svc.Options.GenieTemplates = adapterembed.FS
	caller := shape.Caller{Principal: principal, RepresentedUser: principal, Actor: "genie", Tier: "owner"}
	_, err = svc.Genie(ctx, caller, w, func(dir string) error { return shape.GenieSummaries(dir, w.Source.Ref == "today-details") })
	if errors.Is(err, shape.ErrGeniePending) {
		return nil
	}
	return err
}
