// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

func isolateMemory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BASHY_AGENT_MEMORY_DIR", dir)
	t.Setenv("BASHY_AGENT", "muse-wonder")
	oldSources := memorySources
	oldEditor := memoryRunEditor
	memorySources = nil
	memoryRunEditor = func(string) error { return nil }
	t.Cleanup(func() { memorySources, memoryRunEditor = oldSources, oldEditor })
	return dir
}

func TestMemoryVerbArgumentHandling(t *testing.T) {
	isolateMemory(t)
	var out bytes.Buffer
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"no args", nil},
		{"unknown subcommand", []string{"frobnicate"}},
		{"show without key", []string{"show"}},
		{"show with two keys", []string{"show", "role:steward", "role:other"}},
		{"show with invalid key", []string{"show", "notakey"}},
		{"show with unknown flag", []string{"show", "role:steward", "--bogus"}},
		{"note without text", []string{"note", "role:steward"}},
		{"note without key", []string{"note"}},
		{"edit without key", []string{"edit"}},
		{"edit with two keys", []string{"edit", "role:steward", "role:other"}},
		{"edit with unknown flag", []string{"edit", "role:steward", "--bogus"}},
	} {
		out.Reset()
		if code := dispatchMemoryIO(&out, tc.args); code != 2 {
			t.Errorf("%s: exit = %d, want 2", tc.name, code)
		}
	}
	out.Reset()
	if code := dispatchMemoryIO(&out, []string{"help"}); code != 0 {
		t.Fatalf("help exit = %d, want 0", code)
	}
	for _, want := range []string{"show", "note", "edit"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("usage missing %q: %q", want, out.String())
		}
	}
}

func TestMemoryShowNoteRoundTrip(t *testing.T) {
	isolateMemory(t)
	if code := memoryNote([]string{"role:steward", "hello", "world"}); code != 0 {
		t.Fatalf("note exit = %d, want 0", code)
	}
	var out bytes.Buffer
	if code := memoryShow(&out, []string{"role:steward"}); code != 0 {
		t.Fatalf("show exit = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "hello world") || !strings.Contains(out.String(), "muse-wonder") {
		t.Fatalf("show brief missing note/author:\n%s", out.String())
	}
	out.Reset()
	if code := memoryShow(&out, []string{"role:steward", "--notes"}); code != 0 {
		t.Fatalf("show --notes exit = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "hello world") {
		t.Fatalf("show --notes missing note:\n%s", out.String())
	}
	// Brief frames notes under a heading; --notes returns the raw document.
	if strings.Contains(out.String(), "## Notes") {
		t.Fatalf("show --notes should print notes only, got:\n%s", out.String())
	}
	out.Reset()
	if code := memoryShow(&out, []string{"role:steward", "--json"}); code != 0 {
		t.Fatalf("show --json exit = %d, want 0", code)
	}
	for _, want := range []string{`"key": "role:steward"`, `"brief":`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("show --json missing %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	if code := memoryShow(&out, []string{"role:steward", "--notes", "--json"}); code != 0 {
		t.Fatalf("show --notes --json exit = %d, want 0", code)
	}
	for _, want := range []string{`"key": "role:steward"`, `"notes":`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("show --notes --json missing %q:\n%s", want, out.String())
		}
	}
}

func TestMemoryNoteFullMessage(t *testing.T) {
	dir := isolateMemory(t)
	// Seed a store at the cap via the store API path the verb uses.
	if code := memoryNote([]string{"role:steward", strings.Repeat("n", 16<<10)}); code == 0 {
		t.Log("oversized single note refused (expected on this path)")
	}
	// Fill deterministically: repeated notes until the cap refuses one.
	full := false
	for i := 0; i < 64 && !full; i++ {
		code := memoryNote([]string{"role:steward", strings.Repeat("x", 512)})
		if code == 1 {
			full = true
		} else if code != 0 {
			t.Fatalf("filling note exit = %d, want 0 or 1", code)
		}
	}
	if !full {
		t.Fatal("notes never reported full after filling to the cap")
	}
	// The refusal text is the contract: it must tell the operator to rewrite
	// with edit. Capture stderr through a fresh refusal.
	stderr := captureStderr(t, func() {
		if code := memoryNote([]string{"role:steward", strings.Repeat("y", 512)}); code != 1 {
			t.Errorf("full note exit = %d, want 1", code)
		}
	})
	for _, want := range []string{"full", "bashy memory edit role:steward"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("full-notes message missing %q: %q", want, stderr)
		}
	}
	_ = dir
}

func TestMemoryEditFileFlagPrintsPath(t *testing.T) {
	dir := isolateMemory(t)
	stdout := captureStdout(t, func() {
		if code := memoryEdit([]string{"role:steward", "--file"}); code != 0 {
			t.Errorf("edit --file exit = %d, want 0", code)
		}
	})
	wantSuffix := filepath.Join("notes.md")
	if !strings.HasPrefix(strings.TrimSpace(stdout), dir) || !strings.HasSuffix(strings.TrimSpace(stdout), wantSuffix) {
		t.Fatalf("edit --file printed %q, want a notes.md path under %s", stdout, dir)
	}
}

func TestMemoryShowResolvesSprintContinuity(t *testing.T) {
	isolateUnifiedInbox(t)
	if code := memoryNote([]string{"role:conductor:1", "keep builds targeted"}); code != 0 {
		t.Fatalf("memory note exit = %d, want 0", code)
	}
	// Seed a sprint card and checkpoint so default memorySources resolves SprintContinuity.
	execTestSprintCmd(t, "add", "Memory show sprint", "--primary-goal", "verify show", "--spec", "docs/plan.md")
	const mgr = "memory-show-mgr"
	if err := fleet.New().SaveAgent(fleet.Agent{Name: mgr, Tool: "codex", Model: "gpt5.6-sol"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEAVE_CONDUCTOR", mgr)
	execTestSprintCmd(t, "take", "1", "--owner", mgr)
	execTestSprintCmd(t, "checkpoint", "1", "-m", "checkpointed continuity via default sources")

	var out bytes.Buffer
	if code := memoryShow(&out, []string{"role:conductor:1"}); code != 0 {
		t.Fatalf("memory show exit = %d, want 0", code)
	}
	for _, want := range []string{"keep builds targeted", "## Sprint continuity", "checkpointed continuity via default sources"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("memory show missing %q:\n%s", want, out.String())
		}
	}
}
