package main

import (
	"encoding/json"
	"errors"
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
	promptFile := filepath.Join(bin, "prompt")
	t.Setenv("BASHY_ADAPTERS_ROOT", root)
	t.Setenv("EXAM_PROMPT", promptFile)
	t.Setenv("EXAM_LOG", log)
	t.Setenv("BASHY_CAPABILITY_DIR", t.TempDir())
	script := `#!/bin/sh
case "$1" in
agent)
 for row in 'cheap free codex:gpt6-astra' 'paid metered codex:gpt-5.5' 'locked free agy:gemini4-carbon'; do set -- $row
 printf '{"t":"node","attrs":{"name":"%s","billing":"%s","binding":"%s"}}\n' "$1" "$2" "$3"
 done ;;
delegate)
 for instruction do :; done
 printf %s "$instruction" > "$EXAM_PROMPT"
 case "$*" in *"--timeout 5m"*) ;; *) exit 2;; esac
 case "$*" in
 *"--agent locked"*) echo 'a notice before the reply'; echo '{"exit_code":1,"error":{"kind":"auth","message":"delegate: not signed in"}}'; exit 1;;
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
		if err = examine(a, qs, map[string][]string{"F1": {"kb", "show", "gate-page"}}, "", root, "open"); err != nil {
			t.Fatal(err)
		}
	}
	best, err := command("", nil, real, "capability", "best", "tool-use", "--all")
	if err != nil || !strings.Contains(string(best), "[host]") {
		t.Fatalf("matrix lookup: %v: %s", err, best)
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"--agent codex:gpt6-astra --capability tool-use --outcome pass --latency", "--agent codex:gpt-5.5 --capability tool-use --outcome fail --latency"} {
		if !strings.Contains(string(raw), s) {
			t.Fatalf("missing %q in %s", s, raw)
		}
	}
	// An agent that cannot be started is a fault of the run: an error, and
	// nothing recorded for it.
	locked, err := roster([]string{"locked"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = examine(locked[0], qs, map[string][]string{"F1": {"kb", "show", "gate-page"}}, "", root, "open"); !errors.Is(err, errAgentUnavailable) {
		t.Fatalf("an agent that could not start: %v", err)
	}
	if raw, _ = os.ReadFile(log); strings.Contains(string(raw), "agy:gemini4-carbon") {
		t.Fatalf("a result was recorded for an agent that never answered: %s", raw)
	}
	fixture := t.TempDir()
	data := filepath.Join(fixture, "examples", "sentence-exam")
	list := filepath.Join(fixture, "cmd", "bashy", "testdata")
	for _, dir := range []string{data, list} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "yoke"), filepath.Join(fixture, "yoke")); err != nil {
		t.Fatal(err)
	}
	const row = "| F1 | `bashy kb show gate-page` |"
	for path, content := range map[string]string{
		filepath.Join(data, "situations.json"):   `[{"N":4,"Situation":"read page","Expects":["F1"]}]`,
		filepath.Join(data, "key.json"):          `{"F1":["kb","show","gate-page"]}`,
		filepath.Join(list, "dhnt-sentences.md"): "history\n" + row + "\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const suffix = "\nSituation: read page\nReply with only a JSON argv array starting with bashy for the next command. Use [] if no sentence fits. Use canonical argument order. Use echo ready for a script that prints ready."
	for _, tc := range []struct{ mode, reference, capability string }{
		{"", row, "tool-use"},
		{"open", row, "tool-use"},
		{"link", "Official command reference: " + officialSentences, "tool-use-closed-link"},
		{"none", "", "tool-use-closed-none"},
	} {
		args := []string{"--data", data}
		if tc.mode != "" {
			args = append(args, "--book", tc.mode)
		}
		if err := os.Truncate(log, 0); err != nil {
			t.Fatal(err)
		}
		if err := run(append(args, "cheap")); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(promptFile)
		if err != nil || string(got) != tc.reference+suffix {
			t.Fatalf("book=%q prompt: %q (%v)", tc.mode, got, err)
		}
		record, err := os.ReadFile(log)
		if err != nil || !strings.Contains(string(record), "--capability "+tc.capability+" --outcome pass ") {
			t.Fatalf("book=%q record: %s (%v)", tc.mode, record, err)
		}
		best, err := command("", nil, real, "capability", "best", tc.capability, "--all")
		if err != nil || !strings.Contains(string(best), "[host]") {
			t.Fatalf("book=%q matrix lookup: %s (%v)", tc.mode, best, err)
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
