//go:build !windows

package agentos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestInstallShimScopeRegression(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, "isolated"))
	t.Setenv("BASHY_SHIM_DIR", "")
	old, _ := os.Getwd()
	if err := os.Chdir(project); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	ins := shimInstaller("agy")
	if _, err := ins.install("/bin/sh", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "isolated", "shims", "bash")); err != nil {
		t.Fatal(err)
	}
	if _, err := ins.install("/bin/sh", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".bashy", "shims", "bash")); err != nil {
		t.Fatal(err)
	}
	override := filepath.Join(home, "override")
	t.Setenv("BASHY_SHIM_DIR", override)
	if _, err := ins.install("/bin/sh", true); err != nil {
		t.Fatal(err)
	}
	if _, err := ins.install("/bin/sh", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(override, "bash")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".bashy", "shims")); !os.IsNotExist(err) {
		t.Fatalf("real shims touched: %v", err)
	}
}

func TestInstallProbeTimeoutRegression(t *testing.T) {
	dir := t.TempDir()
	members := map[string]string{}
	for _, name := range []string{"bashy", "bash", "sh", "outpost"} {
		path := filepath.Join(dir, name)
		body := "#!/bin/sh\n"
		if name == "outpost" {
			body += fmt.Sprintf("printf '%%s' '{\"Version\":\"1\",\"OS\":\"%s\",\"Arch\":\"%s\"}'\n", runtime.GOOS, runtime.GOARCH)
		} else if name == "bash" {
			body += "exec sleep 20\n"
		} else {
			body += "echo version-bashy-1\n"
		}
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
		members[name] = path
	}
	// A freshly written script can be slow to start on macOS. Warm the
	// quick fixtures before timing the deliberately sleeping bash probe.
	for _, name := range []string{"outpost", "bashy", "sh"} {
		args := []string{"--version"}
		if name == "outpost" {
			args = []string{"version", "--json"}
		}
		if err := exec.CommandContext(t.Context(), members[name], args...).Run(); err != nil {
			t.Fatalf("warm %s fixture: %v", name, err)
		}
	}
	_, err := probeProductWithBudgets(context.Background(), members, 2*time.Second, 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "probe bash timed out") || !strings.Contains(err.Error(), "re-run the installer") {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestInstallProbeSeparateBudgetsRegression(t *testing.T) {
	dir := t.TempDir()
	members := map[string]string{}
	for _, name := range []string{"bashy", "bash", "sh", "outpost"} {
		path := filepath.Join(dir, name)
		body := "#!/bin/sh\nexit 1\n"
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
		members[name] = path
	}
	// Exercise the actual deadline logic with deterministic elapsed time.
	// The timeout regression above still launches real programs.
	synctest.Test(t, func(t *testing.T) {
		seen := make(map[string]bool)
		run := func(ctx context.Context, exe string, args ...string) ([]byte, error) {
			want := 2 * time.Second
			if seen[exe] {
				want = time.Second
			}
			seen[exe] = true
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != want {
				t.Fatalf("%s did not get a fresh %v budget", filepath.Base(exe), want)
			}
			time.Sleep(700 * time.Millisecond)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if exe == members["outpost"] {
				return fmt.Appendf(nil, `{"Version":"1","OS":"%s","Arch":"%s"}`, runtime.GOOS, runtime.GOARCH), nil
			}
			return []byte("version-bashy-1\n"), nil
		}
		if _, err := probeProductUsing(context.Background(), members, 2*time.Second, time.Second, run); err != nil {
			t.Fatal(err)
		}
		if len(seen) != len(members) {
			t.Fatalf("probed %d of %d members", len(seen), len(members))
		}
	})
}
