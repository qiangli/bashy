package startergate

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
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
	seat := map[string]string{"a": "admin", "b": "contractor", "c": "owner"}[side]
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
	cmd.Env = append(cmd.Env, "PATH="+g.bin+string(os.PathListSeparator)+os.Getenv("PATH"), "SPEC_CLONE="+g.appDir, "APP="+g.appDir,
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
	g.recordAction("a", args)
	cmd := exec.CommandContext(g.ctx, filepath.Join(g.appDir, "bin", g.starter.Binary), args...)
	cmd.Dir = g.appDir
	cmd.Env = append(systemEnv(), "HOME="+o.home, "USERPROFILE="+o.home)
	out := g.must(t, "asking seat loads price sheet", capture(cmd, nil))
	var receipt map[string]any
	if json.Unmarshal([]byte(out), &receipt) != nil || receipt["applied"] != float64(g.starter.ImportCount) || receipt["names_changed"] != false {
		t.Fatalf("load returned no JSON receipt: %s", out)
	}
	g.evidence.Decisions["admin_load"] = out
}
func (g *gate) recipeJudge(t *testing.T) {
	out := g.packStep(t, "judge")
	decoder := json.NewDecoder(strings.NewReader(out))
	for i, count := range []int{38, 7} {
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
	g.evidence.Recipe.Result = map[string]any{"row": g.recipeName, "verdict": "PASS", "base_pass": len(g.evidence.Judges["pack_base"]), "change_pass": len(g.evidence.Judges["pack_change"]), "pack_digest": g.pack.Digest, "fake_layers": recipe.FakeLayers}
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
