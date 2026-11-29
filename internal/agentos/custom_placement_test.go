// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCustomHoldsNoTool pins that custom/ holds only the adapter mechanism
// (Sprint 749 M3). It must contain no tool directories — only the mechanism
// (internal/adapter, internal/toolshortcut), the non-internal bridge
// packages optional/ uses to reach that mechanism across the module
// boundary (adapter, toolshortcut), the README, and the module files.
func TestCustomHoldsNoTool(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	customDir := filepath.Join(root, "custom")
	entries, err := os.ReadDir(customDir)
	if err != nil {
		t.Fatalf("read custom dir: %v", err)
	}
	allowed := map[string]bool{
		"internal":      true,
		"adapter":       true,
		"toolshortcut":  true,
		"README.md":     true,
		"go.mod":        true,
		"go.sum":        true,
	}
	for _, e := range entries {
		name := e.Name()
		if allowed[name] {
			continue
		}
		// Hidden or editor files are not tools, but they should not be committed.
		if strings.HasPrefix(name, ".") {
			continue
		}
		t.Errorf("custom/%s is unexpected: custom must hold only the adapter mechanism (internal/adapter, internal/toolshortcut), their non-internal bridge packages (adapter/, toolshortcut/), README.md, go.mod, go.sum; tool adapters belong in optional/", name)
	}
	// Also verify that the expected mechanism and bridge subdirs exist.
	for _, p := range []string{
		filepath.Join(customDir, "internal", "adapter"),
		filepath.Join(customDir, "internal", "toolshortcut"),
		filepath.Join(customDir, "adapter"),
		filepath.Join(customDir, "toolshortcut"),
	} {
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			t.Errorf("custom mechanism missing: %s", p)
		}
	}
}
