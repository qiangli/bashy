package apps

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Run the three real adapters against a static Artisan response. Refuse all
// other commands, including any browser or upload action during preview.
func TestSubmissionPacksCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	bin, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy required on PATH for adapter tests")
	}
	// Artisan and Workflow are in examples only: beside this folder there, not here.
	packs := ".."
	if _, err := os.Stat("../artisan/artisan.bsh"); err != nil {
		packs = "../../examples"
	}
	dir := t.TempDir()
	caches, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	var build map[string]string
	if err = json.Unmarshal(caches, &build); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + dir, "BASHY_BIN_CACHE=" + os.Getenv("BASHY_BIN_CACHE")}
	for key, value := range build {
		env = append(env, key+"="+value)
	}
	shim := filepath.Join(dir, "fixture")
	const fixture = `#!/bin/sh
set -eu
case "$1" in
  jq|sha256sum) exec "$CLI" "$@" ;;
  fetch)
    test "$*" = "fetch --json http://127.0.0.1:18191/artisan.json"
    echo '{"status_code":200,"body":{"works":[{"id":"tour","title":"Studio","summary":"Hand binding"}]}}'
    ;;
  apps) shift; exec "$CLI" --bashsharp apps.bsh "$@" ;;
  workflow) shift; exec "$CLI" --bashsharp "$PACKS/workflow/workflow.bsh" "$@" ;;
  *) echo "$1" >> "$BASHY_HOME/unexpected"; exit 1 ;;
esac
`
	if err := os.WriteFile(shim, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	call := func(script string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"--bashsharp", script}, args...)...)
		cmd.Env = append(env, "BASHY_HOME="+dir, "BASHY_HINTS=off", "CLI="+bin, "PACKS="+packs,
			"ARTISAN_BASHY_BIN="+shim, "WORKFLOW_BASHY_BIN="+shim, "ARTISAN_PASSCODE=never-send",
			"GOWORK=off", "GOPROXY=off")
		out, err := cmd.Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Log(string(exit.Stderr))
			}
			t.Fatalf("%s %v: %v %s", script, args, err, out)
		}
		return out
	}
	type draft struct {
		ID, Target, Route, Status string
		Fields                    map[string]string
	}
	var drafts []draft
	const home = "https://studio.example.org/"
	out := call(packs+"/artisan/artisan.bsh", "share", "tour", "--url", "http://127.0.0.1:18191", "--home", home, "--json")
	if err := json.Unmarshal(out, &drafts); err != nil || len(drafts) != 6 {
		t.Fatalf("social drafts: %v %s", err, out)
	}
	bodies := map[string]string{
		"facebook": "Studio — Hand binding", "instagram": "Hand binding #InTheStudio",
		"linkedin": "Studio\n\nHand binding", "tiktok": "Studio #BehindTheScenes",
		"community-blog": "Hand binding", "youtube": "Hand binding",
	}
	for _, d := range drafts {
		t.Run(d.Target, func(t *testing.T) {
			body, ok := bodies[d.Target]
			delete(bodies, d.Target)
			if !ok || d.ID == "" || d.Status != "draft" || d.Fields["home"] != home || d.Fields["body"] != body {
				t.Fatalf("bad draft: %+v", d)
			}
			if d.Target == "youtube" {
				if d.Route != "api" {
					t.Fatalf("wrong route: %+v", d)
				}
				return
			}
			var sheet struct {
				Fields []struct{ Label, Value string }
			}
			raw := call(packs+"/workflow/workflow.bsh", "submit", "preview", "--id", d.ID, "--json")
			if err := json.Unmarshal(raw, &sheet); err != nil || d.Route != "sheet" {
				t.Fatalf("sheet preview: %v %s", err, raw)
			}
			got := map[string]string{}
			for _, f := range sheet.Fields {
				got[f.Label] = f.Value
			}
			if got["body"] != body || got["home"] != home {
				t.Fatalf("wrong sheet fields: %s", raw)
			}
		})
	}
	pack := filepath.Join(dir, "pack.json")
	source := filepath.Join(dir, "source.json")
	if err := os.WriteFile(pack, call("apps.bsh", "targets", "funding", "--json"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte(`{"title":"Sample","body":"Demo","budget":"100","traction":"3","home":"https://demo.example.org"}`), 0600); err != nil {
		t.Fatal(err)
	}
	out = call(packs+"/workflow/workflow.bsh", "submit", "draft", "--source", source, "--pack", pack, "--json")
	if err := json.Unmarshal(out, &drafts); err != nil || len(drafts) != 2 ||
		drafts[0].Fields["budget"] != "100" || drafts[1].Fields["traction"] != "3" ||
		drafts[1].Fields["budget"] != "" || drafts[0].Fields["traction"] != "" {
		t.Fatalf("funding field isolation: %v %s", err, out)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "unexpected")); !os.IsNotExist(err) {
		t.Fatalf("unexpected side effect: %s %v", data, err)
	}
}
