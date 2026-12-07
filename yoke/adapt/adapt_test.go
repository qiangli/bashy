package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/adapt"
)

func TestStandaloneHelpAndDeps(t *testing.T) {
	cmd := adapt.NewCmd(adapt.PrepareJSONLens)
	adapter.DisableCompletion(cmd)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--help"})
	if code := adapt.ExitCode(cmd.Execute()); code != 0 || out.Len() == 0 {
		t.Fatalf("adapt --help code=%d out=%q", code, out.String())
	}
	adapter.AssertStandaloneDeps(t, "adapt")
}

// Todo 348b21cf: adapt's dead-end errors ("no adapter matches command",
// "adapter X does not support --json") named no next step, so agents sent
// here by the hint had nowhere to go. Both must name the follow-up command.
func TestAdaptDeadEndsNameNextStep(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"--json", "--", "zzz-no-adapter-44"}, &out, &errBuf)
	if code != 125 {
		t.Fatalf("uncovered command exit = %d, want 125 (stderr %q)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "no adapter matches command") {
		t.Fatalf("uncovered command stderr = %q, want the no-adapter error", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bashy adapter list") {
		t.Errorf("uncovered command stderr = %q, want the next step (bashy adapter list)", errBuf.String())
	}

	// The seeded git-status adapter declares no --json mapping.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"--json", "--", "git", "status"}, &out, &errBuf)
	if code != 125 {
		t.Fatalf("unsupported option exit = %d, want 125 (stderr %q)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "does not support --json") {
		t.Fatalf("unsupported option stderr = %q, want the unsupported-option error", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bashy adapter show") {
		t.Errorf("unsupported option stderr = %q, want the next step (bashy adapter show)", errBuf.String())
	}
}
