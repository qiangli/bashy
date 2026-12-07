//go:build !windows

// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureInstallAgentStdout(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	code := fn()
	w.Close()
	os.Stdout = old
	return <-done, code
}

func fakeAllShell(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "bashy")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", p)
	t.Setenv("BASHY_PREFS", "")
	return p
}

func setupAllHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("BASHY_SHIM_DIR", filepath.Join(home, "shims"))
	return home
}

func TestInstallAgentAllTableMatchesWriters(t *testing.T) {
	for name, spec := range agentAllSpecs {
		if spec.supports(partShell) {
			if _, ok := agentInstallers(false)[name]; !ok {
				t.Fatalf("%s table says shell but no shell installer", name)
			}
		}
		if spec.supports(partMCP) {
			if _, ok := mcpWriters()[name]; !ok {
				t.Fatalf("%s table says mcp but no MCP writer", name)
			}
		}
		if spec.supports(partHooks) {
			if _, ok := hookWriters()[name]; !ok {
				t.Fatalf("%s table says hooks but no hook writer", name)
			}
			if spec.HookKind == "" || spec.HookFallback != "" || spec.HookLimit != "" {
				t.Fatalf("%s supports hooks so it must carry HookKind only: %+v", name, spec)
			}
		} else {
			if _, ok := hookWriters()[name]; ok {
				t.Fatalf("%s table omits hooks but hookWriters carries an entry", name)
			}
			if spec.HookKind != "" || spec.HookFallback == "" || spec.HookLimit == "" {
				t.Fatalf("%s omits hooks so it must state HookFallback and HookLimit: %+v", name, spec)
			}
		}
	}
	// The unsupported direction must be data too, not a hidden branch.
	if agentAllSpecs["opencode"].supports(partHooks) {
		t.Fatal("opencode table unexpectedly supports hooks")
	}
	for _, name := range []string{"claude", "codex", "agy", "antigravity", "muse"} {
		if !agentAllSpecs[name].supports(partHooks) {
			t.Fatalf("%s must support hooks per the table", name)
		}
	}
}

func TestInstallAgentAllDryRun(t *testing.T) {
	setupAllHome(t)
	fakeAllShell(t)
	out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--dry-run"})
	})
	if code != 0 {
		t.Fatalf("dry-run code=%d out=%s", code, out)
	}
	for _, want := range []string{"would make these changes", "shell:", "mcp:", "skill:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dry-run output missing %q: %s", want, out)
		}
	}
	if _, err := os.Stat(opencodeConfigPath(false)); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote config: %v", err)
	}
	if skillWired(agentAllSpecs["opencode"].SkillRoot(false)) {
		t.Fatal("dry-run exported the skill")
	}
}

func TestInstallAgentAllPromptDeclined(t *testing.T) {
	setupAllHome(t)
	fakeAllShell(t)
	orig := installAgentAllConfirm
	installAgentAllConfirm = func() bool { return false }
	t.Cleanup(func() { installAgentAllConfirm = orig })
	out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all"})
	})
	if code != 0 || !strings.Contains(out, "aborted") {
		t.Fatalf("declined code=%d out=%s", code, out)
	}
	if _, err := os.Stat(opencodeConfigPath(false)); !os.IsNotExist(err) {
		t.Fatalf("declined prompt still wrote config: %v", err)
	}
}

func TestInstallAgentAllInstallCheckUninstallRoundTrip(t *testing.T) {
	home := setupAllHome(t)
	shell := fakeAllShell(t)
	// Seed unrelated state that must survive install and uninstall.
	cfg := opencodeConfigPath(false)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(`{"other":true,"mcp":{"keep":{"type":"local","command":["keep"]}}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--yes"})
	})
	if code != 0 {
		t.Fatalf("--all install code=%d out=%s home=%s", code, out, home)
	}
	if !strings.Contains(out, "will make these changes") {
		t.Fatalf("install did not list changes once: %s", out)
	}
	m, err := readJSONFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if m["shell"] != shell {
		t.Fatalf("shell not wired: %v", m)
	}
	servers, _ := m["mcp"].(map[string]any)
	if servers["bashy"] == nil || servers["keep"] == nil {
		t.Fatalf("mcp not wired or sibling lost: %v", servers)
	}
	if !skillWired(agentAllSpecs["opencode"].SkillRoot(false)) {
		t.Fatal("bashy skill not exported")
	}
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--check"})
	})
	if code != 0 {
		t.Fatalf("--all --check code=%d out=%s", code, out)
	}
	for _, want := range []string{"shell: wired", "mcp: wired", "hooks: not supported — fallback:", "next bashy inbox", "skill: wired"} {
		if !strings.Contains(out, want) {
			t.Fatalf("check output missing %q: %s", want, out)
		}
	}
	// Two doors: add a remote connector alongside the local server.
	m["mcp"].(map[string]any)["bashy-remote"] = map[string]any{"type": "remote", "url": "https://example.invalid/bashy-shapeware"}
	raw, _ := os.ReadFile(cfg)
	_ = raw
	if err := writeJSONForTest(cfg, m); err != nil {
		t.Fatal(err)
	}
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--check"})
	})
	if code != 0 || !strings.Contains(out, "two doors") || !strings.Contains(out, "prefer the local") {
		t.Fatalf("two-doors check code=%d out=%s", code, out)
	}
	// Uninstall removes exactly what --all added and restores prior state.
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--uninstall"})
	})
	if code != 0 {
		t.Fatalf("--all --uninstall code=%d out=%s", code, out)
	}
	m, err = readJSONFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["shell"]; ok {
		t.Fatalf("uninstall left shell: %v", m)
	}
	servers, _ = m["mcp"].(map[string]any)
	if _, ok := servers["bashy"]; ok {
		t.Fatalf("uninstall left mcp.bashy: %v", servers)
	}
	if m["other"] != true || servers["keep"] == nil {
		t.Fatalf("uninstall clobbered prior state: %v", m)
	}
	if skillWired(agentAllSpecs["opencode"].SkillRoot(false)) {
		t.Fatal("uninstall left the exported skill")
	}
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--check"})
	})
	if code == 0 || !strings.Contains(out, "missing") {
		t.Fatalf("check after uninstall code=%d out=%s", code, out)
	}
}

func TestInstallAgentAllUninstallKeepsPreWiredShell(t *testing.T) {
	setupAllHome(t)
	shell := fakeAllShell(t)
	cfg := opencodeConfigPath(false)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	// Shell wired before --all ever ran.
	if err := os.WriteFile(cfg, []byte(`{"shell":"`+shell+`"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--yes"})
	})
	if code != 0 {
		t.Fatalf("--all code=%d out=%s", code, out)
	}
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--uninstall"})
	})
	if code != 0 {
		t.Fatalf("uninstall code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "shell: kept: was wired before --all") {
		t.Fatalf("uninstall did not report kept shell: %s", out)
	}
	m, err := readJSONFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if m["shell"] != shell {
		t.Fatalf("uninstall removed pre-wired shell: %v", m)
	}
	if servers, _ := m["mcp"].(map[string]any); servers["bashy"] != nil {
		t.Fatalf("uninstall left mcp.bashy it added: %v", servers)
	}
}

func TestInstallAgentAllCheckExactDetection(t *testing.T) {
	setupAllHome(t)
	fakeAllShell(t)
	cfg := opencodeConfigPath(false)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	// Words bashy/mcp/serve in an unrelated server are not the bashy entry.
	seed := `{"mcp":{"keep":{"type":"local","command":["echo","bashy mcp serve"]},"other":{"type":"remote","url":"https://example.invalid/other"}}}`
	if err := os.WriteFile(cfg, []byte(seed+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mcpLocalWired("opencode", false) {
		t.Fatal("unrelated server counted as local bashy")
	}
	if remoteBashyConnectorPresent("opencode", false) {
		t.Fatal("unrelated URL counted as remote bashy connector")
	}
	// A bashy entry with the wrong args is not the local server.
	seed = `{"mcp":{"bashy":{"type":"local","command":["bashy","mcp","list"]}}}`
	if err := os.WriteFile(cfg, []byte(seed+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mcpLocalWired("opencode", false) {
		t.Fatal("bashy entry with wrong args counted as local")
	}
}

func TestInstallAgentAllCodexDryRunLoginShell(t *testing.T) {
	setupAllHome(t)
	fakeAllShell(t)
	out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"codex", "--all", "--dry-run"})
	})
	if code != 0 {
		t.Fatalf("codex dry-run code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "change your login shell") {
		t.Fatalf("codex dry-run must plainly say login shell changes: %s", out)
	}
}

func TestInstallAgentAllCodexAppReview(t *testing.T) {
	home := setupAllHome(t)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	fakeAllShell(t)
	withFakeSelfExe(t)
	t.Setenv("BASHY_PREFS", "")
	path := codexMCPConfigPath()
	args := []string{"codex", "--all", "--app-approval-user=fixture-owner"}
	observe := func(args []string) (string, int) {
		return captureInstallAgentStdout(t, func() int { return dispatchInstallAgent(args) })
	}
	original := installAgentAllConfirm
	t.Cleanup(func() { installAgentAllConfirm = original })
	prompts := 0
	installAgentAllConfirm = func() bool {
		prompts++
		return false
	}
	if out, code := observe(append(args, "--dry-run")); code != 0 ||
		!strings.Contains(out, codexMCPArgsLine("fixture-owner")) || prompts != 0 {
		t.Fatalf("review preview code=%d prompts=%d out=%s", code, prompts, out)
	}
	if out, code := observe(args); code != 0 ||
		!strings.Contains(out, codexMCPArgsLine("fixture-owner")) || prompts != 1 {
		t.Fatalf("review plan code=%d prompts=%d out=%s", code, prompts, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("declined plan changed Codex configuration: %v", err)
	}

	// A separately installed MCP entry stays outside --all's rollback.
	if out, code := observe([]string{"codex", "--mcp"}); code != 0 {
		t.Fatalf("separate MCP installation code=%d out=%s", code, out)
	}
	if out, code := observe(args); code == 0 || prompts != 1 {
		t.Fatalf("accepted upgrade of separate entry: code=%d prompts=%d out=%s", code, prompts, out)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != codexMCPEntry() {
		t.Fatalf("refused plan changed the separate MCP entry: %q, err %v", data, err)
	}

	// An entry already owned by --all can be upgraded on its usual plan.
	if err := saveInstallAgentAllState("codex", false, map[installAgentPart]bool{partMCP: true}); err != nil {
		t.Fatal(err)
	}
	if out, code := observe(append(args, "--dry-run")); code != 0 ||
		!strings.Contains(out, codexMCPArgsLine("fixture-owner")) || prompts != 1 {
		t.Fatalf("owned entry preview code=%d prompts=%d out=%s", code, prompts, out)
	}

	// A normal confirmation writes only a shim recipe and temporary config.
	// --yes would instead enable the login-shell command.
	installAgentAllConfirm = func() bool {
		prompts++
		return true
	}
	if out, code := observe(args); code != 0 || prompts != 2 {
		t.Fatalf("confirmed review install code=%d prompts=%d out=%s", code, prompts, out)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), codexMCPArgsLine("fixture-owner")) {
		t.Fatalf("confirmed plan did not configure review: %q, err %v", data, err)
	}
	if out, code := observe([]string{"codex", "--all", "--check"}); code != 0 || !strings.Contains(out, "codex mcp: wired") {
		t.Fatalf("reviewed MCP status code=%d out=%s", code, out)
	}
	if out, code := observe([]string{"codex", "--all", "--uninstall"}); code != 0 || mcpLocalWired("codex", false) {
		t.Fatalf("owned review stanza not removed: code=%d out=%s", code, out)
	}
}

func writeJSONForTest(path string, m map[string]any) error {
	return mergeJSONFile(path, func(doc map[string]any) {
		for k := range doc {
			delete(doc, k)
		}
		for k, v := range m {
			doc[k] = v
		}
	})
}

func TestInstallAgentAllClaudeWithFakeCLI(t *testing.T) {
	home := setupAllHome(t)
	fakeAllShell(t)
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeClaude := `#!/bin/sh
cfg="$HOME/.claude.json"
mkdir -p "$HOME/.claude"
# Like the real CLI: only the user scope writes the top-level servers; the
# default scope files the server under one directory.
if [ "$1" = "mcp" ] && [ "$2" = "add" ] && [ "$3" = "-s" ] && [ "$4" = "user" ]; then printf '%s\n' '{"mcpServers":{"bashy":{"command":"bashy","args":["mcp","serve"]}}}' > "$cfg"; echo added; exit 0; fi
if [ "$1" = "mcp" ] && [ "$2" = "add" ]; then printf '%s\n' '{"projects":{"here":{"mcpServers":{"bashy":{"command":"bashy","args":["mcp","serve"]}}}}}' > "$cfg"; echo added; exit 0; fi
if [ "$1" = "mcp" ] && [ "$2" = "remove" ]; then printf '%s\n' '{"mcpServers":{}}' > "$cfg"; echo removed; exit 0; fi
echo "fake claude: $*" >&2; exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(fakeClaude), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"claude", "--all", "--yes"})
	})
	if code != 0 {
		t.Fatalf("claude --all code=%d out=%s", code, out)
	}
	settings, err := readJSONFile(claudeSettingsPath(false))
	if err != nil {
		t.Fatal(err)
	}
	if env, _ := settings["env"].(map[string]any); env["CLAUDE_CODE_SHELL"] == nil {
		t.Fatalf("claude shell not wired: %v", settings)
	}
	if !claudeHookHasCommand(settings, "SessionStart") {
		t.Fatalf("claude hooks not wired: %v", settings)
	}
	if !skillWired(agentAllSpecs["claude"].SkillRoot(false)) {
		t.Fatal("claude skill not exported")
	}
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"claude", "--all", "--check"})
	})
	if code != 0 {
		t.Fatalf("claude --all --check code=%d out=%s", code, out)
	}
	for _, want := range []string{"shell: wired", "mcp: wired", "hooks: wired", "skill: wired"} {
		if !strings.Contains(out, want) {
			t.Fatalf("claude check missing %q: %s", want, out)
		}
	}
	out, code = captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"claude", "--all", "--uninstall"})
	})
	if code != 0 {
		t.Fatalf("claude --all --uninstall code=%d out=%s", code, out)
	}
	settings, err = readJSONFile(claudeSettingsPath(false))
	if err != nil {
		t.Fatal(err)
	}
	if env, _ := settings["env"].(map[string]any); env["CLAUDE_CODE_SHELL"] != nil {
		t.Fatalf("uninstall left claude shell: %v", settings)
	}
	if claudeHookHasCommand(settings, "SessionStart") {
		t.Fatalf("uninstall left claude hooks: %v", settings)
	}
	if skillWired(agentAllSpecs["claude"].SkillRoot(false)) {
		t.Fatal("uninstall left claude skill")
	}
}

func TestInstallAgentAllAgyAndMuseRoundTrip(t *testing.T) {
	for _, name := range []string{"agy", "muse"} {
		t.Run(name, func(t *testing.T) {
			setupAllHome(t)
			shell := fakeAllShell(t)
			withFakeSelfExe(t)
			onlyInstalled(t, name)

			if r := rowNamed(t, statusEnvelope(t, shell), name); r.Parts["hooks"] != "missing" || r.HookKind == "" {
				t.Fatalf("%s status before install: %+v", name, r)
			}

			out, code := captureInstallAgentStdout(t, func() int {
				return dispatchInstallAgent([]string{name, "--all", "--yes"})
			})
			if code != 0 {
				t.Fatalf("%s --all code=%d out=%s", name, code, out)
			}
			if r := rowNamed(t, statusEnvelope(t, shell), name); !r.Connected || r.Parts["hooks"] != "wired" {
				t.Fatalf("%s status after install: %+v", name, r)
			}

			out, code = captureInstallAgentStdout(t, func() int {
				return dispatchInstallAgent([]string{name, "--all", "--check"})
			})
			if code != 0 {
				t.Fatalf("%s --all --check code=%d out=%s", name, code, out)
			}
			for _, want := range []string{
				"shell: wired",
				"mcp: wired",
				"hooks: wired — " + agentAllSpecs[name].HookKind,
				"skill: wired",
			} {
				if !strings.Contains(out, want) {
					t.Fatalf("%s check missing %q:\n%s", name, want, out)
				}
			}

			out, code = captureInstallAgentStdout(t, func() int {
				return dispatchInstallAgent([]string{name, "--all", "--uninstall"})
			})
			if code != 0 {
				t.Fatalf("%s --all --uninstall code=%d out=%s", name, code, out)
			}
			if r := rowNamed(t, statusEnvelope(t, shell), name); r.Parts["hooks"] != "missing" {
				t.Fatalf("%s status after uninstall: %+v", name, r)
			}
			out, code = captureInstallAgentStdout(t, func() int {
				return dispatchInstallAgent([]string{name, "--all", "--check"})
			})
			if code == 0 || !strings.Contains(out, "hooks: missing — "+agentAllSpecs[name].HookKind) {
				t.Fatalf("%s check after uninstall code=%d out=%s", name, code, out)
			}
		})
	}
}
