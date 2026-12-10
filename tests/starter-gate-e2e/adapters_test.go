package startergate

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// Every gate command runs with BASHY_ADAPTERS_ROOT=g.bin, an authoritative
// adapter root holding only stagedYokeAdapters. A script the gate runs that
// calls a yoke adapter verb missing from that root stops with "adapter ...
// not found" (story 29c01704ba9d: team-triage's `todo --app APP show`). Each
// yoke adapter verb those scripts call through "$BIN" must therefore be staged.
func TestStagedAdaptersCoverGateScripts(t *testing.T) {
	root := filepath.Join("..", "..")
	call := regexp.MustCompile(`"\$BIN" ([a-z][a-z0-9-]*)`)
	for _, script := range []string{filepath.Join("examples", "team-triage", "team-triage.bsh")} {
		body, err := os.ReadFile(filepath.Join(root, script))
		if err != nil {
			t.Fatal(err)
		}
		calls := call.FindAllSubmatch(body, -1)
		if len(calls) == 0 {
			t.Fatalf("%s: found no \"$BIN\" VERB calls; this check no longer reads the script's verbs", script)
		}
		for _, m := range calls {
			verb := string(m[1])
			if _, err := os.Stat(filepath.Join(root, "yoke", verb, verb+".bsh")); err != nil {
				continue // not a yoke adapter verb
			}
			if !slices.Contains(stagedYokeAdapters, verb) {
				t.Errorf("%s calls the yoke adapter verb %q, which the gate does not stage under its BASHY_ADAPTERS_ROOT. Add %q to stagedYokeAdapters in app_test.go.", script, verb, verb)
			}
		}
	}
}
