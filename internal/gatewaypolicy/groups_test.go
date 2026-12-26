package gatewaypolicy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceGrants(t *testing.T) {
	host := t.TempDir()
	t.Setenv("BASHY_HOME", host)
	work := filepath.Join(host, "weave", "repo", "workspaces", "story")
	for _, dir := range []string{work, filepath.Join(host, "defaults")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.Workspace(work); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", filepath.Dir(work), host} {
		if _, err := table.Workspace(dir); err == nil {
			t.Fatalf("unexpected grant for %q", dir)
		}
	}
	if err := os.WriteFile(filepath.Join(host, "defaults", "gateway-groups.yaml"), []byte("workspaces: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	table, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.Workspace(work); err == nil {
		t.Fatal("empty host override retained weave grant")
	}
}

func TestWorkspaceNonexistentHomeAllowed(t *testing.T) {
	host := t.TempDir()
	t.Setenv("BASHY_HOME", host)
	t.Setenv("HOME", filepath.Join(host, "no-such-home"))
	work := filepath.Join(host, "weave", "repo", "workspaces", "story")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.Workspace(work); err != nil {
		t.Fatalf("valid workspace refused with nonexistent HOME: %v", err)
	}
}

func TestWorkspaceHomeOtherErrorStillRefuses(t *testing.T) {
	host := t.TempDir()
	t.Setenv("BASHY_HOME", host)
	notDir := filepath.Join(host, "not-a-dir")
	if err := os.WriteFile(notDir, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	// Using a regular file as a parent makes EvalSymlinks return ENOTDIR,
	// which is not os.ErrNotExist and must still refuse.
	t.Setenv("HOME", filepath.Join(notDir, "home"))
	work := filepath.Join(host, "weave", "repo", "workspaces", "story")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.Workspace(work); err == nil {
		t.Fatal("expected refusal when HOME triggers non-ErrNotExist error")
	}
}

func TestWorkspaceContainingHomeStillRefused(t *testing.T) {
	parent := t.TempDir()
	home := filepath.Join(parent, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	table := &Table{
		names:      make(map[string]string),
		effects:    make(map[string]string),
		workspaces: []string{parent},
		home:       filepath.Join(home, ".bashy"),
	}
	if _, err := table.Workspace(parent); err == nil || !strings.Contains(err.Error(), "contains the home directory") {
		t.Fatalf("expected refusal for dir containing HOME, got %v", err)
	}
}
