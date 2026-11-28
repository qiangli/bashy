package agentos

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/src"
)

// TestCommandKindCoreVerbsMatchDoc pins the util verb list of
// docs/commands-utils-tools.md to the locked core verb set, so the doc and the
// code cannot drift, and checks every core verb reports kind util.
func TestCommandKindCoreVerbsMatchDoc(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "commands-utils-tools.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, block, ok := strings.Cut(string(b), "```text core-verbs\n")
	if !ok {
		t.Fatal("docs/commands-utils-tools.md: no ```text core-verbs block")
	}
	block, _, _ = strings.Cut(block, "```")
	doc := strings.Fields(block)
	want := src.CoreVerbs()
	if !slices.Equal(doc, want) {
		t.Fatalf("doc core verbs = %q, want src.CoreVerbs() = %q", doc, want)
	}
	builtins, core, verbs := commandsCatalog()
	hidden := hiddenVerbsCatalog()
	all := append(append([]string(nil), verbs...), hidden...)
	for _, v := range want {
		info := commandFeatureReport(v, builtins, core, all, hidden, gnuCoreutilsInventory{})
		if info["kind"] != kindUtil {
			t.Errorf("core verb %s: kind = %v, want %s (class %v)", v, info["kind"], kindUtil, info["class"])
		}
	}
}

// TestCommandKindByClass pins one name per kind of command.
func TestCommandKindByClass(t *testing.T) {
	builtins, core, verbs := commandsCatalog()
	hidden := hiddenVerbsCatalog()
	all := append(append([]string(nil), verbs...), hidden...)
	for name, want := range map[string]any{
		"cd":              kindUtil, // POSIX builtin
		"shopt":           kindUtil, // bash builtin
		"awd":             kindUtil, // bashy's own builtin, reported as a verb
		"cat":             kindUtil, // POSIX coreutils
		"posix-providers": kindUtil, // POSIX provider front
		"commands":        kindUtil, // core verb
		"base64":          kindTool, // GNU-only coreutils: optional tool, stays linked
		"jq":              kindTool, // bashy applet
		"sprint":          kindTool, // workplace verb
		"nope-xyz":        nil,      // unknown: no kind
	} {
		info := commandFeatureReport(name, builtins, core, all, hidden, gnuCoreutilsInventory{})
		if got := info["kind"]; got != want {
			t.Errorf("%s: kind = %v, want %v (class %v)", name, got, want, info["class"])
		}
	}
	for _, r := range atlasCatalog(builtins, core, verbs, hidden) {
		if r.Kind != kindUtil && r.Kind != kindTool {
			t.Errorf("atlas record %s: kind %q, want util or tool", r.Name, r.Kind)
		}
	}
}
