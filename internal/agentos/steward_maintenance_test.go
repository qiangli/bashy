// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ask"
)

func TestStewardMaintenanceLevels(t *testing.T) {
	for _, level := range []string{"", "approve", "auto", "capped"} {
		t.Run(level, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("BASHY_HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("BASHY_WAKEUP_DAYS", "1")
			t.Setenv(autopilotLevelEnv, level)
			t.Setenv(autopilotCapEnv, "read,write,persist,exec")
			if level == "capped" {
				t.Setenv(autopilotLevelEnv, "auto")
				t.Setenv(autopilotCapEnv, "read")
			}
			t.Setenv(autopilotTreeEnv, home)
			t.Setenv("BASHY_AUTOPILOT_CONFIRM", "")
			t.Setenv(stewardCheckEnv, "1")
			oldCheck, oldInstall, oldNeed, oldResolve := maintenanceCheck, maintenanceInstall, maintenanceNeed, maintenanceResolve
			oldLook := installAgentLookPath
			t.Cleanup(func() {
				maintenanceCheck, maintenanceInstall, maintenanceNeed, maintenanceResolve = oldCheck, oldInstall, oldNeed, oldResolve
				installAgentLookPath = oldLook
			})
			installAgentLookPath = func(name string) (string, error) { return name, nil }
			requests := map[string]ask.NeedSpec{}
			maintenanceNeed = func(spec ask.NeedSpec) (ask.Request, error) {
				if _, exists := requests[spec.Key]; exists {
					t.Fatalf("duplicate need %s", spec.Key)
				}
				requests[spec.Key] = spec
				return ask.Request{ID: spec.Key}, nil
			}
			answer := false
			maintenanceResolve = func(source, token, session string, args []string) (ask.Decision, bool) {
				if source != ask.SourceNeeds || token != ask.PlanToken([]string{"steward:wakeup:opencode"}) ||
					strings.Join(args, " ") != "needs decision Connect opencode to Bashy?" {
					t.Fatalf("unexpected approval lookup: %q %q %q %q", source, token, session, args)
				}
				return ask.Decision{ApprovalID: "steward:wakeup:opencode", Verdict: ask.VerdictAllow, OptionID: "yes"}, answer
			}
			installed, surveys, installs := false, 0, 0
			maintenanceCheck = func(_ context.Context, name string, args ...string) ([]byte, error) {
				switch name {
				case "wakeup":
					surveys++
					if err := writeFileAtomic(wakeupStatePath(), []byte(`{"at":"2099-01-01T00:00:00Z"}`)); err != nil {
						return nil, err
					}
					status := "info"
					if installed {
						status = "todo"
					}
					return fmt.Appendf(nil, `{"schema":"bashy-wakeup-v1","rows":[{"group":"tools","item":"opencode","status":%q}]}`, status), nil
				case "self-heal":
					return []byte(`{"schema":"bashy-self-heal-v1","rows":[]}`), nil
				case "outpost-check":
					return []byte(`{"schema":"bashy-outpost-check-v1","rows":[{"item":"pairing","status":"add","next":"touch forbidden"}]}`), nil
				}
				t.Fatalf("unexpected check: %s %q", name, args)
				return nil, nil
			}
			maintenanceInstall = func(_ context.Context, name string) int {
				installs++
				if name != "opencode" {
					t.Fatalf("unexpected tool %q", name)
				}
				return dispatchInstallAgentAll(name, "/bin/sh", "", "", false, false, false, false, true,
					allInstallSelection{missingOnly: true})
			}

			var out bytes.Buffer
			tick := func(duty string) {
				t.Helper()
				if err := maintainStewardHome(t.Context(), home, &out, duty); err != nil {
					t.Fatal(err)
				}
			}
			tick("wakeup")
			installed = true
			if err := os.Remove(wakeupStatePath()); err != nil {
				t.Fatal(err)
			}
			tick("wakeup")
			if strings.Count(out.String(), "Connect opencode") != 1 {
				t.Fatal(out.String())
			}
			if level != "auto" && installs != 0 {
				t.Fatal("installed without authority")
			}
			tick("health")
			out.Reset()
			answer = true
			tick("wakeup")
			tick("health")
			tick("wakeup")
			if out.Len() != 0 || surveys != 2 {
				t.Fatalf("repeat tick: output %q, %d surveys", out.String(), surveys)
			}
			wantInstalls, wantNeeds := 0, 0
			switch level {
			case "approve":
				wantInstalls, wantNeeds = 1, 2
			case "auto":
				wantInstalls, wantNeeds = 1, 1
			case "capped":
				wantNeeds = 2
			}
			if installs != wantInstalls || len(requests) != wantNeeds {
				t.Fatalf("installs %d, requests %+v", installs, requests)
			}
			_, connected := agentPartStatuses("opencode", "/bin/sh", false)
			if connected != (wantInstalls == 1) {
				t.Fatalf("connected = %v", connected)
			}
			if wantInstalls == 1 && dispatchInstallAgentAll("opencode", "/bin/sh", "", "", false, false, true, false, true) != 0 {
				t.Fatal("undo failed")
			}
		})
	}
}

func TestStewardMaintenanceCodexSkipsLoginShell(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("BASHY_SHIM_DIR", filepath.Join(home, "shims"))
	t.Setenv(stewardCheckEnv, "1")
	if code := dispatchInstallAgentAll("codex", "/bin/sh", "", "", false, false, false, false, true,
		allInstallSelection{skipShell: true, missingOnly: true}); code != 0 {
		t.Fatalf("Codex install exited %d", code)
	}
	parts, _ := agentPartStatuses("codex", "/bin/sh", false)
	if parts["shell"] != partStatusMissing || parts["mcp"] != partStatusWired ||
		parts["hooks"] != partStatusWired || parts["skill"] != partStatusWired {
		t.Fatalf("Codex parts: %+v", parts)
	}
	if _, err := os.Stat(shimDir()); !os.IsNotExist(err) {
		t.Fatalf("login shell shim was touched: %v", err)
	}
}
