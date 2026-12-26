package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/qiangli/coreutils/tool"
)

var toolrunMainRe = regexp.MustCompile(`toolrun\.Main\("([^"]+)"\)`)

// TestAllOptionalToolrunMainLinked ensures every optional/<dir>/main.go that
// calls toolrun.Main is registered in tool.Lookup inside cmd/bashy so a new
// linked tool cannot silently fall back to compiling a second copy (S990.2).
func TestAllOptionalToolrunMainLinked(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("..", "..", "optional"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		if os.Getenv("BASHY_RELEASE_CHECK") == "1" {
			t.Fatal("optional submodule is missing in release check (run: git submodule update --init optional)")
		}
		t.Skip("optional submodule not initialized (lives in dhnt/optional)")
	}
	checked := 0
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "internal" {
			continue
		}
		mainPath := filepath.Join("..", "..", "optional", entry.Name(), "main.go")
		data, err := os.ReadFile(mainPath)
		if err != nil {
			continue
		}
		m := toolrunMainRe.FindSubmatch(data)
		if m == nil {
			continue
		}
		name := string(m[1])
		checked++
		if tool.Lookup(name) == nil {
			t.Errorf("optional/%s calls toolrun.Main(%q) but %q is not found by tool.Lookup in cmd/bashy", entry.Name(), name, name)
		}
	}
	if checked < 60 {
		t.Fatalf("checked only %d optional tools calling toolrun.Main; expected >= 60", checked)
	}
}
