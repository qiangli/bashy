package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Fake just the fleet and model. The real bashy creates the fixtures
// and executes the submitted commands in its throwaway repository.
func TestFakeAgents(t *testing.T) {
	real, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "observations")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("EXAM_LOG", log)
	t.Setenv("BASHY_CAPABILITY_DIR", t.TempDir())
	script := `#!/bin/sh
case "$1" in
agent)
 for row in 'cheap free codex:gpt6-astra' 'paid metered codex:gpt-5.5'; do set -- $row
 printf '{"t":"node","attrs":{"name":"%s","billing":"%s","binding":"%s"}}\n' "$1" "$2" "$3"
 done ;;
delegate)
 case "$*" in *"--timeout 5m"*) ;; *) exit 2;; esac
 case "$*" in
 *"--agent paid"*) echo '{"output":"[]"}';;
 *) echo '{"output":"[\\"bashy\\",\\"kb\\",\\"show\\",\\"gate-page\\"]"}';;
 esac ;;
capability) echo "$* $PWD" >> "$EXAM_LOG"; exec REAL_BINARY "$@" ;;
*) exec REAL_BINARY "$@" ;;
esac
`
	if err = os.WriteFile(filepath.Join(bin, "bashy"), []byte(strings.ReplaceAll(script, "REAL_BINARY", "'"+real+"'")), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err = roster([]string{"paid"}, false); err == nil {
		t.Fatal("metered launch allowed")
	}
	agents, err := roster([]string{"cheap", "paid"}, true)
	if err != nil {
		t.Fatal(err)
	}
	qs := []situation{{N: 4, Situation: "read page", Expects: []string{"F1"}}}
	for _, a := range agents {
		if err = examine(a, qs, map[string][]string{"F1": {"kb", "show", "gate-page"}}, "", root); err != nil {
			t.Fatal(err)
		}
	}
	best, err := command("", nil, real, "capability", "best", capability, "--all")
	if err != nil || !strings.Contains(string(best), "[host]") {
		t.Fatalf("matrix lookup: %v: %s", err, best)
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"--agent codex:gpt6-astra --capability " + capability + " --outcome pass --latency", "--agent codex:gpt-5.5 --capability " + capability + " --outcome fail --latency"} {
		if !strings.Contains(string(raw), s) {
			t.Fatalf("missing %q in %s", s, raw)
		}
	}
}

func TestHistoricalKey(t *testing.T) {
	var qs []situation
	var key map[string][]string
	for file, target := range map[string]any{"situations.json": &qs, "key.json": &key} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, target); err != nil {
			t.Fatal(err)
		}
	}
	if len(qs) != 18 {
		t.Fatal(len(qs))
	}
	for _, q := range qs {
		for _, step := range q.Expects {
			if len(key[step]) == 0 {
				t.Fatal(step)
			}
		}
	}
	if !matches(key["W6"], []string{"todo", "done", "abcdef12"}, "added abcdef12 [todo]") || matches(key["W6"], []string{"todo", "done", "abcdef13"}, "added abcdef12 [todo]") {
		t.Fatal("returned id mismatch")
	}
}
