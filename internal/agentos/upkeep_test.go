package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/qiangli/yoke/pkg/issue"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func upkeepFixture(t *testing.T) *updateFixture {
	f := newUpdateFixture(t, "v1.1.0")
	for _, k := range []string{"BASHY_UPKEEP", "BASHY_UPKEEP_BASHY", "BASHY_TODO_DIR", "BASHY_UPKEEP_CHANNEL", "BASHY_UPKEEP_INTERVAL", "BASHY_UPKEEP_BASHY_INTERVAL", "BASHY_UPKEEP_BASHY_CHANNEL"} {
		t.Setenv(k, "")
	}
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
