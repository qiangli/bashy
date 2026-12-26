package startergate

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func provisionedBashy(t *testing.T) string {
	t.Helper()
	p := os.Getenv("BASHY")
	if !filepath.IsAbs(p) {
		t.Fatal("BASHY must name the absolute provisioned executable; run bashy dag -f tests/starter-gate-e2e/dag.md native (or seated inside the gate container)")
	}
	return p
}

// stagedYokeAdapters are the yoke adapters the gate stages and prebuilds under
// g.bin. Every gate command runs with BASHY_ADAPTERS_ROOT=g.bin, and an
// explicit adapter root is authoritative: a yoke adapter verb that a gate step
// calls and that is absent here stops with "adapter ... not found" (exit 127),
// with no fallback to the copy built into bashy. `todo` is here because
// examples/team-triage reads and edits the app's issue list with it.
var stagedYokeAdapters = []string{"ask", "chat", "contacts", "inbox", "meet", "member", "profile", "dag", "todo"}

func (g *gate) build(t *testing.T) {
	g.buildTools(t, stagedYokeAdapters, true)
}

func (g *gate) buildTools(t *testing.T, adapters []string, full bool) {
	buildEnv := g.workspaceEnv(t)
	if os.Getenv("GOWORK") == "off" {
		t.Fatal("build the gate with the workspace go.work")
	}
	if err := os.MkdirAll(filepath.Join(g.bin, "cache", "yoke"), 0755); err != nil {
		t.Fatal(err)
	}
	// Resolve live workspace modules rather than guessing sibling checkout paths.
	cmd := exec.CommandContext(g.ctx, provisionedBashy(t), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/qiangli/yoke")
	cmd.Dir = g.root
	cmd.Env = buildEnv
	yoke := strings.TrimSpace(g.must(t, "workspace yoke", capture(cmd, nil)))
	for name, dir := range map[string]string{"bashy": g.root, "yoke": yoke} {
		g.evidence.Commits[name] = strings.TrimSpace(g.sourceGit(t, dir, "rev-parse", "HEAD"))
	}
	for _, p := range []struct{ dir, name, pkg string }{{g.root, "bashy", "./cmd/bashy"}, {filepath.Join(g.root, "..", "outpost"), "outpost", "./cmd/outpost"}, {filepath.Join(g.root, "tests", "starter-gate-e2e"), "harness", "./harness"}} {
		if !full && p.name != "bashy" {
			continue
		}
		cmd := exec.CommandContext(g.ctx, provisionedBashy(t), "go", "build", "-o", filepath.Join(g.bin, executable(p.name)), p.pkg)
		cmd.Dir = p.dir
		cmd.Env = buildEnv
		g.must(t, "build "+p.name, capture(cmd, nil))
	}
	if full && g.mode == "seated" {
		cmd := exec.CommandContext(g.ctx, provisionedBashy(t), "go", "build", "-o", filepath.Join(g.bin, executable("seat-host")), "./tests/starter-gate-e2e/seat-host")
		cmd.Dir, cmd.Env = g.root, buildEnv
		g.must(t, "build isolated seat host", capture(cmd, nil))
		copyFile(t, g, filepath.Join(g.bin, executable("seat-host")), filepath.Join(g.bin, executable("steward-idle")), 0755)
	}
	args := []string{"go", "build", "-o", filepath.Join(g.bin, "cache", "yoke") + string(os.PathSeparator)}
	for _, verb := range adapters {
		dir := filepath.Join(g.bin, "yoke", verb)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		copyFile(t, g, filepath.Join(g.root, "yoke", verb, verb+".bsh"), filepath.Join(dir, verb+".bsh"), 0644)
		args = append(args, "./"+verb)
	}
	cmd = exec.CommandContext(g.ctx, provisionedBashy(t), args...)
	cmd.Dir = filepath.Join(g.root, "yoke")
	cmd.Env = buildEnv
	g.must(t, "build workspace adapters", capture(cmd, nil))
	args = []string{"go", "build", "-o", filepath.Join(g.bin, "cache", "toolchain") + string(os.PathSeparator)}
	for _, verb := range []string{"go", "node", "npm", "git-scm"} {
		dir := filepath.Join(g.bin, "toolchain", verb)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		copyFile(t, g, filepath.Join(g.root, "toolchain", verb, verb+".bsh"), filepath.Join(dir, verb+".bsh"), 0644)
		args = append(args, "./"+verb)
	}
	if err := os.MkdirAll(filepath.Join(g.bin, "cache", "toolchain"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd = exec.CommandContext(g.ctx, provisionedBashy(t), args...)
	cmd.Dir = filepath.Join(g.root, "toolchain")
	cmd.Env = buildEnv
	g.must(t, "build provisioned tool adapters", capture(cmd, nil))
	// Pack steps call jq and mktemp (and sha256sum when !full). When optional/
	// is hydrated, stage and prebuild them like the toolchain adapters above;
	// otherwise the stock bashy binary already links and runs them directly.
	if _, err := os.Stat(filepath.Join(g.root, "optional", "go.mod")); err == nil {
		args = []string{"go", "build", "-o", filepath.Join(g.bin, "cache", "optional") + string(os.PathSeparator)}
		optional := []string{"jq", "mktemp"}
		if !full {
			optional = append(optional, "sha256sum")
		}
		for _, verb := range optional {
			dir := filepath.Join(g.bin, "optional", verb)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			copyFile(t, g, filepath.Join(g.root, "optional", verb, verb+".bsh"), filepath.Join(dir, verb+".bsh"), 0644)
			args = append(args, "./"+verb)
		}
		if err := os.MkdirAll(filepath.Join(g.bin, "cache", "optional"), 0755); err != nil {
			t.Fatal(err)
		}
		cmd = exec.CommandContext(g.ctx, provisionedBashy(t), args...)
		cmd.Dir = filepath.Join(g.root, "optional")
		cmd.Env = buildEnv
		g.must(t, "build optional pack adapters", capture(cmd, nil))
	}
	for _, name := range []string{"fix-hub-storage", "fix-recipient-membership"} {
		copyFile(t, g, filepath.Join(g.root, "examples", "circle-storage", name+".bsh"), filepath.Join(g.bin, name+".bsh"), 0644)
	}
}
func (g *gate) prepareStarter(t *testing.T) {
	p := os.Getenv("STARTER_GATE_STARTER")
	if p == "" {
		paths, err := filepath.Glob("starters/*/starter.yaml")
		if err != nil || len(paths) != 1 {
			t.Fatal("set STARTER_GATE_STARTER to the starter.yaml to judge")
		}
		p = paths[0]
	}
	p, _ = filepath.Abs(p)
	g.starterDir = filepath.Dir(p)
	var err error
	g.starter, err = readStarter(p)
	if err != nil {
		t.Fatal(err)
	}
	if g.recipeName != "" {
		g.readRecipe(t)
	}
	s := g.starter
	if s.Repo == "" || s.AppCommit == "" || s.SpecCommit == "" || s.FirstMessage == "" || s.BaseChecks < 1 || s.ChangeChecks < 1 {
		t.Fatal("starter data is incomplete")
	}
	source := os.Getenv("STARTER_GATE_LOCAL_CLONE")
	if source == "" {
		source = s.Repo
	}
	g.appDir = filepath.Join(g.scratch, "served")
	g.git(t, "clone", "--no-hardlinks", source, g.appDir)
	g.git(t, "-C", g.appDir, "checkout", "--detach", s.AppCommit)
	for name, ref := range map[string]string{"app": s.AppCommit, "spec": s.SpecCommit} {
		g.evidence.Commits[name] = strings.TrimSpace(g.git(t, "-C", g.appDir, "rev-parse", ref+"^{commit}"))
	}
	// Overlay only the pinned change contract; the base spec and scenario stay at the app revision.
	contract := g.git(t, "-C", g.appDir, "show", s.SpecCommit+":"+s.ChangeContract)
	if err = os.WriteFile(filepath.Join(g.appDir, s.ChangeContract), []byte(contract), 0644); err != nil {
		t.Fatal(err)
	}
	if g.recipeName == "visitor-aoc" {
		for _, path := range []string{g.pack.Source.Question, g.pack.Source.Request, g.pack.Source.Sheet} {
			data := g.git(t, "-C", g.appDir, "show", s.SpecCommit+":"+path)
			dest := filepath.Join(g.appDir, path)
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dest, []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
			g.git(t, "-C", g.appDir, "add", "--", path)
		}
	}
	g.git(t, "-C", g.appDir, "checkout", "-b", "starter-base")
	g.git(t, "-C", g.appDir, "add", "--", s.ChangeContract)
	g.git(t, "-C", g.appDir, "commit", "-m", "fixture: overlay the pinned change contract")
	if _, err = os.Stat(filepath.Join(g.appDir, s.Sheet)); err != nil {
		t.Fatal(err)
	}
	g.candidateDir = filepath.Join(g.scratch, "candidate")
	g.git(t, "clone", "--no-hardlinks", g.appDir, g.candidateDir)
	copyFile(t, g, filepath.Join(g.appDir, s.ChangeContract), filepath.Join(g.candidateDir, s.ChangeContract), 0644)
	g.buildApp(t, g.appDir)
	if g.pack != nil {
		g.starter.FirstMessage = strings.TrimSpace(g.packStep(t, "request"))
	}
}
func (g *gate) appCommand(dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(g.ctx, filepath.Join(g.bin, executable("bashy")), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "BASHY="+filepath.Join(g.bin, executable("bashy")), "BASHY_HINTS=off", "BASHY_FORCE_AGENT_SHELL=0", "BASHY_ADAPTERS_ROOT="+g.bin, "BASHY_ADAPTER_CACHE="+filepath.Join(g.bin, "cache"))
	if os.Getenv("STARTER_GATE_LOCAL_CLONE") != "" {
		cmd.Env = append(cmd.Env, "BASHY_OFFLINE=1", "npm_config_offline=true", "GOPROXY=off", "GOSUMDB=off")
	}
	return cmd
}
func readStarter(path string) (starter, error) {
	var s starter
	data, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	err = yaml.Unmarshal(data, &s)
	return s, err
}

func (g *gate) appBuildCommand(dir string) *exec.Cmd {
	return g.appCommand(dir, "dag", "-f", filepath.Join(g.starter.SpecDir, "dag.md"), "build")
}

func (g *gate) buildApp(t *testing.T, dir string) {
	g.must(t, "app spec dag build", capture(g.appBuildCommand(dir), nil))
}
func (g *gate) judge(t *testing.T, key, dir, contract string, count int, failures []string) bool {
	cmd := g.appCommand(filepath.Join(dir, g.starter.SpecDir), "conform", "run", filepath.Base(contract), "--path", "../bin", "--fresh-home", "--json")
	r := capture(cmd, nil)
	var rows []judgment
	if err := json.Unmarshal([]byte(r.stdout), &rows); err != nil {
		t.Fatalf("judge %s did not emit JSON: %v\n%s", key, err, r.detail())
	}
	g.evidence.Judges[key] = rows
	if len(rows) != count {
		t.Fatalf("judge %s: %d checks, want %d\n%s", key, len(rows), count, r.detail())
	}
	wanted := map[string]bool{}
	for _, f := range failures {
		wanted[f] = true
	}
	matched := true
	for _, row := range rows {
		status := "PASS"
		if wanted[row.Name] {
			status = "FAIL"
		}
		if row.Status != status {
			matched = false
			t.Logf("%s %s: got %s, want %s: %s", key, row.Name, row.Status, status, row.Detail)
		}
		delete(wanted, row.Name)
	}
	if len(wanted) > 0 {
		matched = false
	}
	if (r.err != nil) != (len(failures) > 0) {
		matched = false
		t.Logf("%s exit: %v", key, r.err)
	}
	return matched
}
func (g *gate) baseContract(t *testing.T) {
	if !g.judge(t, "base", g.appDir, g.starter.BaseContract, g.starter.BaseChecks, nil) {
		t.Fatal("base contract failed")
	}
}
func (g *gate) beforeChange(t *testing.T) {
	if !g.judge(t, "before", g.appDir, g.starter.ChangeContract, g.starter.ChangeChecks, g.starter.BeforeFailures) {
		t.Fatal("before-change failure inventory differs from starter")
	}
}
func (g *gate) verifyPreview(t *testing.T) {
	g.prepareShape(t)
	// This executes the contract's preview then observes its no-change assertion.
	if !g.judge(t, "unapproved_served", g.appDir, g.starter.ChangeContract, g.starter.ChangeChecks, g.starter.BeforeFailures) {
		t.Fatal("candidate escaped into the served app before approval")
	}
}
func (g *gate) afterChange(t *testing.T) {
	if !g.judge(t, "after", g.appDir, g.starter.ChangeContract, g.starter.ChangeChecks, nil) {
		t.Fatal("served app fails the change contract")
	}
}
func (g *gate) harnessTools(t *testing.T) {
	g.cli(t, g.shapingSeat(), "tools", "set", "codex", "--set", "cli.binary="+filepath.Join(g.bin, executable("harness")))
	cfg := map[string]string{"git": gitBin(t), "candidate": g.candidateDir, "patch": filepath.Join(g.starterDir, g.starter.Patch), "receipt": filepath.Join(g.scratch, "harness-receipt")}
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(g.bin, executable("harness"))+".json", b, 0600); err != nil {
		t.Fatal(err)
	}
}
func (g *gate) directorTools(t *testing.T) {
	g.harnessTools(t)
	cap := "4"
	if g.evidence.Mutation == "start-cap" {
		cap = "1"
	}
	raw := g.cli(t, "b", "director", "--harness", "codex", "--model", g.directorModel(), "--identity", directorIdentity, "--start-cap", cap, "--start-period", "1h", "--harness-timeout", "2m", "--json")
	var c struct {
		Tools    []string `json:"tools"`
		StartCap int      `json:"start_cap"`
	}
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(raw, err)
	}
	want := "read_inbox,start_harness,stop_harness,answer_request,forward_request,record"
	if strings.Join(c.Tools, ",") != want {
		t.Fatalf("unexpected director tools: %v", c.Tools)
	}
}
func (g *gate) adminAsks(t *testing.T) {
	asker, shaper := g.askingSeat(), g.shapingSeat()
	g.cli(t, asker, "chat", "send", g.owners[shaper].ID, g.starter.FirstMessage)
	g.cli(t, shaper, "inbox", "--peek")
	raw := g.cli(t, shaper, "chat", "read", g.owners[asker].ID)
	if !strings.Contains(raw, g.starter.FirstMessage) {
		t.Fatal("request did not reach shaping seat through circle storage:", raw)
	}
}
func (g *gate) dispatch(t *testing.T) {
	before := g.modelCalls()
	r := g.waitDirectorPass(0)
	raw := g.must(t, "director starts stand-in harness", r)
	if !strings.Contains(raw, "director started") {
		t.Fatal("director pass did no work:", raw)
	}
	receipt, err := os.ReadFile(filepath.Join(g.scratch, "harness-receipt"))
	if err != nil || !strings.Contains(string(receipt), "patch applied") {
		t.Fatalf("harness did not apply patch: %v %s", err, receipt)
	}
	if g.pack != nil {
		g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: "stand_in_change", Status: "PASS"})
	}
	g.evidence.ModelCalls["dispatch"] = g.modelCalls() - before
	if g.evidence.ModelCalls["dispatch"] != 0 {
		t.Fatal("dispatch used a model")
	}
	if g.evidence.Mutation == "start-cap" {
		offset := g.stewardLogOffset()
		g.cli(t, "a", "chat", "send", g.owners["b"].ID, "Please review the change again.")
		g.cli(t, "b", "inbox", "--peek")
		r = g.waitDirectorPass(offset)
		if r.err == nil || !strings.Contains(r.detail(), "[start-cap-reached]") {
			t.Fatalf("expected nonzero start-cap-reached, got %v %s", r.err, r.detail())
		}
		g.evidence.StartCapRefusal = r.detail()
		t.Fatal("workflow FAIL: second request refused with [start-cap-reached]")
	}
}

// A configured director with a pending message still has no authority while
// its steward seat is vacant. The reader label does not grant authority.
func (g *gate) vacantSteward(t *testing.T) {
	dir := filepath.Join(g.owners["b"].home, ".bashy", "meet", "director")
	config := filepath.Join(dir, "config.json")
	before, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	calls := g.modelCalls()
	r := g.verb("b", "meet", "director-pass", "--reader", "steward-holder")
	if r.err == nil || !strings.Contains(r.detail(), "[not-steward]") || !strings.Contains(r.detail(), "liveness=vacant") {
		t.Fatalf("expected vacant steward refusal: %v %s", r.err, r.detail())
	}
	for _, path := range []string{filepath.Join(dir, "record.jsonl"), filepath.Join(g.scratch, "harness-receipt")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("vacant pass recorded or started work: %s: %v", filepath.Base(path), err)
		}
	}
	after, err := os.ReadFile(config)
	if err != nil || !bytes.Equal(before, after) || g.modelCalls() != calls {
		t.Fatalf("vacant pass changed configuration or called the model: %v", err)
	}
}
func (g *gate) meetDiscussion(t *testing.T) {
	room := g.openBoard(t, "")
	g.cli(t, "a", "meet", "tell", room, "--as", g.owners["a"].name, "Candidate verified and previewed; owner approval requested.")
	raw := g.boardHistory(t, "b", room)
	if !strings.Contains(raw, "Candidate verified") {
		t.Fatal("shared discussion missing:", raw)
	}
	if raw = g.boardHistory(t, "c", room); !strings.Contains(raw, "Candidate verified") {
		t.Fatal("owner cannot read shared discussion:", raw)
	}
}
