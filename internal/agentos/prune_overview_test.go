package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Story a270b978b37b: bare `bashy prune` mounts the read-only overview.
// With fixture stores in a temp home it lists every registered noun with
// its count, size and the exact command that would reclaim it, in text
// and --json, and it removes and creates nothing.
func TestPruneOverviewMountsAndRemovesNothing(t *testing.T) {
	home := t.TempDir()
	stores := map[string]string{
		"HOME":                home,
		"BASHY_HOME":          filepath.Join(home, ".bashy"),
		"BASHY_ARTIFACTS_DIR": filepath.Join(home, "artifacts"),
		"BASHY_FLEET_DIR":     filepath.Join(home, "fleet"),
		"BASHY_BIN_CACHE":     filepath.Join(home, "cache"),
		"BASHY_COORD_DIR":     filepath.Join(home, "coord"),
		"BASHY_SPRINT_DIR":    filepath.Join(home, "sprint"),
		"BASHY_ROOM_DIR":      filepath.Join(home, "room"),
	}
	for key, val := range stores {
		t.Setenv(key, val)
	}
	// A fixture payload the overview must leave exactly where it is.
	payload := filepath.Join(home, "cache", "keep.bin")
	if err := os.MkdirAll(filepath.Dir(payload), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(payload, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixtureStores := []string{"artifacts", "fleet", "cache", "coord", "sprint", "room", ".bashy"}
	snapshot := func() string {
		var parts []string
		for _, dir := range fixtureStores {
			parts = append(parts, dir+":\n"+snapshotTree(t, filepath.Join(home, dir)))
		}
		return strings.Join(parts, "\n")
	}
	before := snapshot()

	want := []string{"agent", "artifact", "claim", "host", "mb", "room", "satellite", "self", "sprint", "src", "weave"}

	cmd := cobraVerb("prune")
	if cmd == nil {
		t.Fatal("prune verb is not mounted")
	}
	var text bytes.Buffer
	cmd.SetOut(&text)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("prune overview: %v\n%s", err, text.String())
	}
	for _, noun := range want {
		if !strings.Contains(text.String(), noun) || !strings.Contains(text.String(), "bashy "+noun+" prune --apply") {
			t.Fatalf("overview text missing %q row with its apply command:\n%s", noun, text.String())
		}
	}

	cmd = cobraVerb("prune")
	var raw bytes.Buffer
	cmd.SetOut(&raw)
	cmd.SetArgs([]string{"--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("prune overview --json: %v", err)
	}
	var rows []struct {
		Noun    string `json:"noun"`
		Count   int    `json:"count"`
		Command string `json:"command"`
	}
	if err := json.Unmarshal(raw.Bytes(), &rows); err != nil {
		t.Fatalf("overview --json does not parse: %v\n%s", err, raw.String())
	}
	if len(rows) != len(want) {
		t.Fatalf("overview rows = %d, want %d: %s", len(rows), len(want), raw.String())
	}
	for i, noun := range want {
		if rows[i].Noun != noun || rows[i].Command != "bashy "+noun+" prune --apply" {
			t.Fatalf("row %d = %+v", i, rows[i])
		}
	}

	if after := snapshot(); after != before {
		t.Fatalf("overview changed the fixture stores:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if _, err := os.Stat(payload); err != nil {
		t.Fatalf("fixture payload was removed: %v", err)
	}
}

func snapshotTree(t *testing.T, root string) string {
	t.Helper()
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return "(absent)"
	}
	var entries []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		entries = append(entries, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(entries, "\n")
}
