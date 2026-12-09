package gatewaypolicy

import (
	"os"
	"path/filepath"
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
