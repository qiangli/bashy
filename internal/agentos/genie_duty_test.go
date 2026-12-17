// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/atlas"
	fleetdispatch "github.com/qiangli/yoke/pkg/dispatch"
	"github.com/qiangli/yoke/pkg/execlog"
	"github.com/qiangli/yoke/pkg/llmbudget"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/state"
)

func TestGenieIdeaDutyScheduled(t *testing.T) {
	for _, d := range stewardDuties {
		if d.Name == "genie" && d.Interval > 0 && d.Timeout > 0 && slices.Contains(d.Effects, atlas.EffRead) && slices.Contains(d.Effects, atlas.EffWrite) && !slices.Contains(d.Effects, atlas.EffNet) {
			return
		}
	}
	t.Fatal("missing local genie duty")
}

func TestGenieIdeaTick(t *testing.T) {
	const owner = "owner"
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_EXECHIST", "")
	writer := execlog.Open(execlog.DefaultRoot())
	defer writer.Close()
	appendRecord := func(argv ...string) {
		t.Helper()
		status := 0
		if err := writer.Append(execlog.Record{Cmd: argv[0], Exit: &status, Observed: true}, execlog.Scrub(nil, argv, "", execlog.TemplateOpts{}), "fixture"); err != nil {
			t.Fatal(err)
		}
	}
	var wishes []shape.Wish
	var visited []string
	var runs int
	d := genieDeps{
		retire: func(context.Context, string, string, time.Time) error { runs++; return nil },
		visits: func(string) ([]string, error) { return visited, nil },
		budget: func(_ context.Context, _ time.Time, apps []string) ([]string, error) { return apps, nil },
		today:  func(_ context.Context, _, _ string, w shape.Wish) error { wishes = append(wishes, w); return nil },
		newApp: func(_ context.Context, _, _, _ string, w shape.Wish) error { wishes = append(wishes, w); return nil },
	}
	tick := func(n int) {
		t.Helper()
		wishes = nil
		if err := genieTick(t.Context(), home, owner, time.Now(), d); err != nil || len(wishes) != n {
			t.Fatalf("wanted %d, got %+v %v", n, wishes, err)
		}
	}
	appendRecord("today", "--json")
	tick(0)
	for range 2 {
		appendRecord("bashy", "today", "--json")
	}
	for range 3 {
		appendRecord("today", "ask", "private question")
	}
	tick(1)
	w := wishes[0]
	if w.Source.Kind != "genie" || w.Source.Ref != "today-compact" || !strings.Contains(w.Request, "opened Today 3 times") || !strings.Contains(w.Request, w.Evidence) {
		t.Fatal(w)
	}
	store, _ := state.OpenAt(home, "today", owner)
	if err := store.Write(state.State{Lessons: map[string]int{"today-details": 1}}); err != nil {
		t.Fatal(err)
	}
	tick(1)
	if wishes[0].Source.Ref != "today-details" {
		t.Fatalf("positive lesson lost tie: %v", wishes)
	}
	if err := store.Write(state.State{Lessons: map[string]int{"today-compact": -1, "today-details": -1}}); err != nil {
		t.Fatal(err)
	}
	tick(0)
	appendRecord("fetch", "--md", "https://example.invalid/private")
	appendRecord("read", "https://example.invalid/other")
	tick(0)
	visited = []string{"https://example.invalid/third"}
	tick(1)
	w = wishes[0]
	if !strings.HasPrefix(w.Source.Ref, "reading-") || strings.Contains(w.Request+w.Evidence+w.Source.Ref, "example") || !strings.Contains(w.Evidence, "3 times") {
		t.Fatal(w)
	}
	if err := state.LogAuto(home, state.AutoDecision{Principal: owner, Source: "genie", Event: "trigger", Ref: w.Source.Ref}); err != nil {
		t.Fatal(err)
	}
	tick(0)
	for range 3 {
		appendRecord("search", "private topic")
	}
	tick(1)
	if strings.Contains(wishes[0].Request+wishes[0].Source.Ref, "private") {
		t.Fatal(wishes)
	}
	before := runs
	if err := state.SetAuto(home, false); err != nil {
		t.Fatal(err)
	}
	tick(0)
	if runs != before {
		t.Fatal("off still ran duty")
	}
}

func TestGenieIdeaPriority(t *testing.T) {
	now := time.Now()
	reset := now.Add(time.Hour)
	half, surplus := 0.5, 30.
	q := fleetdispatch.Reading{Lane: llmbudget.LaneSubscription, ResetAt: &reset, Headroom: &half, Surplus: &surplus}
	fr := &resources.FleetResources{IdleAgents: []fleetdispatch.Agent{{Name: "idle", Quota: q}}}
	apps := []string{"today"}
	if got := genieSlots(now, apps, nil, fr); !slices.Equal(got, apps) {
		t.Fatal(got)
	}
	for _, pending := range []fleetdispatch.Item{{Kind: "todo", Priority: "p3"}, {Kind: "submitted"}} {
		if got := genieSlots(now, apps, []fleetdispatch.Item{pending}, fr); len(got) != 0 {
			t.Fatal("displaced pending work", got)
		}
	}
	for _, lane := range []llmbudget.Lane{llmbudget.LaneAPIKey, ""} {
		fr.IdleAgents[0].Quota.Lane = lane
		if got := genieSlots(now, apps, nil, fr); len(got) != 0 {
			t.Fatal("metered or unknown lane", got)
		}
	}
	q.Surplus = nil
	fr.IdleAgents[0].Quota = q
	if got := genieSlots(now, apps, nil, fr); len(got) != 0 {
		t.Fatal("unmeasured surplus", got)
	}
}
