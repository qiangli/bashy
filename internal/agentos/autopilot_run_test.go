package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/decision"
	"github.com/qiangli/yoke/pkg/policy/coord"
)

func runFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv(ask.DirEnv, t.TempDir())
	t.Setenv("BASHY_COORD_DIR", t.TempDir())
	t.Setenv(autopilotLevelEnv, "")
	t.Setenv("BASHY_ADVISOR", "0")
	return t.TempDir()
}
func stopRows(t *testing.T) []decision.Record {
	t.Helper()
	path, _ := decision.Path()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []decision.Record
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var row decision.Record
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		if row.Kind == decision.Stop {
			rows = append(rows, row)
		}
	}
	return rows
}
func assertRunOutcome(t *testing.T, cause string) decision.Record {
	t.Helper()
	rows := stopRows(t)
	if len(rows) != 1 || rows[0].Choice != cause {
		t.Fatalf("stop rows: %+v", rows)
	}
	row := rows[0]
	dir, err := autopilotRunDir(row.Scope.Run)
	if err != nil {
		t.Fatal(err)
	}
	brief, briefErr := os.ReadFile(filepath.Join(dir, "brief.md"))
	if cause == "done" {
		if !os.IsNotExist(briefErr) {
			t.Fatalf("clean run has a brief: %v", briefErr)
		}
	} else if briefErr != nil || !strings.Contains(string(brief), "Cause: "+cause) || !strings.Contains(string(brief), "Resume command") {
		t.Fatalf("brief %q: %v", brief, briefErr)
	}
	approvals, err := ask.ListApprovals()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range approvals {
		if r.Approval.Source == "autopilot" {
			n++
			if r.Approval.Session != row.Scope.Session || r.ID != row.Links.ApprovalID {
				t.Fatal("approval not linked to stop")
			}
		}
	}
	want := 1
	if cause == "done" {
		want = 0
	}
	if n != want {
		t.Fatalf("autopilot approvals=%d want %d", n, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "active")); !os.IsNotExist(err) {
		t.Fatal("run still active")
	}
	claims, err := coord.List(coord.DefaultDir())
	if err != nil || len(claims) != 0 {
		t.Fatalf("claims not released: %v %v", claims, err)
	}
	return row
}
func TestAutopilotRunOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, step, check, cause string
		budget                   string
	}{
		{"done", "echo step >> steps", "test -s steps", "done", "5s"},
		{"max steps", "echo step >> steps", "false", "done-check", "5s"},
		{"step yield", "unknown-autopilot-operation; echo bad > later", "true", "envelope", "5s"},
		{"check yield", "true", "unknown-autopilot-check; echo bad > later", "envelope", "5s"},
		{"wall time", "while :; do :; done", "echo bad > later", "budget", "30ms"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := runFixture(t)
			var out bytes.Buffer
			code, err := autopilotCommand([]string{"run", "--level", "auto", "--tree", tree, "--until", tc.check, "--max-steps", "2", "--time", tc.budget, "--", "bashy", "-c", tc.step}, nil, &out, &out)
			if code != 0 || err != nil {
				t.Fatalf("code=%d err=%v output=%s", code, err, &out)
			}
			row := assertRunOutcome(t, tc.cause)
			if _, err := os.Stat(filepath.Join(tree, "later")); !os.IsNotExist(err) {
				t.Fatal("side effect after stop")
			}
			if tc.cause == "envelope" {
				pending, _ := ask.PendingForSession(row.Scope.Session)
				var summary string
				for _, r := range pending {
					if r.Approval.Source == "autopilot" {
						summary = r.Prompt
					}
				}
				if !strings.Contains(summary, "unknown-autopilot") {
					t.Fatalf("pending operation absent: %s", summary)
				}
			}
			path, _ := decision.Path()
			b, _ := os.ReadFile(path)
			for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
				var r decision.Record
				json.Unmarshal(line, &r)
				if r.Scope.Session != row.Scope.Session {
					t.Fatalf("session changed: %s -> %s", row.Scope.Session, r.Scope.Session)
				}
			}
			if tc.name == "max steps" {
				b, _ := os.ReadFile(filepath.Join(tree, "steps"))
				if string(b) != "step\nstep\n" {
					t.Fatalf("step count %q", b)
				}
			}
		})
	}
}
func TestAutopilotStopRequest(t *testing.T) {
	tree := runFixture(t)
	finished := make(chan error, 1)
	go func() {
		_, err := autopilotRun(context.Background(), []string{"--level", "auto", "--tree", tree, "--until", "echo bad > later", "--time", "5s", "--", "bashy", "-c", "echo ready > ready; while :; do :; done"}, nil, io.Discard, io.Discard)
		finished <- err
	}()
	deadline := time.Now().Add(4 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(tree, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	dirs, err := os.ReadDir(filepath.Join(os.Getenv("BASHY_HOME"), "autopilot"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("runs %v %v", dirs, err)
	}
	code, err := autopilotStop([]string{dirs[0].Name()}, io.Discard)
	if code != 0 || err != nil {
		t.Fatal(code, err)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stop ignored")
	}
	assertRunOutcome(t, "requested")
	if _, err := os.Stat(filepath.Join(tree, "later")); !os.IsNotExist(err) {
		t.Fatal("check ran after stop")
	}
}
func TestAutopilotRunRejectsWideningAndInvalidBudgets(t *testing.T) {
	tree := runFixture(t)
	parent, err := newAutopilotSession("observe", "read", tree)
	if err != nil {
		t.Fatal(err)
	}
	code, err := autopilotCommand([]string{"run", "--level", "auto", "--until", "true", "--", "true"}, nil, io.Discard, io.Discard, parent)
	if code != 126 || err == nil {
		t.Fatalf("widening accepted: %d %v", code, err)
	}
	for _, args := range [][]string{{"--max-steps", "0"}, {"--time", "0s"}} {
		args = append([]string{"run", "--level", "auto", "--until", "true"}, args...)
		args = append(args, "--", "true")
		code, err := autopilotCommand(args, nil, io.Discard, io.Discard)
		if code != 2 || err == nil {
			t.Fatalf("budget accepted: %d %v", code, err)
		}
	}
	if code, _ := autopilotStop([]string{"../escape"}, io.Discard); code != 2 {
		t.Fatal("invalid run id accepted")
	}
}

func TestAutopilotRunBadCheckCannotComplete(t *testing.T) {
	tree := runFixture(t)
	code, err := autopilotRun(context.Background(), []string{"--level", "auto", "--tree", tree, "--until", "if", "--max-steps", "1", "--", "true"}, nil, io.Discard, io.Discard)
	if code != 0 || err != nil {
		t.Fatal(code, err)
	}
	assertRunOutcome(t, "done-check")
}

func TestAutopilotRunJoinsBackgroundWork(t *testing.T) {
	tree := runFixture(t)
	code, err := autopilotRun(context.Background(), []string{"--level", "auto", "--tree", tree, "--until", "true", "--", "bashy", "-c", "sleep 1 & wait"}, nil, io.Discard, io.Discard)
	if code != 0 || err != nil {
		t.Fatal(code, err)
	}
	assertRunOutcome(t, "done")
}
