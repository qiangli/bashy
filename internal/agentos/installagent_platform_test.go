// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallAgentAllShellPlatform(t *testing.T) {
	for _, tc := range []struct {
		goos       string
		wantShim   bool
		wantStatus string
	}{
		{"windows", false, partStatusNotSupported},
		{"linux", true, partStatusWired},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			const name = "muse"
			oldGOOS := installAgentGOOS
			t.Cleanup(func() { installAgentGOOS = oldGOOS })
			installAgentGOOS = tc.goos
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
			t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
			t.Setenv("BASHY_SHIM_DIR", filepath.Join(home, "shims"))
			t.Setenv("BASHY_PREFS", "")
			// Check shim presence without executing a POSIX file on the test host.
			t.Setenv(stewardCheckEnv, "1")
			shell, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("BASHY_SELF", shell)

			run := func(args ...string) string {
				t.Helper()
				return captureStdout(t, func() {
					if code := dispatchInstallAgent(args); code != 0 {
						t.Fatalf("install-agent %v exited %d", args, code)
					}
				})
			}
			run(name, "--all", "--yes")
			shim := filepath.Join(shimDir(), "bash")
			_, err = os.Stat(shim)
			if tc.wantShim && err != nil || !tc.wantShim && !os.IsNotExist(err) {
				t.Fatalf("stat shim after install: %v (want present: %v)", err, tc.wantShim)
			}
			if out := run(name, "--all", "--check"); !strings.Contains(out, "shell: "+tc.wantStatus) {
				t.Fatalf("check lacks shell status %q:\n%s", tc.wantStatus, out)
			}
			var status installAgentEnvelope
			if err := json.Unmarshal([]byte(run("--json")), &status); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, row := range status.Agents {
				if row.Name == name {
					found = true
					if row.Parts["shell"] != tc.wantStatus || row.Error != "" || row.Wired != tc.wantShim {
						t.Errorf("unexpected status row: %+v", row)
					}
				}
			}
			if !found {
				t.Fatal("status missing agent row")
			}
			if !tc.wantShim {
				// Model shell wiring and an ownership record left by an earlier install.
				if err := os.MkdirAll(shimDir(), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(shim, []byte("previous shim"), 0o755); err != nil {
					t.Fatal(err)
				}
				added, _ := loadInstallAgentAllState(name, false)
				added[partShell] = true
				if err := saveInstallAgentAllState(name, false, added); err != nil {
					t.Fatal(err)
				}
			}
			run(name, "--all", "--uninstall")
			got, err := os.ReadFile(shim)
			if tc.wantShim && !os.IsNotExist(err) || !tc.wantShim && (err != nil || string(got) != "previous shim") {
				t.Fatalf("shim after uninstall: %q, %v", got, err)
			}
		})
	}
}
