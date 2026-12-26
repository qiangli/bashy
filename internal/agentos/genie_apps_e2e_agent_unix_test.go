// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build !windows

package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
)

// A harness above this process, the detached case: a stand-in process named
// after a CLI tool of the catalog, with no terminal. The product must name it,
// as it names the harness above an agent's own test run.
func TestAgentAboveNamesHarnessAbove(t *testing.T) {
	tool := standInHarnessTool(t)
	standIn := filepath.Join(t.TempDir(), strings.ToLower(tool))
	data, err := os.ReadFile("/bin/sleep")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(standIn, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(standIn, "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	withAgentAboveWalk(t, func(pid int) (int, bool) {
		if pid == os.Getpid() {
			return cmd.Process.Pid, true
		}
		return 0, false
	})
	reason := agentAbove()
	if want := "detached " + tool + " session"; reason == "" || !strings.Contains(reason, want) {
		t.Fatalf("a harness above was not named %q: %q", want, reason)
	}
	if _, recorded := bus.CurrentSpeaker(); recorded {
		t.Fatal("the probe left a speaker recorded in the test process")
	}
}

// standInHarnessTool picks a CLI tool of the fleet catalog to name the
// stand-in process after: the first one whose name is a file name.
func standInHarnessTool(t *testing.T) string {
	t.Helper()
	tools, err := fleet.New().Tools(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		name := strings.ToLower(tool.Name)
		if tool.Kind != fleet.ToolKindCLI || name == "bashy" || strings.ContainsAny(name, `/\:`) {
			continue
		}
		return tool.Name
	}
	t.Fatal("the fleet catalog lists no CLI tool to stand in for a harness")
	return ""
}
