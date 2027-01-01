package agentos

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

// With no worker named, the shipped catalog must never offer a retired agent:
// the launcher refuses it, and the first wish on a new computer would fail.
func TestPreferredShapingAgentSkipsRetired(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ycode"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	got := preferredShapingAgent()
	if got == "" {
		t.Fatal("no worker found although a tool is installed")
	}
	agents, _ := fleet.New().Agents()
	usable, retired := false, 0
	for _, a := range agents {
		if a.Retired != nil {
			retired++
		}
		if a.MatrixKey() == got && a.Retired == nil {
			usable = true
		}
	}
	if retired == 0 {
		t.Fatal("the shipped catalog holds no retired agent: this test proves nothing")
	}
	if !usable {
		t.Fatalf("preferred worker %q is retired", got)
	}
}
