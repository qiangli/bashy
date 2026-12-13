package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ygit "github.com/qiangli/yoke/git"
)

func TestSrcPinsMatchLinkedModules(t *testing.T) {
	for _, repo := range []string{"yoke", "coreutils", "sh", "filebrowser"} {
		pin, err := srcPinnedCommit(repo)
		if err != nil {
			t.Errorf("%s: %v", repo, err)
			continue
		}
		if len(pin) != 40 || !strings.HasPrefix(pin, srcModulePins[repo].commit[:12]) {
			t.Errorf("%s pin = %q", repo, pin)
		}
		record := srcModulePins[repo]
		checkout := strings.TrimSuffix(record.module, "/"+record.subdir)
		if got, err := srcPinnedCommit(checkout); err != nil || got != pin {
			t.Errorf("%s pin = %q, %v; want %q", checkout, got, err, pin)
		}
	}
	if pin, err := srcPinnedCommit("managed"); err != nil || pin != "unknown" {
		t.Errorf("managed external pin = %q, %v", pin, err)
	}
}

// TestSrcPinsReplaceTheLinkedModulePath: `self build --local` points a Go
// replace at the local clone, so a fork published under an upstream path
// must name that path and its in-repo directory. A replace aimed at the
// fork's own path is inert and silently builds the release code.
func TestSrcPinsReplaceTheLinkedModulePath(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for repo, pin := range srcModulePins {
		if pin.replaces == "" {
			if strings.Contains(string(mod), "=> "+pin.module+" ") {
				t.Errorf("%s: go.mod replaces some module with %s; set the pin's replaces", repo, pin.module)
			}
			continue
		}
		if !strings.Contains(string(mod), "replace "+pin.replaces+" => "+pin.module+" ") {
			t.Errorf("%s: go.mod has no `replace %s => %s`", repo, pin.replaces, pin.module)
		}
	}
	if fb := srcModulePins["filebrowser"]; fb.subdir != "backend" {
		t.Errorf("filebrowser subdir = %q, want backend (the module lives in backend/)", fb.subdir)
	}
}

func TestSrcCommandsUseManagedCheckoutPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_OFFLINE", "1")
	seed, commit := seedSrcRepo(t, t.TempDir(), "seed", map[string]string{"README.md": "release"})
	t.Setenv("BASHY_SRC_COMMIT", commit)
	run := func(args ...string) string {
		t.Helper()
		cmd := bashySrcCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("src %v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	checkouts := []string{"github.com/dhnt/bashy", "github.com/qiangli/bashy", "local/notes"}
	for _, repo := range checkouts[:2] {
		dest := filepath.Join(home, "seed", filepath.FromSlash(repo))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := ygit.Clone(ygit.CloneOptions{URL: seed, Path: dest}); err != nil {
			t.Fatal(err)
		}
		run("fetch", repo)
	}
	run("fetch", "--from", seed, "notes")
	show := run("show", "self")
	if !strings.Contains(show, "checkout: "+filepath.Join(home, "src", "github.com", "qiangli", "bashy")) ||
		!strings.Contains(show, "commit: "+commit) {
		t.Fatalf("src show self = %s", show)
	}
	status := run("status")
	for _, repo := range checkouts {
		path := filepath.Join(home, "src", filepath.FromSlash(repo))
		if !strings.Contains(status, "checkout: "+path+"\n") || !isDirPath(filepath.Join(path, ".git")) {
			t.Errorf("missing checkout %s in src status:\n%s", path, status)
		}
		if got := strings.TrimSpace(run("path", repo)); got != path {
			t.Errorf("src path %s = %s, want %s", repo, got, path)
		}
	}
}
