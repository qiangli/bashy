package agentos

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/cligw"
)

func TestFixCommandSurface(t *testing.T) {
	cmd := cobraVerb("fix")
	if cmd == nil {
		t.Fatal("bashy fix is missing from the command catalog")
	}
	for _, flag := range []string{"file", "session"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Errorf("fix lacks --%s", flag)
		}
	}
}

func TestFixBindingProbeOrder(t *testing.T) {
	const own = "codex:test"
	for _, tc := range []struct {
		name, answers string
		probes        []string
	}{
		{"own", own, []string{own}},
		{"fallback", "third", []string{own, "second", "third"}},
		{"none", "", []string{own, "second", "third"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var probes []string
			got, err := chooseFixer(context.Background(), own, func(_ context.Context, name string) bool {
				probes = append(probes, name)
				return name == tc.answers
			}, func(context.Context) []cligw.Agent {
				return []cligw.Agent{{Name: "alias", Tool: "codex", Model: "test"}, {Name: "second"}, {Name: "third"}}
			})
			if got != tc.answers || !reflect.DeepEqual(probes, tc.probes) {
				t.Fatalf("got %q, probes %v, error %v", got, probes, err)
			}
			if tc.answers == "" {
				if err == nil || !strings.Contains(err.Error(), "login --device-auth") {
					t.Fatalf("missing actionable failure: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFixFileDelegatesRedactedEvidence(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake delegate")
	}
	dir := t.TempDir()
	self := filepath.Join(dir, "bashy")
	if err := os.WriteFile(self, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", self)
	t.Setenv("BASHY_FIX", "off")
	path := filepath.Join(dir, "alarm evidence.txt")
	const token = "fixture-value-for-redaction"
	if err := os.WriteFile(path, []byte("critical disk free 0 bytes\nBearer "+token), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := fixCommand(func(context.Context, string) bool { return true }, func(context.Context) []cligw.Agent { return []cligw.Agent{{Name: "fixture-fixer"}} })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--file", path})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"delegate\nfixture-fixer\n--no-yolo\n", "disk free 0 bytes", "Verify", "approval chain", "bashy resources pressure evaluate", "bashy agent verify", "plain words"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("expected %q in %s", want, &out)
		}
	}
	if strings.Contains(out.String(), token) {
		t.Fatal("delegate received raw credential")
	}
}

func TestFixStreamUsesFailedBinding(t *testing.T) {
	// A full disk can prevent recording the session. The stream carries the
	// same binding and report so the first probe is still the failed tool.
	var probed string
	cmd := fixCommand(func(_ context.Context, name string) bool { probed = name; return false }, func(context.Context) []cligw.Agent { return nil })
	cmd.SetArgs([]string{"--file", "-"})
	cmd.SetIn(strings.NewReader(`{"binding":"codex:fixture","report":"disk free 0 bytes"}`))
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err == nil || probed != "codex:fixture" {
		t.Fatalf("binding %q, error %v", probed, err)
	}
}

// A test-name-prefixed t.TempDir can exceed the Unix sun_path limit for
// BASHY_HOME/ctl sockets on macOS. Use the suite's short private root.
func chatTestHome(t *testing.T) string {
	t.Helper()
	home, err := os.MkdirTemp(os.Getenv("BASHY_TEST_ISOLATION_ROOT"), "chat-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	return home
}

func TestChatLauncherPreservesVendorStatus(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake vendor")
	}
	dir := t.TempDir()
	t.Setenv("BASHY_HOME", chatTestHome(t))
	for _, key := range []string{"HOME", "USERPROFILE", "BASHY_ROOM_DIR", "BASHY_MB_DIR", "BASHY_SHIM_DIR", "BASHY_FLEET_DIR"} {
		t.Setenv(key, t.TempDir())
	}
	t.Setenv("BASHY_FIX", "off")
	t.Setenv("BASHY_CHAT_INBOX", "off")
	t.Setenv("BASHY_FORCE_AGENT_SHELL", "0")
	bin := filepath.Join(dir, "vendor")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 37\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_TOOL_BINARY_CODEX", bin)
	t.Setenv("BASHY_SELF", bin)
	var out bytes.Buffer
	if code := runChatCmd([]string{"-i", "--agent", "codex", "--cwd", dir}, &out, &out); code != 37 {
		t.Fatalf("launcher exit=%d, want 37: %s", code, &out)
	}
}
