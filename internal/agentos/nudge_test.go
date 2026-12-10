// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/qiangli/bash/interp"
)

func newTestNudger(t *testing.T, agent bool) (*nudger, *bytes.Buffer) {
	t.Helper()
	isolateHintState(t)
	var buf bytes.Buffer
	m := &memory{hosts: map[string]hostRecord{}, fails: map[string]failMark{}, hinted: map[string]bool{}}
	return &nudger{agent: agent, mem: m, w: &buf}, &buf
}

func TestNudgeCdHintAgentMode(t *testing.T) {
	n, buf := newTestNudger(t, true)
	n.onAudit(interp.AuditEvent{IsBuiltin: true, Args: []string{"cd", "/tmp"}})
	line := strings.TrimSpace(buf.String())
	if line == "" {
		t.Fatal("expected a hint for cd")
	}
	var nl nudgeLine
	if err := json.Unmarshal([]byte(line), &nl); err != nil {
		t.Fatalf("hint not valid JSON: %v (%q)", err, line)
	}
	if nl.Schema != nudgeSchemaVersion || nl.Kind != "hint" || nl.Tool != "cd" {
		t.Errorf("unexpected hint shape: %+v", nl)
	}
	if !strings.Contains(nl.Suggest, "awd") {
		t.Errorf("cd hint should point at awd: %q", nl.Suggest)
	}
	if nl.Off == "" {
		t.Error("hint must include the off-switch")
	}
}

func TestNudgeRateLimitedOncePerSession(t *testing.T) {
	n, buf := newTestNudger(t, true)
	for range 5 {
		n.onAudit(interp.AuditEvent{IsBuiltin: true, Args: []string{"cd", "/x"}})
	}
	if got := strings.Count(buf.String(), "\n"); got != 1 {
		t.Errorf("cd nudged %d times, want exactly 1 (once per session)", got)
	}
}

func TestNudgeIgnoresNonWatchedAndExternals(t *testing.T) {
	n, buf := newTestNudger(t, true)
	n.onAudit(interp.AuditEvent{IsBuiltin: true, Args: []string{"echo", "hi"}}) // not watched
	n.onAudit(interp.AuditEvent{IsBuiltin: false, Args: []string{"cd"}})        // external, not a builtin
	n.onAudit(interp.AuditEvent{IsBuiltin: true, Args: []string{}})             // no args
	if buf.String() != "" {
		t.Errorf("expected no hints, got %q", buf.String())
	}
}

func TestNudgeHumanModeProse(t *testing.T) {
	n, buf := newTestNudger(t, false)
	n.onAudit(interp.AuditEvent{IsBuiltin: true, Args: []string{"pushd", "/d"}})
	out := buf.String()
	if !strings.Contains(out, "bashy hint") || !strings.Contains(out, "awd") {
		t.Errorf("human prose hint malformed: %q", out)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Error("human mode must not emit JSON")
	}
}

func TestRoutingHintAfterFailedExec(t *testing.T) {
	n, buf := newTestNudger(t, true)
	args := []string{"grep", "-r", "x", "."}
	status := interp.ExitStatus(0)
	handler := n.afterExec(func(context.Context, []string) error {
		if status == 0 {
			return nil
		}
		return status
	})
	if err := handler(context.Background(), args); err != nil || buf.Len() != 0 {
		t.Fatalf("successful grep: exit=%v hint=%q", err, buf.String())
	}
	status = 2
	if err := handler(context.Background(), args); err != status || !strings.Contains(buf.String(), "ast refs") {
		t.Fatalf("failed grep: exit=%v hint=%q", err, buf.String())
	}
}

func TestCommonOptionHintRequiresFailedForeignCommand(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		status int
		want   string
	}{
		{"successful skill script", []string{"my-skill", "--json"}, 0, ""},
		{"successful dry run", []string{"git", "clean", "--dry-run"}, 0, ""},
		{"failed JSON", []string{"my-skill", "--json"}, 2, "--json"},
		{"failed dry run", []string{"git", "clean", "--dry-run"}, 2, "bashy adapt --dry-run"},
		{"bashy commands", []string{"bashy", "commands", "--json"}, 2, ""},
		{"bare commands", []string{"commands", "--json"}, 2, ""},
		{"bare mcp", []string{"mcp", "tools", "--json"}, 2, ""},
		{"bashy mcp tools", []string{"/some/bin/bashy", "mcp", "tools", "--json"}, 2, ""},
		{"removed mutation hint", []string{"mkdir", "/opt/data"}, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, buf := newTestNudger(t, true)
			handler := n.afterExec(func(context.Context, []string) error {
				if tc.status != 0 {
					return interp.ExitStatus(tc.status)
				}
				return nil
			})
			_ = handler(context.Background(), tc.args)
			if tc.want == "" && buf.Len() != 0 || tc.want != "" && !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("hint=%q, want %q", buf.String(), tc.want)
			}
		})
	}
}

func TestNudgeCdOnceAcrossProcesses(t *testing.T) {
	if os.Getenv("BASHY_TEST_CD_HINT") == "1" {
		n := &nudger{mem: newMemory(), w: os.Stdout}
		n.onAudit(interp.AuditEvent{IsBuiltin: true, Args: []string{"cd", "."}})
		return
	}
	isolateHintState(t)
	for i, session := range []string{"first", "first", "second"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestNudgeCdOnceAcrossProcesses$")
		cmd.Env = append(os.Environ(), "BASHY_TEST_CD_HINT=1", "CLAUDE_CODE_SESSION_ID="+session)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "bashy hint") != (i != 1) {
			t.Fatalf("call %d: %v, %s", i, err, out)
		}
	}
}

func TestHintsEnabledControl(t *testing.T) {
	t.Setenv("BASHY_AGENTIC", "")
	// BASHY_AGENTIC master kill beats everything.
	t.Setenv("BASHY_AGENTIC", "0")
	t.Setenv("BASHY_HINTS", "on")
	if hintsEnabled() {
		t.Error("BASHY_AGENTIC=0 must disable hints even with BASHY_HINTS=on")
	}
	t.Setenv("BASHY_AGENTIC", "")
	for _, v := range []string{"0", "off", "false", "no"} {
		t.Setenv("BASHY_HINTS", v)
		if hintsEnabled() {
			t.Errorf("BASHY_HINTS=%q should disable hints", v)
		}
	}
	for _, v := range []string{"1", "on", "true", "yes"} {
		t.Setenv("BASHY_HINTS", v)
		if !hintsEnabled() {
			t.Errorf("BASHY_HINTS=%q should enable hints", v)
		}
	}
}
