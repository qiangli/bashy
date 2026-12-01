package agentos

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/policy/advice"
	"github.com/qiangli/yoke/pkg/policy/audit"
)

func levelFixture(t *testing.T, level, cap string) *autopilotSession {
	t.Helper()
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv(ask.DirEnv, t.TempDir())
	t.Setenv("BASHY_SESSION_CLAIM", "autopilot-fixture")
	s, err := newAutopilotSession(level, cap, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func fakeLevelScript(t *testing.T, s *autopilotSession, script string) ([]string, error) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	fake := func(_ context.Context, args []string) error {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	r, err := interp.New(interp.Dir(s.tree), interp.StdIO(nil, &bytes.Buffer{}, &bytes.Buffer{}), interp.OpenHandler(s.openHandler()), interp.ExecHandlers(s.middleware, auditHandler(nil, audit.Actor{}, ""), confirmHandler(), func(interp.ExecHandlerFunc) interp.ExecHandlerFunc { return fake }))
	if err != nil {
		t.Fatal(err)
	}
	p, err := syntax.NewParser().Parse(strings.NewReader(script), "level-test")
	if err != nil {
		t.Fatal(err)
	}
	err = r.Run(context.Background(), p)
	return calls, err
}
func TestAutopilotLevelTable(t *testing.T) {
	for _, level := range []string{"observe", "approve", "auto"} {
		t.Run(level, func(t *testing.T) {
			cap := "read,write"
			if level == "approve" {
				cap += ",destroy"
			}
			s := levelFixture(t, level, cap)
			calls, _ := fakeLevelScript(t, s, "cat fixture; touch fixture; rm fixture; touch later")
			want := 1
			if level != "observe" {
				want = 2
			}
			if len(calls) != want {
				t.Fatalf("calls %v", calls)
			}
			pending, err := ask.PendingApprovals()
			if err != nil || len(pending) != 1 {
				t.Fatalf("pending %v, %v", pending, err)
			}
			if !s.confirm.yielded {
				t.Fatal("did not yield")
			}
		})
	}
}
func TestAutopilotAbnormalCommands(t *testing.T) {
	for _, script := range []string{"rm fixture", "eval 'rm fixture'", "command rm fixture", "env MODE=fixture rm fixture", "/bin/rm fixture", "rm fixture & wait", "rm fixture | cat"} {
		t.Run(script, func(t *testing.T) {
			s := levelFixture(t, "auto", "read,write,exec")
			calls, _ := fakeLevelScript(t, s, script)
			for _, call := range calls {
				if strings.Contains(call, "rm") {
					t.Fatalf("ran %s", call)
				}
			}
			pending, err := ask.PendingApprovals()
			if err != nil || len(pending) != 1 {
				t.Fatalf("pending %v, %v", pending, err)
			}
		})
	}
}
func TestAutopilotUnknownVouchFailsClosed(t *testing.T) {
	s := levelFixture(t, "auto", "read,write")
	ctx := s.context(advice.WithVouch(context.Background(), []string{"pure"}))
	ran := false
	h := auditHandler(nil, audit.Actor{}, "")(func(context.Context, []string) error { ran = true; return nil })
	err := h(ctx, []string{"fixture-unknown"})
	status, _ := exitStatusOf(err)
	if ran || status != 6 {
		t.Fatalf("ran %v status %d", ran, status)
	}
}
func TestAutopilotRedirections(t *testing.T) {
	for _, level := range []string{"observe", "approve", "auto"} {
		t.Run(level, func(t *testing.T) {
			s := levelFixture(t, level, "read,write")
			target := filepath.Join(s.tree, "output")
			_, err := fakeLevelScript(t, s, "echo payload > output")
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(target)
			if level == "observe" {
				if !os.IsNotExist(err) {
					t.Fatal("observe wrote")
				}
			} else if err != nil || string(b) != "payload\n" {
				t.Fatalf("output %q %v", b, err)
			}
			outside := filepath.Join(t.TempDir(), "escape")
			fakeLevelScript(t, s, "echo payload > "+shQuote(outside))
			if _, err = os.Stat(outside); !os.IsNotExist(err) {
				t.Fatal("outside write ran")
			}
		})
	}
}
func TestAutopilotOverrideOnce(t *testing.T) {
	s := levelFixture(t, "auto", "read")
	args := []string{"touch", "fixture"}
	run, err := s.gate(context.Background(), args, []string{"write"}, true)
	if run || err == nil {
		t.Fatal("did not yield")
	}
	decideConfirm(t, confirmToken(args), "allow")
	s.confirm.yielded = false
	s.confirm.answers[confirmToken(args)] = true
	ctx := s.receipt(context.Background(), args, []string{"write"})
	run, err = s.gate(ctx, args, []string{"write"}, true)
	if !run || err != nil {
		t.Fatalf("resume %v %v", run, err)
	}
	run, err = s.gate(ctx, args, []string{"write"}, true)
	if run || err == nil {
		t.Fatal("grant reused")
	}
	rows := localDecisionRows(t)
	found := false
	for _, row := range rows {
		if row.Choice == "override" && row.Kind == "guard" {
			found = true
			if row.Links.ApprovalID == "" {
				t.Fatal("unlinked override")
			}
		}
	}
	if !found {
		t.Fatal("no override row")
	}
}
func TestAutopilotValidation(t *testing.T) {
	for _, level := range []string{"auto", "approve"} {
		t.Run(level, func(t *testing.T) {
			_, err := newAutopilotSession(level, "read,destroy", t.TempDir())
			if (err != nil) != (level == "auto") {
				t.Fatalf("error %v", err)
			}
		})
	}
	t.Setenv(autopilotLevelEnv, "observe")
	t.Setenv(autopilotTreeEnv, t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	code, _ := autopilotCommand([]string{"level", "auto", "--", "true"}, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if code != 126 {
		t.Fatalf("widen %d", code)
	}
	_, err := interp.New(wireExec(nil, true, os.Environ(), nil, &bytes.Buffer{}, &bytes.Buffer{}, false)...)
	if err == nil {
		t.Fatal("posix accepted level")
	}
}

func TestAutopilotCommandSurface(t *testing.T) {
	t.Setenv(autopilotLevelEnv, "")
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv(ask.DirEnv, t.TempDir())
	t.Setenv("BASHY_SESSION_CLAIM", "command-fixture")
	t.Setenv("BASHY_HINTS", "off")
	t.Setenv("BASHY_ADVISOR", "off")
	for _, tc := range []struct {
		script string
		want   int
		out    string
	}{
		{"bashy autopilot level", 0, "auto\n"},
		{"bashy autopilot level observe -- bashy -c 'bashy autopilot level'", 0, "observe\n"},
		{"bashy autopilot level observe -- bashy -c 'bashy autopilot level auto -- true'", 126, ""},
		{"fixture-unknown; echo continued", 6, "continued\n"},
	} {
		t.Run(tc.script, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code, err := autopilotCommand([]string{"level", "auto", "--", "bashy", "-c", tc.script}, nil, &out, &errOut)
			if code != tc.want || out.String() != tc.out {
				t.Fatalf("code %d err %v out %q stderr %s", code, err, out.String(), errOut.String())
			}
		})
	}
}

func TestAutopilotSymlinkEscape(t *testing.T) {
	s := levelFixture(t, "auto", "read,write")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(s.tree, "link")); err != nil {
		t.Fatal(err)
	}
	fakeLevelScript(t, s, "echo payload > link/output")
	if _, err := os.Stat(filepath.Join(outside, "output")); !os.IsNotExist(err) {
		t.Fatal("symlink escaped tree")
	}
}
func TestAutopilotInvalidEnvelope(t *testing.T) {
	for _, level := range []string{"invalid", "off", ""} {
		if _, err := newAutopilotSession(level, "read", t.TempDir()); err == nil {
			t.Fatalf("accepted %q", level)
		}
	}
	for _, atom := range []string{"destroy", "spend", "cred", "priv", "invented"} {
		if _, err := newAutopilotSession("auto", "read,"+atom, t.TempDir()); err == nil {
			t.Fatalf("accepted %q", atom)
		}
	}
}

func TestAutopilotNoBareBuiltin(t *testing.T) {
	for _, agent := range []bool{false, true} {
		if strings.Contains(PreambleFor(agent), "autopilot()") {
			t.Fatal("MVP installed a bare builtin")
		}
	}
	_, _, verbs := commandsCatalog()
	found := false
	for _, verb := range verbs {
		if verb == "autopilot" {
			found = true
		}
	}
	if !found {
		t.Fatal("front-door absent from catalog")
	}
}

func TestAutopilotNestedResume(t *testing.T) {
	parent := levelFixture(t, "approve", "read")
	var out, errOut bytes.Buffer
	target := filepath.Join(parent.tree, "marker")
	script := "bashy autopilot level approve read -- touch " + shQuote(target)
	args := []string{"level", "approve", "read", "--", "bashy", "-c", script}
	code, _ := autopilotCommand(args, nil, &out, &errOut, parent)
	if code != 6 {
		t.Fatalf("initial %d: %s", code, errOut.String())
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("write before approval")
	}
	tok := confirmToken([]string{"touch", target})
	decideConfirm(t, tok, "allow")
	resumed := []string{"level", "approve", "read", "--confirm=" + tok + ":yes", "--", "bashy", "-c", script}
	code, err := autopilotCommand(resumed, nil, &out, &errOut, parent)
	if code != 0 || err != nil {
		t.Fatalf("resume %d %v: %s", code, err, errOut.String())
	}
	if _, err = os.Stat(target); err != nil {
		t.Fatal(err)
	}
	code, _ = autopilotCommand(resumed, nil, &out, &errOut, parent)
	if code != 6 {
		t.Fatalf("grant reused: %d", code)
	}
}

func TestAutopilotRefusalDecision(t *testing.T) {
	t.Setenv(autopilotLevelEnv, "")
	t.Setenv("BASHY_HOME", t.TempDir())
	code, _ := autopilotCommand([]string{"level", "auto", "destroy", "--", "true"}, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if code != 2 {
		t.Fatalf("status %d", code)
	}
	rows := localDecisionRows(t)
	if len(rows) != 1 || rows[0].Kind != "level" || rows[0].Choice != "refuse" {
		t.Fatalf("rows %+v", rows)
	}
}
