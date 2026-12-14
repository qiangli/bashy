// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Tests for the workflow Bash# command: every starter is valid YAML with the
// fields an agent needs, names only roles that its links declare, and the
// owner's copy is created once and then preferred.
package workflow

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

var starters = []string{"group-shaping", "meeting", "hand-off", "share-and-shape", "auto-issue-resolution", "build-release-install", "plan-work-review", "video-production"}

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
)

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("bashy repository root (cmd/bashy) not found above test file")
		}
		dir = parent
	}
}

// bashyBin is WORKFLOW_TEST_BASHY when set (an already built candidate), else
// a build of ./cmd/bashy.
func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture paths")
	}
	if bin := os.Getenv("WORKFLOW_TEST_BASHY"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		dir, err := os.MkdirTemp("", "workflow-*")
		if err != nil {
			buildErr = err
			return
		}
		bin := filepath.Join(dir, "bashy")
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = moduleRoot(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = &buildError{err, string(out)}
			return
		}
		buildBin = bin
	})
	if buildErr != nil {
		t.Fatalf("build ./cmd/bashy: %v", buildErr)
	}
	return buildBin
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

func run(t *testing.T, home string, args ...string) (string, int) {
	t.Helper()
	return runWithEnv(t, home, nil, args...)
}

func runWithEnv(t *testing.T, home string, extraEnv []string, args ...string) (string, int) {
	t.Helper()
	script := filepath.Join(moduleRoot(t), "examples", "workflow", "workflow.bsh")
	cmd := exec.Command(bashyBin(t), append([]string{"--bashsharp", script}, args...)...)
	cmd.Env = append(append(os.Environ(), "BASHY_HOME="+home, "BASHY_HINTS=off"), extraEnv...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

type workflowDef struct {
	Name     string            `yaml:"name"`
	Summary  string            `yaml:"summary"`
	Minimum  string            `yaml:"minimum"`
	Budget   map[string]any    `yaml:"budget"`
	Overdue  string            `yaml:"overdue"`
	ProvenBy []string          `yaml:"proven_by"`
	Roles    map[string]string `yaml:"roles"`
	Links    []struct {
		Role  string `yaml:"role"`
		Agent string `yaml:"agent"`
	} `yaml:"links"`
	Steps []struct {
		ID       string `yaml:"id"`
		Actor    string `yaml:"actor"`
		Via      string `yaml:"via"`
		Does     string `yaml:"does"`
		Expect   string `yaml:"expect"`
		Escalate string `yaml:"escalate"`
	} `yaml:"steps"`
}

func TestStartersAreCompleteRecipes(t *testing.T) {
	home := t.TempDir()
	out, code := run(t, home, "list")
	if code != 0 || strings.Fields(out) == nil {
		t.Fatalf("list: exit %d: %s", code, out)
	}
	for _, name := range starters {
		if !strings.Contains(out, name) {
			t.Errorf("list misses %s:\n%s", name, out)
		}
		text, code := run(t, home, "show", name)
		if code != 0 {
			t.Fatalf("show %s: exit %d: %s", name, code, text)
		}
		var w workflowDef
		if err := yaml.Unmarshal([]byte(text), &w); err != nil {
			t.Fatalf("%s is not valid YAML: %v\n%s", name, err, text)
		}
		if w.Budget["time"] == nil || !strings.Contains(w.Overdue, "escalate") {
			t.Errorf("%s: every workflow needs a budget with at least time and an overdue escalation: budget %v overdue %q", name, w.Budget, w.Overdue)
		}
		if !strings.Contains(w.Minimum, "one person") || !strings.Contains(w.Minimum, "one assistant") {
			t.Errorf("%s: must declare that one person and one assistant suffice, got %q", name, w.Minimum)
		}
		if w.Name != name || w.Summary == "" || len(w.ProvenBy) == 0 || len(w.Links) == 0 || len(w.Steps) == 0 {
			t.Fatalf("%s: missing name, summary, proven_by, links or steps: %+v", name, w)
		}
		actors := map[string]bool{"owner": true, "owner-policy": true, "outsider": true}
		for r := range w.Roles {
			actors[r] = true
		}
		for _, l := range w.Links {
			if l.Role == "" || l.Agent == "" {
				t.Errorf("%s: link without role or agent: %+v", name, l)
			}
			actors[l.Role] = true
		}
		for _, s := range w.Steps {
			if s.ID == "" || s.Actor == "" || s.Via == "" || s.Does == "" || s.Expect == "" {
				t.Errorf("%s step %q: missing id, actor, via, does or expect", name, s.ID)
			}
			if !actors[s.Actor] {
				t.Errorf("%s step %q: actor %q is not a declared role or link", name, s.ID, s.Actor)
			}
		}
	}
}

func TestInitWritesTheOwnersCopyOnce(t *testing.T) {
	home := t.TempDir()
	if out, code := run(t, home, "init", "meeting"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, out)
	}
	dest := filepath.Join(home, "workflows", "meeting.yaml")
	if err := os.WriteFile(dest, []byte("name: meeting\nsummary: reshaped by the owner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ := run(t, home, "show", "meeting"); !strings.Contains(out, "reshaped by the owner") {
		t.Fatalf("show does not prefer the owner's copy:\n%s", out)
	}
	if out, code := run(t, home, "init", "meeting"); code != 1 || !strings.Contains(out, "owner's copy") {
		t.Fatalf("second init must refuse: exit %d: %s", code, out)
	}
	if out, _ := run(t, home, "list"); !strings.Contains(out, "meeting (owner copy)") {
		t.Fatalf("list does not mark the owner's copy:\n%s", out)
	}
	if _, code := run(t, home, "init", "meeting", "--force"); code != 0 {
		t.Fatal("init --force must replace the copy")
	}
	if out, _ := run(t, home, "show", "meeting"); strings.Contains(out, "reshaped by the owner") {
		t.Fatal("--force did not restore the starter")
	}
}

func TestUsageAndUnknownNames(t *testing.T) {
	home := t.TempDir()
	for _, args := range [][]string{{}, {"show"}, {"bogus"}, {"init", "meeting", "--nope"}} {
		if _, code := run(t, home, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if _, code := run(t, home, "show", "nope"); code != 1 {
		t.Error("show of an unknown workflow must exit 1")
	}
	if _, code := run(t, home, "init", "nope"); code != 1 {
		t.Error("init of a non-starter must exit 1")
	}
	if out, code := run(t, home, "--skill"); code != 0 || !strings.Contains(out, "name: workflow") || !strings.Contains(out, "Roles are personas") || !strings.Contains(out, "No role has a fixed count") || !strings.Contains(out, "has a budget") || !strings.Contains(out, "is the point of contact: the admin") {
		t.Errorf("--skill: exit %d: %s", code, out)
	}
}

func TestWorkflowRunTimebox(t *testing.T) {
	home := t.TempDir()
	fakeBashy := filepath.Join(home, "fake-bashy")
	fake := `#!/bin/sh
set -eu
test "$1" = approve
case "$2" in
request)
    test "$3 $4 $5 $6" = "--json --kind decision --key"
    test "${10} ${11}" = "--deadline 1h"
    printf '%s\n' "$*" >> "$BASHY_HOME/requests"
    printf '{"id":"test-approval"}\n'
    ;;
show)
    test "$3" = --json
    grep -F -- "${4#key:}" "$BASHY_HOME/requests" >/dev/null
    printf '{"id":"test-approval"}\n'
    ;;
*) exit 2 ;;
esac
`
	if err := os.WriteFile(fakeBashy, []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	at := func(now string, args ...string) string {
		t.Helper()
		out, code := runWithEnv(t, home, []string{"WORKFLOW_NOW=" + now, "WORKFLOW_BASHY_BIN=" + fakeBashy}, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		return strings.TrimSpace(out)
	}
	const start = "2026-12-02T12:00:00Z"
	const onTime = "2026-12-02T13:59:59Z"
	const late = "2026-12-02T14:00:01Z"
	if got := at(start, "start", "meeting", "--id", "open-run"); got != "open-run" {
		t.Fatalf("start returned %q", got)
	}
	finished := at(start, "start", "meeting")
	if finished == "" || finished == "open-run" {
		t.Fatalf("invalid generated ID %q", finished)
	}
	at(onTime, "finish", finished, "failed")
	logPath := filepath.Join(home, "requests")
	if got := at(onTime, "overdue", "--escalate"); got != "" {
		t.Fatalf("on-time scan: %s", got)
	}
	if got := at(late, "overdue"); !strings.Contains(got, "open-run (meeting) overdue: time budget exhausted at 2026-12-02T14:00:00+00:00") || strings.Contains(got, finished) {
		t.Fatalf("overdue scan: %s", got)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("listing or on-time scan touched the approval queue: %v", err)
	}
	if got := at(late, "overdue", "--escalate"); !strings.Contains(got, "(approval test-approval)") || strings.Contains(got, finished) {
		t.Fatalf("escalation: %s", got)
	}
	if got := at(late, "overdue", "--escalate"); !strings.Contains(got, "(approval test-approval)") || strings.Contains(got, finished) {
		t.Fatalf("second scan: %s", got)
	}

	// Retain the key but remove the receipt to simulate interruption after the
	// approval was queued. The next scan must recover the original decision.
	path := filepath.Join(home, "workflows", "runs", "open-run.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	budget, _ := record["budget"].(map[string]any)
	if record["approval_id"] != "test-approval" || record["approval_key"] == "" || budget["time"] != "2h" {
		t.Fatalf("unexpected run record: %v", record)
	}
	delete(record, "approval_id")
	raw, err = json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := at(late, "overdue", "--escalate"); !strings.Contains(got, "(approval test-approval)") {
		t.Fatalf("approval recovery: %s", got)
	}
	raw, err = os.ReadFile(logPath)
	if err != nil || strings.Count(string(raw), "\n") != 1 {
		t.Fatalf("expected exactly one escalation, got %q (%v)", raw, err)
	}
	at(late, "finish", "open-run")
	if got := at(late, "overdue", "--escalate"); got != "" {
		t.Fatalf("finished scan: %s", got)
	}
}

func TestWorkflowRunUsesOwnerTimebox(t *testing.T) {
	for timebox, days := range map[string]int{"1d": 1, "7d": 7, "3d per item": 3} {
		t.Run(timebox, func(t *testing.T) {
			home := t.TempDir()
			if out, code := run(t, home, "init", "meeting"); code != 0 {
				t.Fatalf("init: exit %d: %s", code, out)
			}
			path := filepath.Join(home, "workflows", "meeting.yaml")
			if err := os.WriteFile(path, []byte("name: meeting\ntimebox: \""+timebox+"\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			start := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
			env := []string{"WORKFLOW_NOW=" + start.Format(time.RFC3339)}
			if out, code := runWithEnv(t, home, env, "start", "meeting", "--id", "one"); code != 0 {
				t.Fatalf("start: exit %d: %s", code, out)
			}
			raw, err := os.ReadFile(filepath.Join(home, "workflows", "runs", "one.json"))
			if err != nil {
				t.Fatal(err)
			}
			var record struct {
				Due    time.Time         `json:"due"`
				Budget map[string]string `json:"budget"`
			}
			if err := json.Unmarshal(raw, &record); err != nil {
				t.Fatal(err)
			}
			if record.Budget["time"] != timebox || !record.Due.Equal(start.AddDate(0, 0, days)) {
				t.Fatalf("unexpected run deadline: %s", raw)
			}
		})
	}
}

func TestWorkflowCostCatalogAndBudget(t *testing.T) {
	home := t.TempDir()
	workflowDir := filepath.Join(home, "workflows")
	fakeBashy := filepath.Join(home, "fake-bashy")
	fake := `#!/bin/sh
set -eu
case "$*" in
    "llm usage --json --since 0") cat "$BASHY_HOME/usage.json" ;;
    "approve request --json --kind decision --key "*)
        printf '%s\n' "$*" >> "$BASHY_HOME/requests"
        printf '{"id":"budget-decision"}\n'
        ;;
    *) exit 2 ;;
esac
`
	write := func(path, data string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(fakeBashy, fake, 0o700)
	env := []string{"WORKFLOW_NOW=2026-12-02T12:00:00Z", "WORKFLOW_BASHY_BIN=" + fakeBashy}
	call := func(args ...string) string {
		t.Helper()
		out, code := runWithEnv(t, home, env, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		return strings.TrimSpace(out)
	}
	if got := call("costs"); !strings.Contains(got, "gpu-hour: {dollars: 2.50}") {
		t.Fatalf("starter cost catalog: %s", got)
	}
	catalogPath := filepath.Join(workflowDir, "costs.yaml")
	call("costs", "init")
	const catalog = `gpu-hour: {dollars: 2.50}
points: {person-hour: 0.5}
person-hour: {dollars: 40}
widgets: {}
llm-tokens: {source: bashy llm usage}
`
	write(catalogPath, catalog, 0o600)
	call("costs", "check")
	write(filepath.Join(workflowDir, "sample.yaml"), `name: sample
budget: {time: 1d, dollars: 200, person-hour: 5, widgets: 4, tokens: 250}
usage_peers: [sample-agent]
`, 0o600)
	usageFile := filepath.Join(home, "usage.json")
	write(usageFile, `{"schema":"bashy-llm-usage-v1","principals":[{"principal":"peer:sample-agent","prompt_tokens":100,"completion_tokens":50,"cost_usd":1.1}]}`, 0o600)
	call("start", "sample", "--id", "budget-run")
	if got := call("overdue", "--escalate", "--json"); got != "[]" {
		t.Fatalf("new run pulled in historical spend: %s", got)
	}
	// Dollars converts inversely into GPU hours when that dimension is budgeted.
	write(filepath.Join(workflowDir, "inverse.yaml"), "budget: {time: 1d, gpu-hour: 3}\n", 0o600)
	call("start", "inverse", "--id", "inverse-run")
	call("charge", "inverse-run", "dollars=7.50")
	if got := call("overdue"); !strings.Contains(got, "gpu-hour budget exhausted (3") {
		t.Fatalf("inverse conversion: %s", got)
	}
	call("finish", "inverse-run")
	write(usageFile, `{"schema":"bashy-llm-usage-v1","principals":[{"principal":"peer:unrelated","prompt_tokens":99999,"cost_usd":99999},{"principal":"peer:sample-agent","prompt_tokens":300,"completion_tokens":100,"cost_usd":1.35}]}`, 0o600)
	call("charge", "budget-run", "gpu-hour=3", "points=10", "widgets=4", "unknown=2", "llm-tokens=1")
	call("charge", "budget-run", "llm-tokens=1")
	report := call("overdue", "--json", "--escalate")
	for _, want := range []string{
		`"dimension": "dollars"`, `"spent": "207.75"`,
		`"dimension": "person-hour"`, `"dimension": "widgets"`,
		`"dimension": "tokens"`, `"spent": "250"`, `"approval_id": "budget-decision"`,
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %s: %s", want, report)
		}
	}
	call("overdue", "--escalate")
	requests, err := os.ReadFile(filepath.Join(home, "requests"))
	if err != nil || strings.Count(string(requests), "\n") != 1 || !strings.Contains(string(requests), "charges gpu-hour=3, points=10, llm-tokens=250") {
		t.Fatalf("expected one decision naming the charges, got %q (%v)", requests, err)
	}
	raw, err := os.ReadFile(filepath.Join(workflowDir, "runs", "budget-run.json"))
	if err != nil || !strings.Contains(string(raw), `"unknown": "2"`) {
		t.Fatalf("unchained unit was not kept raw: %s (%v)", raw, err)
	}
	call("finish", "budget-run")
	if got := call("overdue", "--json"); got != "[]" {
		t.Fatalf("finished budget run: %s", got)
	}
	write(catalogPath, strings.Replace(catalog, "points: {person-hour: 0.5}", "points: {person-hour: 0.5, dollars: 30}", 1), 0o600)
	if out, code := runWithEnv(t, home, env, "costs", "check"); code != 1 || !strings.Contains(out, "conflicting rates") {
		t.Fatalf("costs check: exit %d: %s", code, out)
	}
	call("start", "sample", "--id", "shortest-run")
	call("charge", "shortest-run", "points=10")
	report = call("overdue", "--json")
	if !strings.Contains(report, `"spent": "300"`) {
		t.Fatalf("direct rate did not win: %s", report)
	}
}

func TestWorkflowChainLinkUnlink(t *testing.T) {
	home := t.TempDir()
	fakeBashy := filepath.Join(home, "fake-bashy")
	fake := "#!/bin/sh\nset -eu\nif [ \"$1\" = agent ] && [ \"$2\" = show ]; then\n  case \"$3\" in test-agent|contractor-agent) printf 'agent %s\\n' \"$3\"; exit 0;; *) exit 1;; esac\nfi\nexit 2\n"
	if err := os.WriteFile(fakeBashy, []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"WORKFLOW_BASHY_BIN=" + fakeBashy}
	call := func(args ...string) string {
		t.Helper()
		out, code := runWithEnv(t, home, env, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		return out
	}
	if out, code := runWithEnv(t, home, env, "init", "meeting"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, out)
	}
	// Solo: every role falls back to owner, and owner is the point of contact.
	solo := call("chain", "meeting")
	for _, want := range []string{"member: owner", "owner: owner", "point of contact: owner"} {
		if !strings.Contains(solo, want) {
			t.Errorf("solo chain lacks %q:\n%s", want, solo)
		}
	}
	call("link", "meeting", "admin", "person:alice")
	call("link", "meeting", "admin", "test-agent")
	call("link", "meeting", "contractor", "contractor-agent")
	chain := call("chain", "meeting")
	for _, want := range []string{"admin: person:alice, test-agent", "contractor: contractor-agent", "point of contact: person:alice"} {
		if !strings.Contains(chain, want) {
			t.Errorf("chain lacks %q:\n%s", want, chain)
		}
	}
	// Idempotent re-link: still exactly one contractor-agent.
	call("link", "meeting", "contractor", "contractor-agent")
	if got := call("chain", "meeting"); strings.Count(got, "contractor-agent") != 1 {
		t.Errorf("re-link not idempotent:\n%s", got)
	}
	// Unknown agent is refused and leaves the chain unchanged.
	if out, code := runWithEnv(t, home, env, "link", "meeting", "admin", "no-such-agent"); code != 1 || !strings.Contains(out, "unknown agent") {
		t.Errorf("unknown agent: exit %d: %s", code, out)
	}
	if got := call("chain", "meeting"); strings.Contains(got, "no-such-agent") {
		t.Errorf("refused agent was linked:\n%s", got)
	}
	// Unlink returns the role to owner; removing the admin restores owner as contact.
	call("unlink", "meeting", "contractor", "contractor-agent")
	call("unlink", "meeting", "admin", "person:alice")
	call("unlink", "meeting", "admin", "test-agent")
	after := call("chain", "meeting")
	for _, want := range []string{"contractor: owner", "admin: owner", "point of contact: owner"} {
		if !strings.Contains(after, want) {
			t.Errorf("after unlink lacks %q:\n%s", want, after)
		}
	}
	// A holder whose agent was removed reads as missing, not as a delegate.
	call("link", "meeting", "contractor", "contractor-agent")
	emptyFake := filepath.Join(home, "fake-bashy-empty")
	if err := os.WriteFile(emptyFake, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	out, code := runWithEnv(t, home, []string{"WORKFLOW_BASHY_BIN=" + emptyFake}, "chain", "meeting")
	if code != 0 || !strings.Contains(out, "contractor: contractor-agent (missing)") {
		t.Errorf("missing agent: exit %d: %s", code, out)
	}
	// The owner's YAML copy persisted the holders (via the lens round-trip).
	raw, err := os.ReadFile(filepath.Join(home, "workflows", "meeting.yaml"))
	if err != nil || !strings.Contains(string(raw), "contractor-agent") {
		t.Errorf("owner copy lacks holder: %v\n%s", err, raw)
	}
}

func TestDefaultInitAndRunner(t *testing.T) {
	home := t.TempDir()
	if out, code := run(t, home, "init"); code != 0 {
		t.Fatalf("default init: %d %s", code, out)
	}
	defaultYAML, err := os.ReadFile(filepath.Join(home, "workflows", "default.yaml"))
	if err != nil || !strings.Contains(string(defaultYAML), "name: default") || !strings.Contains(string(defaultYAML), "holders: [owner]") || strings.Contains(string(defaultYAML), "agent: codex") {
		t.Fatalf("default owner copy: %s %v", defaultYAML, err)
	}
	fake := filepath.Join(home, "fake-bashy")
	script := `#!/bin/sh
set -eu
case "$1 $2" in
  "agent show") test "$3" = worker ;;
  "delegate worker")
    printf '%s\n' "$*" >> "$BASHY_HOME/delegations"
    if test -f "$BASHY_HOME/fail"; then exit 1; fi
    printf '{"usage":{"input":2,"output":3,"cost_usd":0.25}}\n'
    ;;
  "approve request")
    printf '%s\n' "$*" >> "$BASHY_HOME/requests"
    printf '{"id":"decision-1"}\n'
    ;;
  "approve show")
    if test -f "$BASHY_HOME/allow"; then
      printf '{"id":"decision-1","state":"allow"}\n'
    else
      printf '{"id":"decision-1","state":"pending"}\n'
    fi
    ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"WORKFLOW_BASHY_BIN=" + fake, "WORKFLOW_NOW=2026-12-02T12:00:00Z"}
	writeRecipe := func(name, steps, budget string) {
		t.Helper()
		body := "name: " + name + "\nbudget: " + budget + "\nlinks:\n  - {role: owner, holders: [worker]}\nsteps:\n" + steps
		if err := os.WriteFile(filepath.Join(home, "workflows", name+".yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	call := func(name string) map[string]any {
		t.Helper()
		if out, code := runWithEnv(t, home, env, "run", name, "--id", name+"-run"); code != 0 {
			t.Fatalf("run %s: %d %s", name, code, out)
		}
		raw, err := os.ReadFile(filepath.Join(home, "workflows", "runs", name+"-run.json"))
		if err != nil {
			t.Fatal(err)
		}
		var record map[string]any
		if err := json.Unmarshal(raw, &record); err != nil {
			t.Fatal(err)
		}
		return record
	}
	step := "  - {id: work, actor: owner, via: bashy todo, does: work item, expect: result}\n"
	writeRecipe("solo", step+"  - {id: finish, actor: owner, via: bashy todo, does: finish item, expect: receipt}\n", "{time: 1d, tokens: 20, dollars: 2}")
	if r := call("solo"); r["result"] != "ok" || len(r["events"].([]any)) != 2 || len(r["charges"].([]any)) != 4 {
		t.Fatalf("solo completion and usage: %v", r)
	}
	writeRecipe("person", "  - {id: review, actor: owner, via: pull request, does: review candidate, expect: decision}\n"+step, "{time: 1d}")
	if r := call("person"); r["waiting"] == nil || r["result"] != nil {
		t.Fatalf("person should pause: %v", r)
	}
	if r := call("person"); len(r["events"].([]any)) != 1 {
		t.Fatalf("pending approval repeated: %v", r)
	}
	if err := os.WriteFile(filepath.Join(home, "allow"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := call("person"); r["result"] != "ok" || len(r["events"].([]any)) != 3 {
		t.Fatalf("person resume: %v", r)
	}
	if err := os.Remove(filepath.Join(home, "allow")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "fail"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	writeRecipe("failed", step, "{time: 1d}")
	if r := call("failed"); r["approval_id"] != "decision-1" || r["waiting_escalation"] != true {
		t.Fatalf("failed step escalation: %v", r)
	}
	call("failed")
	requests, err := os.ReadFile(filepath.Join(home, "requests"))
	if err != nil || strings.Count(string(requests), "\n") != 2 {
		t.Fatalf("expected one person request and one failure escalation: %s %v", requests, err)
	}
	writeRecipe("budget", step, "{time: 1h}")
	if out, code := runWithEnv(t, home, env, "start", "budget", "--id", "budget-run"); code != 0 {
		t.Fatalf("start budget: %d %s", code, out)
	}
	late := []string{"WORKFLOW_BASHY_BIN=" + fake, "WORKFLOW_NOW=2026-12-02T13:00:00Z"}
	if out, code := runWithEnv(t, home, late, "run", "budget", "--id", "budget-run"); code != 0 {
		t.Fatalf("exhausted budget: %d %s", code, out)
	}
	raw, _ := os.ReadFile(filepath.Join(home, "workflows", "runs", "budget-run.json"))
	if strings.Contains(string(raw), `"result": "ok"`) || !strings.Contains(string(raw), `"waiting_escalation": true`) {
		t.Fatalf("budget did not stop run: %s", raw)
	}
	if err := os.Remove(filepath.Join(home, "fail")); err != nil {
		t.Fatal(err)
	}
	writeRecipe("charged-out", step, "{time: 1d, tokens: 5}")
	if r := call("charged-out"); r["waiting_escalation"] != true || r["result"] != nil {
		t.Fatalf("delegate charge exhausted budget: %v", r)
	}
	writeRecipe("removed", step, "{time: 1d}")
	removedPath := filepath.Join(home, "workflows", "removed.yaml")
	removed, err := os.ReadFile(removedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(removedPath, []byte(strings.Replace(string(removed), "[worker]", "[removed-agent]", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := call("removed"); r["waiting_escalation"] != true || r["result"] != nil {
		t.Fatalf("removed agent must escalate: %v", r)
	}
}

func TestConcurrentRunsDelegateOnce(t *testing.T) {
	home := t.TempDir()
	workflows := filepath.Join(home, "workflows")
	if err := os.MkdirAll(workflows, 0o700); err != nil {
		t.Fatal(err)
	}
	recipe := "name: overlap\nbudget: {time: 1d}\nlinks:\n  - {role: owner, holders: [person:alice, worker]}\nsteps:\n  - {id: work, actor: owner, via: bashy todo, does: work, expect: result}\n"
	if err := os.WriteFile(filepath.Join(workflows, "overlap.yaml"), []byte(recipe), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(home, "bashy")
	script := `#!/bin/sh
set -eu
case "$1 $2" in
  "agent show") test "$3" = worker ;;
  "delegate worker")
    printf 'delegated\n' >> "$BASHY_HOME/delegations"
    sleep 1
    printf '{"usage":{"total":2}}\n'
    ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	bin := bashyBin(t)
	path := filepath.Join(moduleRoot(t), "examples", "workflow", "workflow.bsh")
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			cmd := exec.Command(bin, "--bashsharp", path, "run", "overlap", "--id", "same-run")
			cmd.Env = append(os.Environ(), "BASHY_HOME="+home, "WORKFLOW_BASHY_BIN="+fake)
			out, err := cmd.CombinedOutput()
			if err != nil {
				results <- &buildError{err, string(out)}
			} else {
				results <- nil
			}
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	log, err := os.ReadFile(filepath.Join(home, "delegations"))
	if err != nil || strings.Count(string(log), "delegated") != 1 {
		t.Fatalf("expected one delegation: %q, %v", log, err)
	}
}

func TestWorkflowCheckRules(t *testing.T) {
	home := t.TempDir()
	if out, code := run(t, home, "check", "default"); code != 0 || !strings.Contains(out, "contract ok") {
		t.Fatalf("check default starter (C-01): exit %d: %s", code, out)
	}
	if out, code := run(t, home, "init"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, out)
	}
	path := filepath.Join(home, "workflows", "default.yaml")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(good), "holders: [owner]") {
		t.Fatalf("W1 solo default expected:\n%s", good)
	}
	cases := []struct{ name, old, new, rule string }{
		{"missing expect", "does: append a sourced solution sketch to the selected story and charge the run, expect: a sourced sketch and a recorded charge", "does: append a sourced solution sketch to the selected story and charge the run", "step-fields"},
		{"no budget time", "budget: {time: 3d, tokens: 3000000, dollars: 30}", "budget: {dollars: 30}", "budget-time"},
		{"unknown actor", "{id: research, actor: owner,", "{id: research, actor: nobody,", "role-resolves"},
		{"secret value", "name: default", "name: default\napi_key: [REDACTED]", "no-secret-values"},
	}
	for _, c := range cases {
		broken := strings.Replace(string(good), c.old, c.new, 1)
		if broken == string(good) {
			t.Fatalf("fixture %s did not apply", c.name)
		}
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, code := run(t, home, "check", "default"); code != 1 || !strings.Contains(out, c.rule) {
			t.Errorf("check %s: exit %d, want rule %s: %s", c.name, code, c.rule, out)
		}
	}
	// Non-delegable atom routed away from the owner is refused.
	nd := strings.Replace(string(good), "roles: {owner: states the requirement, sets D9 autonomy and gives go/no-go}", "roles: {owner: states the requirement, sets D9 autonomy and gives go/no-go, admin: runs the queue}", 1)
	// Rewrite the deliver step by its id, not its wording, so the fixture keeps
	// working when the starter's prose changes; each edit must apply.
	deliver := regexp.MustCompile(`\{id: deliver, actor: owner, via: ([^,]+), does: [^,}]+`)
	if !deliver.MatchString(nd) || !strings.Contains(nd, "admin: runs the queue") {
		t.Fatal("non-delegable fixture did not apply")
	}
	nd = deliver.ReplaceAllString(nd, "{id: deliver, actor: admin, via: $1, does: deploy the approved candidate and record its outcome")
	if nd == string(good) {
		t.Fatal("non-delegable fixture did not apply")
	}
	if err := os.WriteFile(path, []byte(nd), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, home, "check", "default"); code != 1 || !strings.Contains(out, "non-delegable-owner") {
		t.Errorf("check non-delegable: exit %d: %s", code, out)
	}
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, home, "check", "default"); code != 0 {
		t.Fatalf("restored check: exit %d: %s", code, out)
	}
}

// fakeDelegate writes a fake bashy that answers `delegate` with a candidate
// derived from the active copy: an owner gate inserted before research. The
// mode file ($BASHY_HOME/fake-mode) selects good|broken|widen|fenced.
func fakeDelegate(t *testing.T, home string) string {
	t.Helper()
	fake := filepath.Join(home, "fake-bashy")
	script := `#!/bin/sh
set -eu
if [ "$1" = delegate ]; then
  python3 - "$BASHY_HOME" <<'PY'
import pathlib, sys
home = pathlib.Path(sys.argv[1])
p = home / "workflows" / "default.yaml"
text = p.read_text()
mode = (home / "fake-mode").read_text().strip() if (home / "fake-mode").exists() else "good"
gate = "  - {id: feature-gate, actor: owner, via: approve, does: review feature requests and give go/no-go before research, expect: feature requests approved by the owner before research runs}\n"
if mode == "broken":
    text = text.replace(", expect: a sourced sketch and a recorded charge", "")
elif mode == "widen":
    text = text.replace("name: default", "name: default\nautonomy: {level: auto, widening: owner confirms}")
out = text.replace("  - {id: research,", gate + "  - {id: research,")
if mode == "fenced":
    fence = chr(96) * 3
    out = "Here is the candidate workflow:\n\n" + fence + "yaml\n" + out + fence + "\n"
print(out, end="")
PY
  exit 0
fi
echo "fake: unexpected $*" >&2; exit 2
`
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return fake
}

func shapeHome(t *testing.T) (string, string, []string) {
	t.Helper()
	home := t.TempDir()
	if out, code := run(t, home, "init"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, out)
	}
	active := filepath.Join(home, "workflows", "default.yaml")
	raw, err := os.ReadFile(active)
	if err != nil {
		t.Fatal(err)
	}
	// The owner links an agent into the owner role (W2 holder resolution).
	linked := strings.Replace(string(raw), "holders: [owner]", "holders: [worker]", 1)
	if linked == string(raw) {
		t.Fatal("link fixture did not apply")
	}
	if err := os.WriteFile(active, []byte(linked), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := fakeDelegate(t, home)
	return home, active, []string{"WORKFLOW_BASHY_BIN=" + fake}
}

func TestWorkflowWishApproveUndo(t *testing.T) {
	home, active, env := shapeHome(t)
	before, _ := os.ReadFile(active)
	// An arbitrary plain-language wish goes to the fake delegate (the rod).
	out, code := runWithEnv(t, home, env, "wish", "default", "route weekly reports through me first please")
	cand := strings.TrimSpace(strings.Split(strings.TrimSpace(out), "\n")[0])
	if code != 0 || !strings.HasPrefix(cand, "cand-") {
		t.Fatalf("wish: exit %d: %s", code, out)
	}
	if after, _ := os.ReadFile(active); string(after) != string(before) {
		t.Fatal("wish changed the active copy before approval")
	}
	// The fixture wish's expected outcome: an owner step before research.
	if out, code := runWithEnv(t, home, env, "check", "default", "--candidate", cand); code != 0 || !strings.Contains(out, "contract ok") {
		t.Fatalf("check candidate: exit %d: %s", code, out)
	}
	if out, code := runWithEnv(t, home, env, "approve", "default", cand); code != 0 {
		t.Fatalf("approve: exit %d: %s", code, out)
	}
	shown, code := run(t, home, "show", "default")
	if code != 0 {
		t.Fatalf("show: exit %d: %s", code, shown)
	}
	gi, ri := strings.Index(shown, "feature-gate"), strings.Index(shown, "id: research")
	if gi < 0 || ri < 0 || gi > ri {
		t.Fatalf("approved copy lacks the owner gate before research:\n%s", shown)
	}
	if out, code := run(t, home, "undo", "default"); code != 0 {
		t.Fatalf("undo: exit %d: %s", code, out)
	}
	if restored, _ := os.ReadFile(active); string(restored) != string(before) {
		t.Fatal("undo did not restore the previous copy")
	}
}

func TestWorkflowWishFixtureSentence(t *testing.T) {
	home, _, env := shapeHome(t)
	out, code := runWithEnv(t, home, env, "wish", "default", "send feature requests to me before research")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "cand-") {
		t.Fatalf("fixture wish: exit %d: %s", code, out)
	}
}

// TestWorkflowWishFencedReply: a real agent (Claude in the S772 provider demo)
// wraps the YAML in prose and a ```yaml fence; the wish takes the fenced block.
func TestWorkflowWishFencedReply(t *testing.T) {
	home, _, env := shapeHome(t)
	if err := os.WriteFile(filepath.Join(home, "fake-mode"), []byte("fenced"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := runWithEnv(t, home, env, "wish", "default", "send feature requests to me before research")
	cand := strings.TrimSpace(strings.Split(strings.TrimSpace(out), "\n")[0])
	if code != 0 || !strings.HasPrefix(cand, "cand-") {
		t.Fatalf("fenced reply: exit %d: %s", code, out)
	}
	if out, code := runWithEnv(t, home, env, "check", "default", "--candidate", cand); code != 0 || !strings.Contains(out, "contract ok") {
		t.Fatalf("fenced candidate check: exit %d: %s", code, out)
	}
}

func TestWorkflowWishRefusals(t *testing.T) {
	// Person-only owner: no agent holder, wish refused, nothing stored.
	home := t.TempDir()
	if out, code := run(t, home, "init"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, out)
	}
	fake := fakeDelegate(t, home)
	env := []string{"WORKFLOW_BASHY_BIN=" + fake}
	if out, code := runWithEnv(t, home, env, "wish", "default", "anything at all"); code == 0 || !strings.Contains(out, "no agent holder") {
		t.Fatalf("person-only wish: exit %d: %s", code, out)
	}
	// A candidate that breaks a rule is refused and not stored.
	home2, _, env2 := shapeHome(t)
	if err := os.WriteFile(filepath.Join(home2, "fake-mode"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := runWithEnv(t, home2, env2, "wish", "default", "anything at all"); code == 0 || !strings.Contains(out, "step-fields") {
		t.Fatalf("broken candidate: exit %d: %s", code, out)
	}
	if out, _ := run(t, home2, "candidates", "default"); strings.TrimSpace(out) != "" {
		t.Fatalf("broken candidate was stored: %s", out)
	}
	// A candidate that changes autonomy at all is refused and not stored.
	if err := os.WriteFile(filepath.Join(home2, "fake-mode"), []byte("widen"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := runWithEnv(t, home2, env2, "wish", "default", "make everything automatic"); code == 0 || !strings.Contains(out, "autonomy-not-widened") {
		t.Fatalf("widening candidate: exit %d: %s", code, out)
	}
	if out, _ := run(t, home2, "candidates", "default"); strings.TrimSpace(out) != "" {
		t.Fatalf("widening candidate was stored: %s", out)
	}
}

func TestWorkflowAutoActivationFromActiveCopy(t *testing.T) {
	home, active, env := shapeHome(t)
	raw, _ := os.ReadFile(active)
	// The owner edits the ACTIVE copy directly to auto; only then does a
	// passing candidate auto-activate (never from the candidate itself).
	edited := strings.Replace(string(raw), "name: default", "name: default\nautonomy: {level: auto, widening: owner confirms}", 1)
	if err := os.WriteFile(active, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := runWithEnv(t, home, env, "wish", "default", "send feature requests to me before research")
	if code != 0 || !strings.Contains(out, "auto-activated") {
		t.Fatalf("auto wish: exit %d: %s", code, out)
	}
	shown, _ := run(t, home, "show", "default")
	if !strings.Contains(shown, "feature-gate") {
		t.Fatalf("auto-activated copy lacks gate:\n%s", shown)
	}
	if out, code := run(t, home, "undo", "default"); code != 0 {
		t.Fatalf("undo: exit %d: %s", code, out)
	}
	if restored, _ := os.ReadFile(active); string(restored) != edited {
		t.Fatal("undo did not restore the auto active copy")
	}
}

func TestPlanWorkReviewOneTool(t *testing.T) {
	home := t.TempDir()
	fake := filepath.Join(home, "fake")
	if err := os.WriteFile(fake, []byte(`#!/bin/sh
case "$1 $2" in
"agent show") test "$3" = helper ;;
"delegate helper") echo "$3" >> "$BASHY_HOME/log"; echo '{}' ;;
*) exit 2 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "plan-work-review"}, {"link", "plan-work-review", "reviewer", "helper"}, {"link", "plan-work-review", "worker", "helper"}, {"run", "plan-work-review", "--id", "loop"}} {
		if out, code := runWithEnv(t, home, []string{"WORKFLOW_BASHY_BIN=" + fake}, args...); code != 0 {
			t.Fatalf("%v: %s", args, out)
		}
	}
	log, err := os.ReadFile(filepath.Join(home, "log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	for i, want := range []string{"plan-review (actor reviewer)", "handoff (actor reviewer)", "work (actor worker)", "result-review (actor reviewer)", "follow-up (actor reviewer)"} {
		if len(lines) != 5 || !strings.Contains(lines[i], want) {
			t.Fatalf("want %s in %s", want, log)
		}
	}
}
