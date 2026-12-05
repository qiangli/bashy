package startergate

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
	"github.com/qiangli/yoke/pkg/shape"
)

type recipeEvidence struct {
	Row        string                 `json:"row"`
	Inputs     *recipe.Inputs         `json:"inputs"`
	Seats      map[string]recipe.Seat `json:"seats"`
	FakeLayers string                 `json:"fake_layers"`
	Actions    json.RawMessage        `json:"actions,omitempty"`
	Result     map[string]any         `json:"result_row,omitempty"`
}

func (g *gate) readRecipe(t *testing.T) {
	if g.mode != "seated" {
		t.Fatal("recipe requires the seated container lane; run the container launcher on the Linux gate host")
	}
	var err error
	g.pack, err = recipe.Load(filepath.Join(g.starterDir, g.starter.Pack))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.pack.SelectSource(g.recipeName); err != nil {
		t.Fatal(err)
	}
	if g.starter.ShopData == "" || g.starter.ImportCount < 1 {
		t.Fatal("recipe starter needs shop_data and positive import_count")
	}
	g.row, err = g.pack.Seats(g.recipeName)
	if err != nil {
		t.Fatal(err)
	}
	g.evidence.Recipe = &recipeEvidence{Row: g.recipeName, Inputs: g.pack, Seats: g.row, FakeLayers: recipe.FakeLayers}
	g.starter.Repo = g.pack.Source.Repository
	g.starter.AppCommit = g.pack.Source.ReferenceCommit
	g.starter.SpecCommit = g.pack.Source.SpecCommit
	g.starter.Sheet = g.pack.Source.Sheet
	g.starter.BaseContract, g.starter.ChangeContract = g.pack.Source.Contracts[0], g.pack.Source.Contracts[1]
	if g.recipeName == "visitor-aoc" {
		g.starter.ShopData = g.pack.Source.Sheet
		g.starter.ChangeChecks = 11
		g.starter.BeforeFailures = []string{"S-04", "S-05", "S-06", "S-07", "S-08"}
		g.starter.Patch = g.starter.VisitorPatch
		g.evidence.Recipe.FakeLayers = recipe.Layers(g.recipeName)
	}
}
func (g *gate) directorModel() string {
	if g.pack == nil {
		return "controlled"
	}
	seat, ok := g.row["contractor"]
	if !ok {
		seat = g.row["owner"]
	}
	return seat.DirectorModel
}
func (g *gate) recordAction(side string, args []string) {
	if len(args) == 0 {
		return
	} // Environment construction is not an executed command.
	seat := map[string]string{"a": "admin", "b": "contractor", "c": "owner", "v": "visitor"}[side]
	if _, ok := g.row[seat]; !ok {
		seat = "owner"
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.actions = append(g.actions, map[string]string{"at": time.Now().UTC().Format(time.RFC3339Nano), "seat": seat, "kind": "command", "text": strings.Join(args, " ")})
}
func (g *gate) packStep(t *testing.T, step string) string {
	t.Helper()
	if err := g.pack.Unchanged(); err != nil {
		t.Fatal(err)
	}
	cmd := g.appCommand(filepath.Dir(filepath.Dir(g.pack.Directory)), "dag", "--quiet", "--json=false", "--force", "-f", filepath.Join(g.pack.Directory, "DAG.md"), step)
	cmd.Env = append(cmd.Env, "RECIPE_ROW="+g.recipeName, "PATH="+g.bin+string(os.PathListSeparator)+os.Getenv("PATH"), "SPEC_CLONE="+g.appDir, "APP="+g.appDir,
		"ACTIONS="+filepath.Join(g.scratch, "actions.json"), "INVENTORY="+filepath.Join(g.scratch, "inventory.json"),
		"OUTPUT="+filepath.Join(g.scratch, "scrubbed.json"), "SCRATCH="+filepath.Join(g.scratch, "published"), "PUBLISH=scratch")
	out := g.must(t, "pack "+step, capture(cmd, nil))
	if err := g.pack.Unchanged(); err != nil {
		t.Fatal(err)
	}
	return out
}
func (g *gate) recipeLoad(t *testing.T) {
	// Use the asking seat's HOME and the activated app, not the candidate binary.
	o := g.owners["a"]
	load := exec.CommandContext(g.ctx, filepath.Join(g.appDir, "bin", g.starter.Binary), "load", filepath.Join(g.appDir, g.starter.ShopData), "--json")
	load.Dir = g.appDir
	load.Env = append(systemEnv(), "HOME="+o.home, "USERPROFILE="+o.home)
	g.recordAction("a", load.Args)
	g.must(t, "asking seat loads shop", capture(load, nil))
	args := []string{"prices", "import", filepath.Join(g.appDir, g.starter.Sheet), "--json"}
	if g.recipeName == "visitor-aoc" {
		args = []string{"hours", "set", "Sat", "--open", "09:00", "--close", "17:00", "--json"}
	}
	g.recordAction("a", args)
	cmd := exec.CommandContext(g.ctx, filepath.Join(g.appDir, "bin", g.starter.Binary), args...)
	cmd.Dir = g.appDir
	cmd.Env = append(systemEnv(), "HOME="+o.home, "USERPROFILE="+o.home)
	out := g.must(t, "asking seat loads price sheet", capture(cmd, nil))
	var receipt map[string]any
	if g.recipeName == "visitor-aoc" {
		if json.Unmarshal([]byte(out), &receipt) != nil || receipt["day"] != "Sat" || receipt["open"] != "09:00" || receipt["close"] != "17:00" {
			t.Fatalf("hours receipt: %s", out)
		}
	} else if json.Unmarshal([]byte(out), &receipt) != nil || receipt["applied"] != float64(g.starter.ImportCount) || receipt["names_changed"] != false {
		t.Fatalf("load returned no JSON receipt: %s", out)
	}
	g.evidence.Decisions["admin_load"] = out
}
func (g *gate) recipeJudge(t *testing.T) {
	out := g.packStep(t, "judge")
	decoder := json.NewDecoder(strings.NewReader(out))
	for i, count := range []int{g.starter.BaseChecks, g.starter.ChangeChecks} {
		var rows []judgment
		if err := decoder.Decode(&rows); err != nil {
			t.Fatalf("pack judge output: %v\n%s", err, out)
		}
		if len(rows) != count {
			t.Fatalf("pack contract %d: got %d checks, want %d", i, len(rows), count)
		}
		for _, row := range rows {
			if row.Status != "PASS" {
				t.Fatalf("pack judge %s: %s", row.Name, row.Status)
			}
		}
		g.evidence.Judges[[]string{"pack_base", "pack_change"}[i]] = rows
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		t.Fatalf("unexpected pack judge trailing output: %v", err)
	}
}
func (g *gate) recipeResult(t *testing.T) {
	g.evidence.Recipe.Result = map[string]any{"row": g.recipeName, "verdict": "PASS", "base_pass": len(g.evidence.Judges["pack_base"]), "change_pass": len(g.evidence.Judges["pack_change"]), "pack_digest": g.pack.Digest, "fake_layers": recipe.Layers(g.recipeName)}
	for _, c := range g.evidence.Cases {
		if c.Name != "result_row" && c.Status != "PASS" {
			t.Fatalf("cannot record result after %s=%s", c.Name, c.Status)
		}
	}
	writeJSON(t, filepath.Join(g.scratch, "result.json"), g.evidence.Recipe.Result)
}
func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	b, err := json.MarshalIndent(value, "", "  ")
	if err == nil {
		err = os.WriteFile(path, b, 0600)
	}
	if err != nil {
		t.Fatal(err)
	}
}
func (g *gate) recipeScrub(t *testing.T) {
	// Inventory includes every fake credential, account home and host literal.
	tokens, homes, hosts := []string{"fixture", g.approvalToken}, []string{g.scratch, "/gate/account"}, []string{"starter-gate-container"}
	if g.recipeName == "visitor-aoc" {
		hosts = append(hosts, "127.0.0.1", "localhost")
	}
	for _, o := range g.owners {
		tokens = append(tokens, o.Token)
		homes = append(homes, o.home)
		hosts = append(hosts, "starter-"+strings.TrimPrefix(o.name, "owner-"), o.control)
	}
	g.recordAction("b", []string{"stand-in answer-key", filepath.Join(g.starterDir, g.starter.Patch)})
	homes = append(homes, filepath.Dir(g.root))
	g.mu.Lock()
	actions := append([]map[string]string(nil), g.actions...)
	g.mu.Unlock()
	writeJSON(t, filepath.Join(g.scratch, "actions.json"), actions)
	writeJSON(t, filepath.Join(g.scratch, "inventory.json"), map[string]any{"complete": true, "tokens": tokens, "credentials": []string{}, "homes": homes, "hosts": hosts})
	g.packStep(t, "scrub")
	b, err := os.ReadFile(filepath.Join(g.scratch, "scrubbed.json"))
	if err != nil {
		t.Fatal(err)
	}
	g.evidence.Recipe.Actions = b
}
func (g *gate) recipePublish(t *testing.T) {
	g.packStep(t, "publish-scratch")
	b, err := os.ReadFile(filepath.Join(g.scratch, "published", "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(g.evidence.Recipe.Actions) {
		t.Fatal("scratch publication differs from scrubbed action artifact")
	}
}

// Seat selection is data-driven; the legacy seven workflows retain a/b/c.
func (g *gate) askingSeat() string {
	if g.recipeName != "" {
		if _, ok := g.row["admin"]; !ok {
			return "c"
		}
	}
	return "a"
}
func (g *gate) shapingSeat() string {
	if g.recipeName != "" {
		if _, ok := g.row["contractor"]; !ok {
			return "c"
		}
	}
	return "b"
}
func (g *gate) soloRecipe() bool {
	return g.recipeName != "" && g.row != nil && len(g.row) == 1
}

func (g *gate) shapeWish(t *testing.T) {
	seat := g.row["owner"]
	g.cli(t, "c", "model", "add", seat.Model, "--provider", "openai", "--kind", "subscription", "--upstream", seat.Model)
	// Register the actual CLI source. Generation uses the shipped BashyDelegate;
	// the existing gate verifier and owner-approval stages judge its output.
	g.cli(t, "c", "app", "add", "starter", "--set", "type=shaped", "--set", "source="+g.appDir,
		"--set", "shaping.kind=cli", "--set", "shaping.build.0=bashy", "--set", "shaping.build.1=go",
		"--set", "shaping.build.2=build", "--set", "shaping.build.3=-o", "--set", "shaping.build.4={output}",
		"--set", "shaping.build.5=./cmd/"+g.starter.Binary, "--set", "shaping.test.0=bashy", "--set", "shaping.test.1=dag",
		"--set", "shaping.test.2=-f", "--set", "shaping.test.3="+filepath.Join(g.starter.SpecDir, "dag.md"), "--set", "shaping.test.4=test")
	// Shape chooses a fresh candidate directory. The same stand-in patches its
	// launch cwd, rather than the preallocated director candidate.
	writeJSON(t, filepath.Join(g.bin, executable("harness"))+".json", map[string]string{
		"git": gitBin(t), "candidate": ".", "patch": filepath.Join(g.starterDir, g.starter.Patch), "receipt": filepath.Join(g.scratch, "harness-receipt"),
	})
	cmd := g.command(g.ctx, "c", nil, "shape", "--json", "--user", g.owners["c"].Email,
		"--agent", seat.Adapter+":"+seat.Model, "wish", "starter", g.starter.FirstMessage)
	cmd.Dir = g.appDir
	res := capture(cmd, nil)
	if res.err != nil {
		g.diagnoseDelegate(t, seat.Adapter+":"+seat.Model, g.starter.FirstMessage)
	}
	raw := g.must(t, "shape_wish: owner shaping delegate runs stand-in", res)
	var candidate shape.Candidate
	if err := json.Unmarshal([]byte(raw), &candidate); err != nil || candidate.Status != shape.Ready || candidate.Workspace == "" || candidate.Rev == "" {
		t.Fatalf("shape_wish: no ready candidate: %v %s", err, raw)
	}
	receipt, err := os.ReadFile(filepath.Join(g.scratch, "harness-receipt"))
	if err != nil || !strings.Contains(string(receipt), "patch applied") {
		t.Fatalf("shape_wish: stand-in did not apply change: %v %s", err, receipt)
	}
	g.candidateDir = candidate.Workspace
	g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: "stand_in_change", Status: "PASS"})
}

// diagnoseDelegate re-runs the shaping delegate's own call on a fresh clone,
// with the same allow-listed environment BashyDelegate gives it (yoke
// pkg/shape delegateEnv), and keeps its envelope and stderr in the evidence.
// The shipped error ("delegate: agent X exited N") drops the agent's output.
func (g *gate) diagnoseDelegate(t *testing.T, agent, task string) {
	t.Helper()
	dir := filepath.Join(g.scratch, "delegate-diagnosis")
	g.git(t, "clone", "--no-hardlinks", g.appDir, dir)
	full := g.command(g.ctx, "c", nil, "delegate", "--json", "--agent", agent, "--timeout", "5m", "--idle-timeout", "5m", "--cwd", dir, task)
	allow := map[string]bool{"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "LANG": true, "LC_ALL": true, "TMPDIR": true, "TERM": true, "BASHY_HOME": true, "BASHY_DELEGATE_DEPTH": true}
	var env []string
	for _, kv := range full.Env {
		if k, _, ok := strings.Cut(kv, "="); ok && allow[k] {
			env = append(env, kv)
		}
	}
	full.Env = append(env, "BASHY_DELEGATE_CALLER=genie", "BASHY_DELEGATE_ALLOW="+agent)
	full.Dir = dir
	r := capture(full, nil)
	detail := fmt.Sprintf("err=%v\nstdout=%s\nstderr=%s", r.err, r.stdout, r.detail())
	t.Logf("shape_wish delegate diagnosis (same call, same allow-listed env):\n%s", detail)
	g.mu.Lock()
	g.evidence.Decisions["shape_wish_delegate_diagnosis"] = detail
	g.mu.Unlock()
}
