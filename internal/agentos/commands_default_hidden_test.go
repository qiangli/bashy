package agentos

import (
	"bytes"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestDefaultHiddenVerbs(t *testing.T) {
	_, _, verbs := commandsCatalog()
	def := classSections(false)
	full := classSections(true)

	var defText, fullText bytes.Buffer
	printClassSections(&defText, false, false, runtime.GOOS)
	printClassSections(&fullText, false, true, "any")

	inFeatured := map[string]bool{}
	for _, row := range def.Featured {
		for _, n := range row.Commands {
			inFeatured[n] = true
		}
	}
	atlasByName := map[string]atlasRecord{}
	for _, r := range liveAtlas(false) {
		atlasByName[r.Name] = r
	}

	if len(defaultHiddenVerbs) != 14 {
		t.Fatalf("len(defaultHiddenVerbs) = %d, want 14", len(defaultHiddenVerbs))
	}
	for _, name := range defaultHiddenVerbs {
		// Stale-name guard: every hidden name must still be a live verb.
		if !slices.Contains(verbs, name) {
			t.Errorf("defaultHiddenVerbs entry %q is no longer a catalog verb", name)
		}
		// Absent from default --json sections.
		if inFeatured[name] {
			t.Errorf("%q still in default featured list", name)
		}
		if slices.Contains(def.More, name) {
			t.Errorf("%q still in default more list", name)
		}
		// Absent from default printed text.
		if containsWord(defText.String(), name) {
			t.Errorf("%q still appears in default printed list", name)
		}
		// Present in full --all list (--json and text).
		if !slices.Contains(full.More, name) {
			t.Errorf("%q missing from --all more list", name)
		}
		if !containsWord(fullText.String(), name) {
			t.Errorf("%q missing from --all printed list", name)
		}
		// Still present in liveAtlas(false) for search / `bashy commands NAME`.
		if _, ok := atlasByName[name]; !ok {
			t.Errorf("%q missing from liveAtlas(false)", name)
		}
	}
	if !strings.Contains(defText.String(), "14 low-usage") || !strings.Contains(defText.String(), "bashy commands --all") {
		t.Errorf("default footer missing '14 low-usage' / 'bashy commands --all': %q", defText.String())
	}
}

func containsWord(text, word string) bool {
	for _, tok := range strings.Fields(text) {
		if tok == word {
			return true
		}
	}
	return false
}
