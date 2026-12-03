// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

func isolateEmbeddedGoAdapter(t *testing.T) {
	t.Helper()
	// Use the test toolchain and its caches with a scratch Bashy home.
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHPP_GO", goTool)
	for _, key := range []string{"GOCACHE", "GOMODCACHE"} {
		out, err := exec.Command(goTool, "env", key).Output()
		if err != nil {
			t.Fatalf("go env %s: %v", key, err)
		}
		t.Setenv(key, strings.TrimSpace(string(out)))
	}
	home, cwd := t.TempDir(), t.TempDir()
	t.Setenv("BASHY_SELF", "")
	t.Setenv("BASHY_SCRIPT_PATH", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("BASHY_ADAPTER_CACHE", t.TempDir())
	t.Setenv(adaptersRootEnv, "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=readonly")
	t.Setenv("BASHY_HINTS", "off")
	t.Setenv("BASHY_AGENTIC", "")
	t.Setenv("BASHY_AGENT", "")
	t.Setenv("BASHY_PROFILE", "")
	t.Chdir(cwd)
	t.Setenv("PWD", cwd)

	roots, fetch := adapterCandidateRoots, adapterSourceFetch
	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error {
		t.Fatal("embedded Go fence tried to fetch the Bashy source tree")
		return os.ErrNotExist
	}
	t.Cleanup(func() { adapterCandidateRoots, adapterSourceFetch = roots, fetch })
}

func TestEmbeddedGoFenceSkills(t *testing.T) {
	for _, name := range []string{"apps", "toolbox"} {
		t.Run(name, func(t *testing.T) {
			isolateEmbeddedGoAdapter(t)
			useAppsDoorFixture(t)
			stdout, stderr, status := captureCommandAdapterRun(t, "examples", name, name, []string{"list", "--json"})
			if status != 0 || !json.Valid([]byte(stdout)) {
				t.Fatalf("embedded %s list --json: status=%d, stdout=%q, stderr=%q", name, status, stdout, stderr)
			}
		})
	}
}

func TestGatewayAppsHostListFromEmbeddedMirror(t *testing.T) {
	isolateEmbeddedGoAdapter(t)
	useAppsDoorFixture(t)
	t.Setenv(adapterExecEnv, "1") // TestMain runs the Bashy CLI in the child.
	stdout, stderr, status := gatewayAppsRun(context.Background(), []string{"list", "--json"})
	if status != 0 || !json.Valid([]byte(stdout)) {
		t.Fatalf("embedded gateway apps list: status=%d, stdout=%q, stderr=%q", status, stdout, stderr)
	}
}

func TestEmbeddedGoFenceModuleMetadata(t *testing.T) {
	isolateEmbeddedGoAdapter(t)
	err := fs.WalkDir(adapterembed.FS, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".bsh") {
			return err
		}
		script, err := fs.ReadFile(adapterembed.FS, name)
		if err != nil || !layout.NeedsGoModule(script) {
			return err
		}
		t.Run(name, func(t *testing.T) {
			staged := materializeEmbeddedAdapter(name)
			if staged == "" {
				t.Fatal("could not materialize script and its Go module")
			}
			dir := filepath.Dir(staged)
			cmd := exec.Command("go", "mod", "edit", "-json", filepath.Join(dir, "go.mod"))
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("invalid or missing staged go.mod: %v: %s", err, out)
			}
			var manifest struct {
				Require []struct{ Path string }
				Replace []struct {
					New struct{ Path, Version string }
				}
			}
			if err := json.Unmarshal(out, &manifest); err != nil {
				t.Fatal(err)
			}
			for _, replacement := range manifest.Replace {
				if replacement.New.Version == "" {
					t.Errorf("staged go.mod needs a local checkout at %s", replacement.New.Path)
				}
			}
			if len(manifest.Require) != 0 {
				sum, err := os.ReadFile(filepath.Join(dir, "go.sum"))
				if err != nil || len(sum) == 0 {
					t.Fatalf("staged module has dependencies and needs go.sum: %v", err)
				}
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEmbeddedGoFenceCastLocalPackage(t *testing.T) {
	isolateEmbeddedGoAdapter(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// TestMain echoes the fixture argument without running any tests.
	stdout, stderr, status := captureCommandAdapterRun(t, "examples", "cast", "cast",
		[]string{"record", "-", "--", exe, "fixture"})
	header, _, _ := strings.Cut(stdout, "\n")
	var cast struct {
		Version int
	}
	if err := json.Unmarshal([]byte(header), &cast); err != nil || status != 0 || cast.Version != 2 {
		t.Fatalf("embedded cast: status=%d, stdout=%q, stderr=%q", status, stdout, stderr)
	}
}
