// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"path/filepath"
	"strings"
	"testing"
)

// isolatedStewardFleet points the catalog at an empty fleet dir, so only the
// embedded baseline agents exist, and treats every tool as operable.
func isolatedStewardFleet(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	old := stewardOperable
	stewardOperable = func(string) (bool, string) { return true, "" }
	t.Cleanup(func() { stewardOperable = old })
}

// REGRESSION (operator's first real run, sprint 776): `steward start --tool
// codex` seated opencode-glm-5.3. The --tool value was accepted and never
// used to filter the candidates.
func TestStewardSelectionHonoursTool(t *testing.T) {
	isolatedStewardFleet(t)
	sel, err := selectStewardAgent("", "codex", 0)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Chosen.Tool != "codex" {
		t.Fatalf("--tool codex chose %s (tool %s)", sel.Chosen.Name, sel.Chosen.Tool)
	}
	for _, r := range sel.Runners {
		if r.Tool != "codex" {
			t.Errorf("runner %s uses %s, not codex", r.Name, r.Tool)
		}
	}
}

// REGRESSION (same run): `steward start --agent codex`, and the owner typing
// `switch to codex`, were refused with `no agent "codex"`. A bare tool name
// means the best agent on that tool.
func TestStewardBareToolNameSelectsThatTool(t *testing.T) {
	isolatedStewardFleet(t)
	sel, err := selectStewardAgent("codex", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Chosen.Tool != "codex" || sel.Explicit {
		t.Fatalf("--agent codex chose %s (tool %s, explicit %v)", sel.Chosen.Name, sel.Chosen.Tool, sel.Explicit)
	}

	name, err := validateStewardAgentViaCatalog("codex")
	if err != nil {
		t.Fatal(err)
	}
	if name == "codex" || !strings.HasPrefix(name, "codex") {
		t.Fatalf("switch to codex resolved to %q, want a concrete codex agent", name)
	}
}

func TestStewardSelectionRefusesUnknownTool(t *testing.T) {
	isolatedStewardFleet(t)
	if _, err := selectStewardAgent("", "no-such-tool", 0); err == nil || !strings.Contains(err.Error(), `no tool "no-such-tool"`) {
		t.Fatalf("err = %v", err)
	}
	if _, err := validateStewardAgentViaCatalog("no-such-agent"); err == nil || !strings.HasPrefix(err.Error(), "steward switch:") {
		t.Fatalf("err = %v", err)
	}
}
