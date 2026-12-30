package gatewaypolicy

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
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
	if runtime.GOOS == "windows" {
		t.Skip("Windows reports os.ErrNotExist rather than ENOTDIR when a file is used as a parent")
	}
	host := t.TempDir()
	t.Setenv("BASHY_HOME", host)
	notDir := filepath.Join(host, "not-a-dir")
	if err := os.WriteFile(notDir, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	// Using a regular file as a parent makes EvalSymlinks return ENOTDIR,
	// which is not os.ErrNotExist and must still refuse.
	badHome := filepath.Join(notDir, "home")
	t.Setenv("HOME", badHome)
	work := filepath.Join(host, "weave", "repo", "workspaces", "story")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.Workspace(work); err == nil || !strings.Contains(err.Error(), badHome) {
		t.Fatalf("expected refusal naming home %q when HOME triggers non-ErrNotExist error, got %v", badHome, err)
	}
}

func TestWorkspaceContainingMissingHomeStillRefused(t *testing.T) {
	data := t.TempDir()
	missingHome := filepath.Join(data, "alice")
	t.Setenv("HOME", missingHome)
	t.Setenv("BASHY_HOME", filepath.Join(data, "bashy"))
	table := &Table{
		names:      make(map[string]string),
		effects:    make(map[string]string),
		workspaces: []string{data},
		home:       filepath.Join(data, "bashy"),
	}
	if _, err := table.Workspace(data); err == nil || !strings.Contains(err.Error(), "contains the home directory") {
		t.Fatalf("expected refusal for listed workspace containing missing HOME parent, got %v", err)
	}
}

func TestWorkspaceMissingHomeOutsideStillRefused(t *testing.T) {
	host := t.TempDir()
	outside := t.TempDir()
	t.Setenv("BASHY_HOME", host)
	t.Setenv("HOME", filepath.Join(host, "no-such-home"))
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.Workspace(outside); err == nil {
		t.Fatal("expected refusal for directory outside allowed workspaces when HOME is missing")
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

func TestWorkspaceDanglingHomeSymlinkRefused(t *testing.T) {
	data := t.TempDir()
	linkDir := t.TempDir()
	linkHome := filepath.Join(linkDir, "alice")
	if err := os.Symlink(filepath.Join(data, "unmounted"), linkHome); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	t.Setenv("HOME", linkHome)
	t.Setenv("BASHY_HOME", filepath.Join(data, "bashy"))
	table := &Table{
		names:      make(map[string]string),
		effects:    make(map[string]string),
		workspaces: []string{data},
		home:       filepath.Join(data, "bashy"),
	}
	if _, err := table.Workspace(data); err == nil || !strings.Contains(err.Error(), strconv.Quote(linkHome)) || !strings.Contains(err.Error(), "set HOME") {
		t.Fatalf("expected refusal naming dangling symlink %q and fix, got %v", linkHome, err)
	}
}

func TestGroupArgvKeepsStrongerRule(t *testing.T) {
	table := &Table{names: map[string]string{"sprint": "audit"}, effects: map[string]string{"write": "approve", "exec": "approve", "net": "allow", "cred": "never"}}
	for _, tc := range []struct {
		effects []string
		want    string
	}{
		{[]string{"write"}, "audit"},
		{[]string{"write", "net"}, "audit"},
		{[]string{"write", "net", "exec"}, "approve"},
		{[]string{"write", "cred", "exec"}, "never"},
		{[]string{"write", "unknown"}, "never"},
	} {
		if got := table.GroupArgv("sprint", []string{"write"}, tc.effects); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.effects, got, tc.want)
		}
	}
	table.names["sprint"] = "never"
	if got := table.GroupArgv("sprint", []string{"write"}, []string{"write", "exec"}); got != "never" {
		t.Fatal(got)
	}
}
