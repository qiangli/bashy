package agentos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeGrantFixture(t *testing.T, home, name string, tools []string) string {
	t.Helper()
	dir := filepath.Join(home, "profiles")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir profiles: %v", err)
	}
	data, err := json.Marshal(tools)
	if err != nil {
		t.Fatalf("marshal profile %q: %v", name, err)
	}
	path := filepath.Join(dir, name+".json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write profile %q: %v", name, err)
	}
	return path
}

func TestProfileGrantCheckCurrent(t *testing.T) {
	t.Run("nil grant", func(t *testing.T) {
		var g *profileGrant
		if err := g.checkCurrent(); err == nil {
			t.Fatal("expected error for nil grant, got nil")
		}
	})

	t.Run("unchanged chain", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "root", []string{"pwd", "ls", "cat"})
		writeGrantFixture(t, home, "child", []string{"pwd", "ls"})

		root := &profileGrant{name: "root", tools: []string{"pwd", "ls", "cat"}}
		child := &profileGrant{name: "child", tools: []string{"pwd", "ls"}, parent: root}

		if err := child.checkCurrent(); err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
	})

	t.Run("empty profile", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "parent", []string{"ls"})
		writeGrantFixture(t, home, "empty", []string{})

		parent := &profileGrant{name: "parent", tools: []string{"ls"}}
		child := &profileGrant{name: "empty", tools: []string{}, parent: parent}

		if err := child.checkCurrent(); err != nil {
			t.Fatalf("expected nil error for empty child profile, got %v", err)
		}
	})

	t.Run("deleted ancestor", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		ancestorPath := writeGrantFixture(t, home, "ancestor", []string{"pwd", "ls"})
		writeGrantFixture(t, home, "child", []string{"pwd"})

		ancestor := &profileGrant{name: "ancestor", tools: []string{"pwd", "ls"}}
		child := &profileGrant{name: "child", tools: []string{"pwd"}, parent: ancestor}

		if err := os.Remove(ancestorPath); err != nil {
			t.Fatalf("remove ancestor profile: %v", err)
		}
		if err := child.checkCurrent(); err == nil {
			t.Fatal("expected error for deleted ancestor, got nil")
		}
	})

	t.Run("changed ancestor", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "ancestor", []string{"pwd", "ls"})
		writeGrantFixture(t, home, "child", []string{"pwd"})

		ancestor := &profileGrant{name: "ancestor", tools: []string{"pwd", "ls"}}
		child := &profileGrant{name: "child", tools: []string{"pwd"}, parent: ancestor}

		writeGrantFixture(t, home, "ancestor", []string{"ls", "pwd"})
		if err := child.checkCurrent(); err == nil {
			t.Fatal("expected error for reordered/changed ancestor, got nil")
		}
	})

	t.Run("child expansion", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "parent", []string{"ls"})
		writeGrantFixture(t, home, "child", []string{"ls", "write_file"})

		parent := &profileGrant{name: "parent", tools: []string{"ls"}}
		child := &profileGrant{name: "child", tools: []string{"ls", "write_file"}, parent: parent}

		if err := child.checkCurrent(); err == nil {
			t.Fatal("expected error for child expansion, got nil")
		}
	})

	t.Run("self cycle", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "loop", []string{"ls"})

		g := &profileGrant{name: "loop", tools: []string{"ls"}}
		g.parent = g

		if err := g.checkCurrent(); err == nil {
			t.Fatal("expected error for self cycle, got nil")
		}
	})

	t.Run("multi-node cycle", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "a", []string{"ls"})
		writeGrantFixture(t, home, "b", []string{"ls"})

		a := &profileGrant{name: "a", tools: []string{"ls"}}
		b := &profileGrant{name: "b", tools: []string{"ls"}, parent: a}
		a.parent = b

		if err := b.checkCurrent(); err == nil {
			t.Fatal("expected error for multi-node cycle, got nil")
		}
	})
}
