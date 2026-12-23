//go:build !windows

package agentos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
	_, err := probeProductWithBudgets(context.Background(), members, 2*time.Second, 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "bash") || !strings.Contains(err.Error(), "timed out") || !strings.Contains(err.Error(), "re-run the installer") {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestInstallProbeSeparateBudgetsRegression(t *testing.T) {
	dir := t.TempDir()
	members := map[string]string{}
	for _, name := range []string{"bashy", "bash", "sh", "outpost"} {
		path := filepath.Join(dir, name)
		// Use the platform sleep directly where available. A tool shim's
		// startup time is unrelated to the per-executable timeout contract.
		body := "#!/bin/sh\nif [ -x /bin/sleep ]; then /bin/sleep 1.5; else sleep 1.5; fi\n"
		if name == "outpost" {
			body += fmt.Sprintf("printf '%%s' '{\"Version\":\"1\",\"OS\":\"%s\",\"Arch\":\"%s\"}'\n", runtime.GOOS, runtime.GOARCH)
		} else {
			body += "echo version-bashy-1\n"
		}
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
		members[name] = path
	}
	// Four probes take at least six seconds combined, so a shared
	// five-second deadline still fails even on an idle host.
	if _, err := probeProductWithBudgets(context.Background(), members, 5*time.Second, 5*time.Second); err != nil {
		t.Fatal(err)
	}
}
