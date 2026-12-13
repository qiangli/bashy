//go:build !windows

package agentos

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/bus"
)

type realExecutableProbe struct {
	args            []string
	wantInstalled   func(shell string) []string
	wantUninstalled []string
}

type realExecutableScopeSpec struct {
	probe                 realExecutableProbe
	wiredFiles            func(home, workspace string) []string
	absentFiles           func(home, workspace string) []string
	removedAfterUninstall func(home, workspace string) []string
	seededJSONFiles       func(home, workspace string) map[string]string
}

type realExecutableSequenceCase struct {
	agent   string
	binary  string
	user    realExecutableScopeSpec
	project realExecutableScopeSpec
}

// realExecutableSequenceCases drives the account-free install/check/CLI/uninstall
// sequence per agent tool, first in a throwaway home and then with --project in a
// scratch workspace. Additional agent rows plug into this table without branching
// in the runner.
var realExecutableSequenceCases = []realExecutableSequenceCase{
	{
		agent:  "agy",
		binary: "agy",
		user: realExecutableScopeSpec{
			probe: realExecutableProbe{
				args: []string{"mcp", "list"},
				wantInstalled: func(shell string) []string {
					return []string{"bashy", "stdio", "enabled", shell + " mcp serve"}
				},
				wantUninstalled: []string{"No MCP servers configured"},
			},
			wiredFiles: func(home, _ string) []string {
				return []string{
					filepath.Join(home, ".bashy", "shims", "bash"),
					filepath.Join(home, ".bashy", "shims", "sh"),
					filepath.Join(home, ".bashy", "shims", "zsh"),
					filepath.Join(home, ".gemini", "config", "mcp_config.json"),
					filepath.Join(home, ".gemini", "config", "hooks.json"),
					filepath.Join(home, ".gemini", "config", "skills", "bashy", "SKILL.md"),
					filepath.Join(home, ".gemini", "config", "skills", "bashy", ".bashy-export.json"),
				}
			},
			absentFiles: func(_, workspace string) []string {
				return []string{
					filepath.Join(workspace, ".agents"),
				}
			},
			removedAfterUninstall: func(home, _ string) []string {
				return []string{
					filepath.Join(home, ".bashy", "shims", "bash"),
					filepath.Join(home, ".bashy", "shims", "sh"),
					filepath.Join(home, ".bashy", "shims", "zsh"),
					filepath.Join(home, ".gemini", "config", "skills", "bashy"),
					filepath.Join(home, ".bashy", "install-agent", "agy-user.json"),
				}
			},
			seededJSONFiles: func(home, _ string) map[string]string {
				return map[string]string{
					filepath.Join(home, ".gemini", "config", "mcp_config.json"): "{\n  \"mcpServers\": {\n    \"keep\": {\n      \"command\": \"/bin/echo\"\n    }\n  },\n  \"other\": true\n}\n",
					filepath.Join(home, ".gemini", "config", "hooks.json"):      "{\n  \"keep-hook\": {\n    \"PostToolUse\": [\n      {\n        \"hooks\": [\n          {\n            \"command\": \"/bin/true\"\n          }\n        ],\n        \"matcher\": \"run_command\"\n      }\n    ]\n  }\n}\n",
				}
			},
		},
		project: realExecutableScopeSpec{
			probe: realExecutableProbe{
				// `agy mcp list` inspects user-level ~/.gemini/config/mcp_config.json;
				// running it in --project mode confirms user-level MCP settings stay untouched.
				args: []string{"mcp", "list"},
				wantInstalled: func(_ string) []string {
					return []string{"No MCP servers configured"}
				},
				wantUninstalled: []string{"No MCP servers configured"},
			},
			// --project keeps every write inside the workspace, the PATH
			// shims included (<workspace>/.bashy/shims since acdbee04); the
			// user-level shim dir must stay untouched.
			wiredFiles: func(_, workspace string) []string {
				return []string{
					filepath.Join(workspace, ".bashy", "shims", "bash"),
					filepath.Join(workspace, ".bashy", "shims", "sh"),
					filepath.Join(workspace, ".bashy", "shims", "zsh"),
					filepath.Join(workspace, ".agents", "mcp_config.json"),
					filepath.Join(workspace, ".agents", "hooks.json"),
					filepath.Join(workspace, ".agents", "skills", "bashy", "SKILL.md"),
					filepath.Join(workspace, ".agents", "skills", "bashy", ".bashy-export.json"),
				}
			},
			absentFiles: func(home, _ string) []string {
				return []string{
					filepath.Join(home, ".bashy", "shims"),
					filepath.Join(home, ".gemini", "config", "mcp_config.json"),
					filepath.Join(home, ".gemini", "config", "hooks.json"),
					filepath.Join(home, ".gemini", "config", "skills"),
				}
			},
			removedAfterUninstall: func(home, workspace string) []string {
				return []string{
					filepath.Join(workspace, ".bashy", "shims", "bash"),
					filepath.Join(workspace, ".bashy", "shims", "sh"),
					filepath.Join(workspace, ".bashy", "shims", "zsh"),
					filepath.Join(workspace, ".agents", "skills", "bashy"),
					filepath.Join(home, ".bashy", "install-agent", "agy-project.json"),
				}
			},
			seededJSONFiles: func(_, workspace string) map[string]string {
				return map[string]string{
					filepath.Join(workspace, ".agents", "mcp_config.json"): "{\n  \"mcpServers\": {\n    \"keep\": {\n      \"command\": \"/bin/echo\"\n    }\n  },\n  \"other\": true\n}\n",
					filepath.Join(workspace, ".agents", "hooks.json"):      "{\n  \"keep-hook\": {\n    \"PostToolUse\": [\n      {\n        \"hooks\": [\n          {\n            \"command\": \"/bin/true\"\n          }\n        ],\n        \"matcher\": \"run_command\"\n      }\n    ]\n  }\n}\n",
				}
			},
		},
	},
}

func setupThrowawayHomeAndWorkspace(t *testing.T) (home, workspace, shell string, cmdEnv []string) {
	t.Helper()
	goCache := strings.TrimSpace(os.Getenv("GOCACHE"))
	goModCache := strings.TrimSpace(os.Getenv("GOMODCACHE"))
	if goCache == "" || goModCache == "" {
		t.Fatalf("Go caches must be set before isolating HOME (GOCACHE=%q GOMODCACHE=%q)", goCache, goModCache)
	}

	home = t.TempDir()
	workspace = t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(filepath.Clean(goCache), filepath.Clean(home)) ||
		strings.HasPrefix(filepath.Clean(goModCache), filepath.Clean(home)) {
		t.Fatalf("Go caches must point outside throwaway HOME %s (GOCACHE=%s GOMODCACHE=%s)", home, goCache, goModCache)
	}

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("BASHY_SHIM_DIR", "")
	t.Setenv("GOCACHE", goCache)
	t.Setenv("GOMODCACHE", goModCache)

	shellDir := t.TempDir()
	shell = filepath.Join(shellDir, "bashy")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if realShell, err := filepath.EvalSymlinks(shell); err == nil {
		shell = realShell
	}
	t.Setenv("BASHY_SELF", shell)
	t.Setenv("BASHY_PREFS", "")
	origSelf := mcpSelfExecutable
	mcpSelfExecutable = func() (string, error) { return shell, nil }
	t.Cleanup(func() { mcpSelfExecutable = origSelf })

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	return home, workspace, shell, os.Environ()
}

func runRealAgentProbe(t *testing.T, exePath, dir string, env, args []string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exePath, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s failed: %v\n%s", exePath, strings.Join(args, " "), err, out)
	}
	return string(out)
}

func assertSupportedPartsCheck(t *testing.T, agent, out string, wantStatus string) {
	t.Helper()
	spec := agentAllSpecs[agent]
	for _, p := range spec.Parts {
		want := agent + " " + string(p) + ": " + wantStatus
		if !strings.Contains(out, want) {
			t.Fatalf("check output missing %q:\n%s", want, out)
		}
	}
}

func runRealExecutableScopeSequence(t *testing.T, tc realExecutableSequenceCase, exePath string, project bool, scope realExecutableScopeSpec) {
	t.Helper()
	home, workspace, shell, env := setupThrowawayHomeAndWorkspace(t)
	scopeArgs := func(extra ...string) []string {
		args := []string{tc.agent, "--all"}
		if project {
			args = append(args, "--project")
		}
		return append(args, extra...)
	}

	// 1. Check before install: every supported part is missing.
	out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent(scopeArgs("--check"))
	})
	if code == 0 {
		t.Fatalf("initial check unexpectedly passed:\n%s", out)
	}
	assertSupportedPartsCheck(t, tc.agent, out, "missing")
	if len(scope.probe.args) > 0 {
		probeOut := runRealAgentProbe(t, exePath, workspace, env, scope.probe.args)
		for _, want := range scope.probe.wantUninstalled {
			if !strings.Contains(probeOut, want) {
				t.Fatalf("pre-install probe %v missing %q:\n%s", scope.probe.args, want, probeOut)
			}
		}
	}

	// 2. Install with --all --yes.
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent(scopeArgs("--yes"))
	})
	if code != 0 {
		t.Fatalf("--all --yes exited %d:\n%s", code, out)
	}

	// 3. Check after install: every supported part is wired and at the right scope paths.
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent(scopeArgs("--check"))
	})
	if code != 0 {
		t.Fatalf("--all --check after install exited %d:\n%s", code, out)
	}
	assertSupportedPartsCheck(t, tc.agent, out, "wired")
	if scope.wiredFiles != nil {
		for _, p := range scope.wiredFiles(home, workspace) {
			if _, err := os.Stat(p); err != nil {
				t.Fatalf("expected wired path %s missing: %v", p, err)
			}
		}
	}
	if scope.absentFiles != nil {
		for _, p := range scope.absentFiles(home, workspace) {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("unexpected cross-scope path %s created (err=%v)", p, err)
			}
		}
	}

	// 4. Real executable inspection (needs no account).
	if len(scope.probe.args) > 0 && scope.probe.wantInstalled != nil {
		probeOut := runRealAgentProbe(t, exePath, workspace, env, scope.probe.args)
		for _, want := range scope.probe.wantInstalled(shell) {
			if !strings.Contains(probeOut, want) {
				t.Fatalf("post-install probe %v missing %q:\n%s", scope.probe.args, want, probeOut)
			}
		}
	}

	// 5. Uninstall with --all --uninstall.
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent(scopeArgs("--uninstall"))
	})
	if code != 0 {
		t.Fatalf("--all --uninstall exited %d:\n%s", code, out)
	}

	// 6. Check after uninstall: every supported part is missing again and state is clean.
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent(scopeArgs("--check"))
	})
	if code == 0 {
		t.Fatalf("post-uninstall check unexpectedly passed:\n%s", out)
	}
	assertSupportedPartsCheck(t, tc.agent, out, "missing")
	if len(scope.probe.args) > 0 {
		probeOut := runRealAgentProbe(t, exePath, workspace, env, scope.probe.args)
		for _, want := range scope.probe.wantUninstalled {
			if !strings.Contains(probeOut, want) {
				t.Fatalf("post-uninstall probe %v missing %q:\n%s", scope.probe.args, want, probeOut)
			}
		}
		if strings.Contains(probeOut, shell) {
			t.Fatalf("post-uninstall probe %v still lists %s:\n%s", scope.probe.args, shell, probeOut)
		}
	}
	if scope.removedAfterUninstall != nil {
		for _, p := range scope.removedAfterUninstall(home, workspace) {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("uninstall left %s behind (err=%v)", p, err)
			}
		}
	}
}

func runRealExecutablePriorStateRoundTrip(t *testing.T, tc realExecutableSequenceCase, project bool, scope realExecutableScopeSpec) {
	t.Helper()
	if scope.seededJSONFiles == nil {
		return
	}
	home, workspace, _, _ := setupThrowawayHomeAndWorkspace(t)
	seeds := scope.seededJSONFiles(home, workspace)
	for path, content := range seeds {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scopeArgs := func(extra ...string) []string {
		args := []string{tc.agent, "--all"}
		if project {
			args = append(args, "--project")
		}
		return append(args, extra...)
	}
	if out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent(scopeArgs("--yes"))
	}); code != 0 {
		t.Fatalf("seeded --all --yes exited %d:\n%s", code, out)
	}
	if out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent(scopeArgs("--uninstall"))
	}); code != 0 {
		t.Fatalf("seeded --all --uninstall exited %d:\n%s", code, out)
	}
	for path, want := range seeds {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read restored %s: %v", path, err)
		}
		if string(got) != want {
			t.Fatalf("uninstall did not restore exact prior content of %s:\ngot:\n%s\nwant:\n%s", path, got, want)
		}
	}
}

func TestInstallAgentRealExecutableSequence(t *testing.T) {
	for _, tc := range realExecutableSequenceCases {
		t.Run(tc.agent, func(t *testing.T) {
			exePath, err := exec.LookPath(tc.binary)
			if err != nil {
				t.Skipf("real %s executable not on PATH: %v", tc.binary, err)
			}
			t.Run("user", func(t *testing.T) {
				runRealExecutableScopeSequence(t, tc, exePath, false, tc.user)
				runRealExecutablePriorStateRoundTrip(t, tc, false, tc.user)
			})
			t.Run("project", func(t *testing.T) {
				runRealExecutableScopeSequence(t, tc, exePath, true, tc.project)
				runRealExecutablePriorStateRoundTrip(t, tc, true, tc.project)
			})
		})
	}
}

// TestAgyTurnHookLive exercises the installed hooks.json turn hook with a real
// signed-in agy turn in a throwaway HOME. Opt-in via BASHY_TEST_LIVE_AGY_HOOK=1
// so account-free CI and `go test -run InstallAgent` never spend a model turn.
func TestAgyTurnHookLive(t *testing.T) {
	if os.Getenv("BASHY_TEST_LIVE_AGY_HOOK") != "1" {
		t.Skip("set BASHY_TEST_LIVE_AGY_HOOK=1 to run live signed-in agy turn hook verification")
	}
	agyExe, err := exec.LookPath("agy")
	if err != nil {
		t.Skipf("real agy executable not on PATH: %v", err)
	}
	if !testRealHomeSet || testRealHome == "" {
		t.Fatal("testRealHome unavailable")
	}
	tokenSrc := filepath.Join(testRealHome, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	tokenBytes, err := os.ReadFile(tokenSrc)
	if err != nil {
		t.Skipf("signed-in agy token unavailable at real home (%v)", err)
	}
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	copyTokenToTempHome := func(t *testing.T, home string) {
		t.Helper()
		dst := filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, tokenBytes, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("seeded-mail-project-hook", func(t *testing.T) {
		isolateUnifiedInbox(t)
		isolateHintState(t)
		home, workspace, _, _ := setupThrowawayHomeAndWorkspace(t)
		copyTokenToTempHome(t, home)
		t.Setenv("BASHY_TEST_INBOX_HOOK_CHILD", "1")

		reader := inboxTestReader
		seedHintMail(t, reader)

		out, code := captureInstallAgentStdout(t, func() int {
			return dispatchInstallAgent([]string{"agy", "--hooks", "--project", "--as", reader, "--shell", selfExe})
		})
		if code != 0 {
			t.Fatalf("install project hooks exited %d:\n%s", code, out)
		}

		logFile := filepath.Join(t.TempDir(), "agy-seeded.log")
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, agyExe,
			"-p", "Do not call any tools. In one line, repeat verbatim the unread-mail system message you received in this session (including the unread count and sender), or say NO_MAIL_HINT.",
			"--print-timeout", "45s",
			"--log-file", logFile,
		)
		cmd.Dir = workspace
		cmd.Env = os.Environ()
		cmd.Stdin = strings.NewReader("")
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			logData, _ := os.ReadFile(logFile)
			t.Fatalf("agy -p failed: %v\nstdout: %s\nstderr: %s\nlog:\n%s", err, stdout.String(), stderr.String(), logData)
		}
		reply := stdout.String()
		t.Logf("agy seeded-mail reply: %s", strings.TrimSpace(reply))
		for _, want := range []string{"2 unread", "conductor", "bashy inbox"} {
			if !strings.Contains(reply, want) {
				t.Fatalf("agy model reply did not reflect injected unread hint (missing %q): %q", want, reply)
			}
		}
		if got := bus.SeenSeq(reader); got != 0 {
			t.Fatalf("turn hook consumed mail: SeenSeq=%d, want 0", got)
		}
	})

	t.Run("user-hook-quiet-then-next-turn-preinvocation", func(t *testing.T) {
		isolateUnifiedInbox(t)
		isolateHintState(t)
		home, workspace, _, _ := setupThrowawayHomeAndWorkspace(t)
		copyTokenToTempHome(t, home)
		t.Setenv("BASHY_TEST_INBOX_HOOK_CHILD", "1")

		reader := inboxTestReader
		out, code := captureInstallAgentStdout(t, func() int {
			return dispatchInstallAgent([]string{"agy", "--hooks", "--as", reader, "--shell", selfExe})
		})
		if code != 0 {
			t.Fatalf("install user hooks exited %d:\n%s", code, out)
		}

		// Turn 1: empty inbox -> SessionStart and PreInvocation both emit {}.
		logFile1 := filepath.Join(t.TempDir(), "agy-quiet.log")
		ctx1, cancel1 := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel1()
		cmd1 := exec.CommandContext(ctx1, agyExe,
			"-p", "Do not call any tools. Reply with the single token QUIET_TURN_OK.",
			"--print-timeout", "45s",
			"--log-file", logFile1,
		)
		cmd1.Dir = workspace
		cmd1.Env = os.Environ()
		cmd1.Stdin = strings.NewReader("")
		var stdout1, stderr1 bytes.Buffer
		cmd1.Stdout = &stdout1
		cmd1.Stderr = &stderr1
		if err := cmd1.Run(); err != nil {
			logData, _ := os.ReadFile(logFile1)
			t.Fatalf("agy -p quiet turn failed: %v\nstdout: %s\nstderr: %s\nlog:\n%s", err, stdout1.String(), stderr1.String(), logData)
		}
		if !strings.Contains(stdout1.String(), "QUIET_TURN_OK") {
			t.Fatalf("unexpected quiet turn reply: %q", stdout1.String())
		}
		logData1, _ := os.ReadFile(logFile1)
		if !strings.Contains(string(logData1), "loaded 1 named hooks from 1 hooks.json file(s)") {
			t.Fatalf("agy log did not confirm loading hooks.json:\n%s", logData1)
		}

		// Mail arrives after Turn 1; Turn 2 (`agy -c -p`) continues the session so
		// PreInvocation delivers the unread hint without SessionStart firing again.
		seedHintMail(t, reader)
		logFile2 := filepath.Join(t.TempDir(), "agy-turn2.log")
		ctx2, cancel2 := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel2()
		cmd2 := exec.CommandContext(ctx2, agyExe,
			"-c",
			"-p", "Do not call any tools. In one line, repeat verbatim the unread-mail system message you just received on this turn (including unread count and sender), or say NO_MAIL_HINT.",
			"--print-timeout", "45s",
			"--log-file", logFile2,
		)
		cmd2.Dir = workspace
		cmd2.Env = os.Environ()
		cmd2.Stdin = strings.NewReader("")
		var stdout2, stderr2 bytes.Buffer
		cmd2.Stdout = &stdout2
		cmd2.Stderr = &stderr2
		if err := cmd2.Run(); err != nil {
			logData, _ := os.ReadFile(logFile2)
			t.Fatalf("agy -c -p turn 2 failed: %v\nstdout: %s\nstderr: %s\nlog:\n%s", err, stdout2.String(), stderr2.String(), logData)
		}
		reply2 := stdout2.String()
		t.Logf("agy turn-2 PreInvocation reply: %s", strings.TrimSpace(reply2))
		for _, want := range []string{"2 unread", "conductor", "bashy inbox"} {
			if !strings.Contains(reply2, want) {
				t.Fatalf("agy turn-2 reply did not reflect PreInvocation unread hint (missing %q): %q", want, reply2)
			}
		}
		if got := bus.SeenSeq(reader); got != 0 {
			t.Fatalf("turn-2 PreInvocation hook consumed mail: SeenSeq=%d, want 0", got)
		}
	})
}
