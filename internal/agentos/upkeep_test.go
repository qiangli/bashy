package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/todo"
)

func upkeepFixture(t *testing.T) *updateFixture {
	f := newUpdateFixture(t, "v1.1.0")
	for _, k := range []string{"BASHY_UPKEEP", "BASHY_UPKEEP_BASHY", "BASHY_TODO_DIR", "BASHY_UPKEEP_CHANNEL", "BASHY_UPKEEP_INTERVAL", "BASHY_UPKEEP_BASHY_INTERVAL", "BASHY_UPKEEP_BASHY_CHANNEL"} {
		t.Setenv(k, "")
	}
	capacity, summary := upkeepCapacity, upkeepSummary
	upkeepCapacity = func(ctx context.Context) error { return ctx.Err() }
	upkeepSummary = func(string, string) error { return nil }
	t.Cleanup(func() { upkeepCapacity, upkeepSummary = capacity, summary })
	old := issue.Route
	issue.Route = nil
	t.Cleanup(func() { issue.Route = old })
	if err := os.MkdirAll(upkeepPath(""), 0700); err != nil {
		t.Fatal(err)
	}
	return f
}
func upkeepCLI(t *testing.T, args ...string) string {
	t.Helper()
	c := upkeepCmd()
	c.SetArgs(args)
	var out bytes.Buffer
	c.SetOut(&out)
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
func TestUpkeepSettings(t *testing.T) {
	upkeepFixture(t)
	check := func(mode, source string, flags ...string) {
		t.Helper()
		var r upkeepRun
		if err := json.Unmarshal([]byte(upkeepCLI(t, append([]string{"status", "--json"}, flags...)...)), &r); err != nil || r.Mode != (upkeepValue{mode, source}) {
			t.Fatal(r, err)
		}
	}
	check("apply", "shipped")
	if err := saveUpdateState(updateState{Mode: "notify"}); err != nil {
		t.Fatal(err)
	}
	check("notify", "update.mode")
	if err := os.WriteFile(upkeepPath("settings.json"), []byte(`{"default":{"mode":"fetch"},"targets":{"bashy":{"mode":"off","priority":"p3"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	check("off", "file.target")
	if !strings.Contains(upkeepCLI(t, "run"), `"result":"off"`) {
		t.Fatal("file off")
	}
	t.Setenv(updateCheckEnv, "notify")
	check("notify", updateCheckEnv)
	t.Setenv("BASHY_UPKEEP_BASHY", "apply")
	check("apply", "BASHY_UPKEEP_BASHY")
	t.Setenv("BASHY_UPKEEP", "off")
	check("off", "BASHY_UPKEEP")
	check("notify", "flag", "--mode", "notify")
	if !strings.Contains(upkeepCLI(t, "run"), `"result":"off"`) {
		t.Fatal("env off")
	}
	t.Setenv("BASHY_UPKEEP", "")
	if !strings.Contains(upkeepCLI(t, "run", "--mode", "off"), `"result":"off"`) {
		t.Fatal("flag off")
	}
	before := upkeepCLI(t, "log")
	upkeepCLI(t, "run", "--dry-run")
	if before != upkeepCLI(t, "log") {
		t.Fatal("dry run wrote ledger")
	}
}
func TestUpkeepDuty(t *testing.T) {
	upkeepFixture(t)
	if !slices.ContainsFunc(stewardDuties, func(d stewardDuty) bool { return d.Name == "upkeep" }) {
		t.Fatal("no duty")
	}
	if err := os.WriteFile(upkeepPath("settings.json"), []byte(`{"targets":{"bashy":{"priority":"p3"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	targets := upkeepTargets()
	other := targets[0]
	other.name = "another"
	other.priority = "p1"
	targets = append(targets, other)
	var order []string
	for i, target := range targets {
		targets[i].latest = func(context.Context) (string, error) { order = append(order, target.name); return "v1.2.0", nil }
	}
	for _, scheduled := range []bool{false, true, false} {
		if err := upkeepPass(t.Context(), io.Discard, upkeepOptions{mode: "notify", scheduled: scheduled}, targets); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(order, ",") != "another,bashy,another,bashy" {
		t.Fatal(order)
	}
	log := upkeepCLI(t, "log")
	if strings.Count(log, `"step":"notify"`) != 2 || strings.Count(log, `"step":"detect"`) != 4 {
		t.Fatal(log)
	}
	if !strings.Contains(upkeepCLI(t, "run", "--channel", "patch"), "no newer") {
		t.Fatal("patch channel")
	}
}

func TestUpkeepFailure(t *testing.T) {
	for _, mode := range []string{"repeat", "cooldown", "hold", "depth", "children", "wall", "capacity"} {
		t.Run(mode, func(t *testing.T) {
			f := upkeepFixture(t)
			calls, summaries := 0, 0
			upkeepSummary = func(string, string) error { summaries++; return nil }
			targets := upkeepTargets()
			targets[0].stage = func(context.Context, *upkeepRun) error {
				calls++
				if mode == "hold" {
					return errNeedsChange
				}
				return errors.New("bad checksum")
			}
			limits := map[string]string{"cooldown": "0s"}
			switch mode {
			case "cooldown":
				delete(limits, "cooldown")
			case "depth", "children":
				limits[mode] = "0"
			case "wall":
				limits["wall"] = "0s"
			case "capacity":
				upkeepCapacity = func(context.Context) error { return errors.New("spent") }
			}
			run := func() upkeepRun {
				var out bytes.Buffer
				err := upkeepPass(t.Context(), &out, upkeepOptions{limits: limits}, targets)
				var r upkeepRun
				if e := json.Unmarshal(out.Bytes(), &r); e != nil {
					t.Fatal(e, err)
				}
				return r
			}
			r := run()
			st, err := todo.UserStore("steward")
			if err != nil {
				t.Fatal(err)
			}
			if mode == "wall" || mode == "capacity" || mode == "children" || mode == "depth" {
				run()
				if summaries != 1 || r.Step != "stop" || mode != "depth" && calls > 0 {
					t.Fatal(calls, summaries, r)
				}
				return
			}
			b := r.Budgets[f.latest]
			if b == nil || b.Children != 4 || b.Attempts != 2 {
				t.Fatal(r)
			}
			var child *issue.Issue
			for _, id := range b.Findings {
				child, err = st.Finding(id)
			}
			if err != nil || child == nil || child.Parent != r.Root || child.Depth != 1 || child.Kind != "bug" {
				t.Fatal(child, err)
			}
			if ok, err := upkeepChildAllowed(t.Context(), st, child); err != nil || !ok {
				t.Fatal(ok, err)
			}
			run()
			if mode == "repeat" {
				run()
				run()
				if calls != 3 || summaries != 1 {
					t.Fatal(calls, summaries)
				}
				rows, err := st.List()
				if err != nil || len(rows) != 2 {
					t.Fatal(rows, err)
				}
				if ok, err := upkeepChildAllowed(t.Context(), st, child); err != nil || ok {
					t.Fatal(ok, err)
				}
			} else if calls != 1 {
				t.Fatal(calls)
			}
			if mode == "hold" {
				if b.Held != child.ID || b.Quarantined {
					t.Fatal(b)
				}
				if _, err := todo.SetStatus(st, child.ID, "done"); err != nil {
					t.Fatal(err)
				}
				run()
				if calls != 2 {
					t.Fatal(calls)
				}
			}
		})
	}
}
func TestUpkeepDetectionFailures(t *testing.T) {
	f := upkeepFixture(t)
	f.lookErr = errors.New("offline")
	st, _ := todo.UserStore("steward")
	for i := 1; i <= 3; i++ {
		if err := upkeepPass(t.Context(), io.Discard, upkeepOptions{}, upkeepTargets()); err == nil {
			t.Fatal("silent detection failure")
		}
		rows, err := st.List()
		if err != nil || i < 3 && len(rows) != 0 || i == 3 && len(rows) != 2 {
			t.Fatal(i, rows, err)
		}
	}
}
func TestUpkeepDeferred(t *testing.T) {
	upkeepFixture(t)
	targets := upkeepTargets()
	other := targets[0]
	other.name = "later"
	other.priority = "p2"
	var out bytes.Buffer
	if err := upkeepPass(t.Context(), &out, upkeepOptions{limits: map[string]string{"wall": "0s"}}, []upkeepTarget{other, targets[0]}); err != nil {
		t.Fatal(err)
	}
	last, err := upkeepHistory(nil)
	if err != nil || last["later"].Step != "deferred" || last["later"].Place != 2 || last["bashy"].Step != "stop" {
		t.Fatal(last, err)
	}
}

func TestUpkeepDescendantLimits(t *testing.T) {
	upkeepFixture(t)
	targets := upkeepTargets()
	targets[0].stage = func(context.Context, *upkeepRun) error { return errors.New("failure") }
	if err := upkeepPass(t.Context(), io.Discard, upkeepOptions{limits: map[string]string{"children": "2"}}, targets); err == nil {
		t.Fatal("expected failure")
	}
	st, _ := todo.UserStore("steward")
	rows, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	var parent string
	for _, it := range rows {
		if it.Depth == 1 {
			parent = it.ID
		}
	}
	f, err := issue.File(t.Context(), st, issue.Issue{Kind: "bug", Ref: "todo:" + parent, Text: "repair failed"})
	if err != nil {
		t.Fatal(err)
	}
	it, err := st.Finding(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := upkeepChildAllowed(t.Context(), st, it); err != nil || ok {
		t.Fatal("grandchild spent root allowance", ok, err)
	}
}

func TestUpkeepFrontDoor(t *testing.T) {
	upkeepFixture(t)
	if !isFrontDoorInvocation("upkeep") || cobraVerb("upkeep") == nil {
		t.Fatal("unregistered command")
	}
	// A mechanical root must not try to raise a second agent need.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := routeFiledIssue(ctx, issue.Filed{Created: true}, issue.Issue{Source: "upkeep", Kind: issue.KindUpgrade}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(upkeepPath("settings.json"), []byte(`{"default":{"budget":{"attempts":2,"wall":"1h"}},"targets":{"bashy":{"interval":"2h","channel":"major"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_UPKEEP_BASHY_WALL", "10m")
	t.Setenv("BASHY_UPKEEP_INTERVAL", "1h")
	t.Setenv("BASHY_UPKEEP_CHANNEL", "minor")
	var r upkeepRun
	if err := json.Unmarshal([]byte(upkeepCLI(t, "status", "--budget", "wall=5m", "--channel", "patch")), &r); err != nil {
		t.Fatal(err)
	}
	if r.Channel != (upkeepValue{"patch", "flag"}) || r.Interval != (upkeepValue{"1h", "BASHY_UPKEEP_INTERVAL"}) || r.Limits["wall"] != (upkeepValue{"5m", "flag"}) || r.Limits["attempts"] != (upkeepValue{"2", "file.default"}) {
		t.Fatal(r)
	}
}

func TestUpkeepHelp(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		out := skillHelpProcess(t, "skill", "upkeep", flag)
		for _, want := range []string{"~/.bashy/upkeep/settings.json", "BASHY_UPKEEP"} {
			if !bytes.Contains(out, []byte(want)) {
				t.Errorf("upkeep %s missing %q in %s", flag, want, out)
			}
		}
	}
}
