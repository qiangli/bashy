//go:build !windows

// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestInstallAgentMuseRealExecutableSequence is the Sprint 801 M3
// real-executable sequence in a throwaway home: check, --all --yes, check
// (from two directories), the real muse executable started with the echo
// provider must start the local server and list its tools, uninstall, check.
// The uninstall must restore the prior state, a pre-wired shell included.
// The test writes no agent config itself; every write goes through
// install-agent. It needs no account and skips when either executable is
// absent.
func TestInstallAgentMuseRealExecutableSequence(t *testing.T) {
	museBin, err := exec.LookPath("muse")
	if err != nil {
		t.Skip("muse executable not available")
	}
	bashyBin, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy executable not available")
	}
	home := setupAllHome(t)
	// The shell under test and the registered MCP server are the real bashy
	// binary, so muse starts the genuine local server.
	t.Setenv("BASHY_SELF", bashyBin)
	t.Setenv("BASHY_PREFS", "")
	origSelf := mcpSelfExecutable
	mcpSelfExecutable = func() (string, error) { return bashyBin, nil }
	t.Cleanup(func() { mcpSelfExecutable = origSelf })

	run := func(args ...string) (string, int) {
		return captureInstallAgentStdout(t, func() int { return dispatchInstallAgent(args) })
	}

	// Fresh home: every part reports missing.
	out, code := run("muse", "--all", "--check")
	if code == 0 || !strings.Contains(out, "muse shell: missing") ||
		!strings.Contains(out, "muse mcp: missing") || !strings.Contains(out, "muse skill: missing") {
		t.Fatalf("fresh check code=%d out=%s", code, out)
	}

	// Pre-wire the shell only; --all --uninstall must keep it.
	if out, code := run("muse"); code != 0 {
		t.Fatalf("pre-wire shell code=%d out=%s", code, out)
	}

	out, code = run("muse", "--all", "--yes")
	if code != 0 {
		t.Fatalf("--all --yes code=%d out=%s home=%s", code, out, home)
	}

	// Check is green from two different directories.
	for _, dir := range []string{t.TempDir(), t.TempDir()} {
		oldWd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		out, code = run("muse", "--all", "--check")
		if err := os.Chdir(oldWd); err != nil {
			t.Fatal(err)
		}
		if code != 0 {
			t.Fatalf("--all --check from %s code=%d out=%s", dir, code, out)
		}
		for _, want := range []string{"shell: wired", "mcp: wired", "hooks: wired", "skill: wired"} {
			if !strings.Contains(out, want) {
				t.Fatalf("check from %s missing %q: %s", dir, want, out)
			}
		}
	}

	// The real muse executable with the echo provider starts the local
	// server and lists its tools.
	// The package harness isolates XDG_DATA_HOME to its own root; point it
	// at the throwaway home so muse's tracing lands where the test reads it.
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	execCmd := exec.CommandContext(ctx, museBin, "exec", "--provider", "echo", "--yolo", "hello")
	execCmd.Dir = t.TempDir()
	execCmd.Env = os.Environ()
	b, err := execCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("muse exec --provider echo: %v: %s", err, b)
	}
	if !strings.Contains(string(b), "echo: hello") {
		t.Fatalf("muse exec output missing echo reply: %s", b)
	}
	if n := museBashyToolCount(t, home); n <= 0 {
		t.Fatalf("muse listed %d tools from the local bashy server, want > 0; output=%s", n, b)
	}

	// Uninstall removes exactly what --all added and keeps the pre-wired shell.
	out, code = run("muse", "--all", "--uninstall")
	if code != 0 {
		t.Fatalf("--all --uninstall code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "shell: kept: was wired before --all") {
		t.Fatalf("uninstall did not keep the pre-wired shell: %s", out)
	}
	if _, err := os.Stat(filepath.Join(shimDir(), "bash")); err != nil {
		t.Fatalf("uninstall removed the pre-wired shell shims: %v", err)
	}
	if _, err := os.Stat(installAgentAllStatePath("muse", false)); !os.IsNotExist(err) {
		t.Fatalf("--all state file left behind: %v", err)
	}
	out, code = run("muse", "--all", "--check")
	if code == 0 || !strings.Contains(out, "shell: wired") ||
		!strings.Contains(out, "mcp: missing") || !strings.Contains(out, "skill: missing") {
		t.Fatalf("check after uninstall code=%d out=%s", code, out)
	}
}

var museToolCountRe = regexp.MustCompile(`server="bashy"[^
]*tool_count=(\d+)`)

// museBashyToolCount returns the tool count the real muse executable
// recorded for the local bashy server in its bootstrap tracing logs under
// the throwaway home, or 0 when no discovery was recorded.
func museBashyToolCount(t *testing.T, home string) int {
	t.Helper()
	root := filepath.Join(home, ".local", "share", "muse")
	count := 0
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".log") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, m := range museToolCountRe.FindAllSubmatch(data, -1) {
			if n, err := strconv.Atoi(string(m[1])); err == nil && n > count {
				count = n
			}
		}
		return nil
	})
	return count
}
