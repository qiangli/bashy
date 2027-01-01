package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/userprefs"
	"github.com/qiangli/yoke/pkg/weave"
)

func TestSessionStartRestoresSeatRules(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	dir, err := weave.SprintStoreDir()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dir, os.Getenv("HOME")) && os.Getenv("BASHY_SPRINT_DIR") == "" && os.Getenv("BASHY_HOME") == "" {
		t.Fatalf("board is not isolated: %s", dir)
	}
	board := func(text string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "queue.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hook := func(args []string, input string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if rc := dispatchInboxHookTo(append([]string{"--as", inboxTestReader}, args...), strings.NewReader(input), &stdout, &stderr); rc != 0 {
			t.Fatalf("exit=%d stderr=%q", rc, stderr.String())
		}
		if stdout.Len() == 0 {
			return ""
		}
		var env struct {
			HookSpecificOutput struct {
				AdditionalContext string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("not one JSON envelope: %v %q", err, stdout.String())
		}
		return env.HookSpecificOutput.AdditionalContext
	}
	card := `{"next_id":8,"stories":[{"id":7,"title":"Ship it","column":"doing","lease":{"holder":"` + inboxTestReader + `","at":"2026-12-27T12:00:00Z"},"directives":[{"id":"d1","text":"Never push to main yourself.","by":"operator"},{"id":"d2","text":"Ask before spending money.","by":"operator"}]}]}`

	board(card)
	for _, source := range []string{"compact", "clear", "resume"} {
		for _, args := range [][]string{nil, {"--for", "SessionStart"}} {
			got := hook(args, `{"hook_event_name":"SessionStart","source":"`+source+`","session_id":"s1"}`)
			for _, want := range []string{"manager of sprint #7", "Never push to main yourself.", "Ask before spending money."} {
				if !strings.Contains(got, want) {
					t.Errorf("%s %v misses %q: %q", source, args, want, got)
				}
			}
		}
	}
	for _, input := range []string{
		`{"hook_event_name":"SessionStart","source":"startup"}`,
		`{"hook_event_name":"SessionStart"}`,
	} {
		got := hook(nil, input)
		for _, forbidden := range []string{"manager of sprint", "Your seat", "WARNING", "bashy sprint board"} {
			if strings.Contains(got, forbidden) {
				t.Errorf("%s must not add seat rules (%q): %q", input, forbidden, got)
			}
		}
		if strings.Contains(got, "manager of sprint") || strings.Contains(got, "Never push") || strings.Contains(got, "Ask before spending") {
			t.Errorf("%s unexpectedly restored seat rules: %q", input, got)
		}
	}
	if got := hook(nil, `{"hook_event_name":"UserPromptSubmit","source":"compact"}`); got != "" {
		t.Errorf("UserPromptSubmit must stay silent: %q", got)
	}
	board(strings.Replace(card, inboxTestReader, "someone-else", 1))
	if got := hook(nil, `{"hook_event_name":"SessionStart","source":"compact"}`); strings.Contains(got, "manager of sprint") || strings.Contains(got, "Your seat") || strings.Contains(got, "Never push") {
		t.Errorf("no seat must not add seat rules: %q", got)
	}
	board(`{broken`)
	if got := hook(nil, `{"hook_event_name":"SessionStart","source":"compact"}`); !strings.Contains(got, "WARNING") || !strings.Contains(got, "bashy sprint board") {
		t.Errorf("an unreadable board must be said aloud: %q", got)
	}
}

func TestSessionStartIncludesUserPrefs(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	for _, k := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "WEAVE_AGENT", "BASHY_INSTANCE", "BASHY_PRINCIPAL", EnvGatewayCap, EnvGatewayCaller} {
		t.Setenv(k, "")
	}
	prevDetect := principal.DetectAgentTool
	principal.DetectAgentTool = func() (string, bool) { return "", false }
	t.Cleanup(func() { principal.DetectAgentTool = prevDetect })

	t.Setenv(userprefs.DirEnv, t.TempDir())
	t.Setenv("TZ", "UTC")
	owner, err := userprefs.HostPerson()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := userprefs.Set(userprefs.SetOptions{Name: "reports", Value: "as a table", CallerHuman: owner}); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--as", inboxTestReader}, strings.NewReader(`{"hook_event_name":"SessionStart","source":"startup"}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("exit=%d stderr=%q", rc, stderr.String())
	}
	var env struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("invalid hook envelope: %v (%q)", err, stdout.String())
	}
	got := env.HookSpecificOutput.AdditionalContext
	for _, want := range []string{"language=", "time_zone=UTC (assumed)", "quiet_time=", "working_hours=", "reports"} {
		if !strings.Contains(got, want) {
			t.Errorf("SessionStart missing %q: %q", want, got)
		}
	}
}
