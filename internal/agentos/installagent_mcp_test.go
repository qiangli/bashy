// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The --dry-run entries are the contract other docs and scripts quote: pin
// them exactly. All three were verified against the clients themselves
// (claude/codex --help; codex writing to a scratch CODEX_HOME; the opencode
// config schema's McpLocalConfig). The server command is the running
// binary's absolute path, never the bare name a fresh PATH may not resolve.

// fakeSelfExe stands in for the running bashy in the pinned entries.
const fakeSelfExe = "/opt/bashy/bin/bashy"

func withFakeSelfExe(t *testing.T) {
	t.Helper()
	orig := mcpSelfExecutable
	mcpSelfExecutable = func() (string, error) { return fakeSelfExe, nil }
	t.Cleanup(func() { mcpSelfExecutable = orig })
}

func TestInstallAgentMCPServerCommand(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "bashy-real")
	if err := os.WriteFile(real, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "bashy")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	orig := mcpSelfExecutable
	t.Cleanup(func() { mcpSelfExecutable = orig })
	mcpSelfExecutable = func() (string, error) { return link, nil }
	want, _ := filepath.EvalSymlinks(real)
	if got := mcpServerCommand(); got != want {
		t.Fatalf("mcpServerCommand() = %q, want %q (symlinks resolved)", got, want)
	}
	mcpSelfExecutable = func() (string, error) { return "", os.ErrNotExist }
	if got := mcpServerCommand(); got != "bashy" {
		t.Fatalf("fallback = %q, want bare name", got)
	}
}

func TestInstallAgentMCPDryRunClaude(t *testing.T) {
	withFakeSelfExe(t)
	w, ok := mcpWriters()["claude"]
	if !ok {
		t.Fatal("no MCP config writer for claude")
	}
	if got := w.entry(false); got != "claude mcp add -s user bashy -- "+fakeSelfExe+" mcp serve --tools lean\n" {
		t.Fatalf("claude entry = %q", got)
	}
	if got := w.entry(true); got != "claude mcp add -s project bashy -- "+fakeSelfExe+" mcp serve --tools lean\n" {
		t.Fatalf("claude project entry = %q", got)
	}
}

func TestInstallAgentMCPDryRunCodex(t *testing.T) {
	withFakeSelfExe(t)
	w, ok := mcpWriters()["codex"]
	if !ok {
		t.Fatal("no MCP config writer for codex")
	}
	want := "[mcp_servers.bashy]\ncommand = \"" + fakeSelfExe + "\"\nargs = [\"mcp\", \"serve\", \"--tools\", \"lean\"]\n"
	if got := w.entry(false); got != want {
		t.Fatalf("codex entry = %q, want %q", got, want)
	}
}

func TestInstallAgentMCPDryRunOpencode(t *testing.T) {
	withFakeSelfExe(t)
	w, ok := mcpWriters()["opencode"]
	if !ok {
		t.Fatal("no MCP config writer for opencode")
	}
	got := w.entry(false)
	for _, want := range []string{`"mcp"`, `"bashy"`, `"type": "local"`, `"` + fakeSelfExe + `",`, `"mcp",`, `"serve"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("opencode entry = %q, missing %s", got, want)
		}
	}
}

func TestInstallAgentMCPDryRunAgy(t *testing.T) {
	withFakeSelfExe(t)
	for _, name := range []string{"agy", "antigravity"} {
		w, ok := mcpWriters()[name]
		if !ok {
			t.Fatalf("no MCP config writer for %s", name)
		}
		got := w.entry(false)
		for _, want := range []string{`"mcpServers"`, `"bashy"`, `"` + fakeSelfExe + `"`, `"mcp",`, `"serve"`, ".gemini"} {
			if !strings.Contains(got, want) {
				t.Fatalf("%s entry = %q, missing %s", name, got, want)
			}
		}
		projGot := w.entry(true)
		for _, want := range []string{`"mcpServers"`, `"bashy"`, filepath.Join(".agents", "mcp_config.json")} {
			if !strings.Contains(projGot, want) {
				t.Fatalf("%s project entry = %q, missing %s", name, projGot, want)
			}
		}
	}
}

func TestInstallAgentAgySkillRootScopes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	wantUser := filepath.Join(home, ".gemini", "config", "skills")
	wantProject := filepath.Join(".agents", "skills")
	for _, name := range []string{"agy", "antigravity"} {
		spec, ok := agentAllSpecs[name]
		if !ok || spec.SkillRoot == nil {
			t.Fatalf("missing SkillRoot for %s", name)
		}
		if got := spec.SkillRoot(false); got != wantUser {
			t.Fatalf("%s SkillRoot(false) = %q, want %q", name, got, wantUser)
		}
		if got := spec.SkillRoot(true); got != wantProject {
			t.Fatalf("%s SkillRoot(true) = %q, want %q", name, got, wantProject)
		}
	}
}

func TestInstallAgentMCPDryRunMuse(t *testing.T) {
	withFakeSelfExe(t)
	w, ok := mcpWriters()["muse"]
	if !ok {
		t.Fatal("no MCP config writer for muse")
	}
	got := w.entry(false)
	for _, want := range []string{`"mcpServers"`, `"bashy"`, `"` + fakeSelfExe + `"`, `"mcp",`, `"serve"`, `"type": "stdio"`, `"mode": "optional"`, `"schema_version": 1`} {
		if !strings.Contains(got, want) {
			t.Fatalf("muse entry = %q, missing %s", got, want)
		}
	}
}

func TestInstallAgentMCPUnsupported(t *testing.T) {
	for _, name := range []string{"gemini", "unsupported"} {
		if _, ok := mcpWriters()[name]; ok {
			t.Fatalf("%s unexpectedly has an MCP config writer", name)
		}
	}
	if got := dispatchInstallAgentMCP("gemini", false, false, false, false, false, ""); got != 1 {
		t.Fatalf("dispatchInstallAgentMCP(gemini) = %d, want 1", got)
	}
}

// Install and uninstall round-trip through a scratch HOME (and config home
// for muse) without touching the user's real agent configs. A sibling
// server entry and unrelated keys must survive.
func TestInstallAgentMCPJSONWritersRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir reads USERPROFILE on Windows
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	cases := []struct {
		name   string
		path   string
		suffix string
		extra  map[string]any // expected extra fields on the bashy entry
	}{
		{"agy", agyMCPConfigPath(false), filepath.Join(".gemini", "config", "mcp_config.json"), nil},
		{"antigravity", agyMCPConfigPath(false), filepath.Join(".gemini", "config", "mcp_config.json"), nil},
		{"muse", museMCPConfigPath(false), filepath.Join("muse", "settings.json"), map[string]any{"type": "stdio", "mode": "optional"}},
	}
	for _, tc := range cases {
		w := mcpWriters()[tc.name]
		if !strings.HasSuffix(tc.path, tc.suffix) {
			t.Fatalf("%s config path = %q, want suffix %q", tc.name, tc.path, tc.suffix)
		}
		seed := `{"other":true,"mcpServers":{"keep":{"command":"other"}}}`
		if err := os.MkdirAll(filepath.Dir(tc.path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tc.path, []byte(seed), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := w.install(false); err != nil {
			t.Fatalf("%s install: %v", tc.name, err)
		}
		// Installing twice keeps exactly one bashy entry.
		if _, err := w.install(false); err != nil {
			t.Fatalf("%s reinstall: %v", tc.name, err)
		}
		m, err := readJSONFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		if m["other"] != true {
			t.Fatalf("%s install clobbered unrelated keys: %v", tc.name, m)
		}
		servers, _ := m["mcpServers"].(map[string]any)
		entry, _ := servers["bashy"].(map[string]any)
		if entry == nil || servers["keep"] == nil {
			t.Fatalf("%s servers = %v", tc.name, servers)
		}
		if args, _ := entry["args"].([]any); len(args) != 4 || args[0] != "mcp" || args[1] != "serve" || args[2] != "--tools" || args[3] != "lean" {
			t.Fatalf("%s entry args = %v", tc.name, entry["args"])
		}
		for k, v := range tc.extra {
			if entry[k] != v {
				t.Fatalf("%s entry[%s] = %v, want %v", tc.name, k, entry[k], v)
			}
		}
		if tc.name == "muse" {
			if sv, _ := m["schema_version"].(float64); sv != 1 {
				t.Fatalf("muse root schema_version = %v", m["schema_version"])
			}
		}
		if _, err := w.uninstall(false); err != nil {
			t.Fatalf("%s uninstall: %v", tc.name, err)
		}
		m, err = readJSONFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		servers, _ = m["mcpServers"].(map[string]any)
		if _, ok := servers["bashy"]; ok {
			t.Fatalf("%s uninstall left bashy: %v", tc.name, servers)
		}
		if servers["keep"] == nil {
			t.Fatalf("%s uninstall removed sibling entry: %v", tc.name, servers)
		}
		// Reset for the alias case, which shares agy's file.
		_ = os.Remove(tc.path)
	}
}

func TestInstallAgentMCPAgyProjectsPrefs(t *testing.T) {
	withFakeSelfExe(t)
	t.Setenv("BASHY_PREFS", prefsMCPFixture)
	got := mcpWriters()["agy"].entry(false)
	if !strings.Contains(got, "BASHY_PREFS") || !strings.Contains(got, "budget_bytes") {
		t.Fatalf("agy entry does not project prefs: %s", got)
	}
	if strings.Contains(got, "sk-LEAK") || strings.Contains(got, "api_token") {
		t.Fatalf("agy entry leaks a secret-looking pref: %s", got)
	}
	// muse's declared entry fields carry no env map.
	if got := mcpWriters()["muse"].entry(false); strings.Contains(got, "BASHY_PREFS") {
		t.Fatalf("muse entry unexpectedly projects prefs: %s", got)
	}
	t.Setenv("BASHY_PREFS", "")
	if got := mcpWriters()["agy"].entry(false); strings.Contains(got, "BASHY_PREFS") {
		t.Fatalf("agy entry changed without prefs: %s", got)
	}
}

// An agent-created empty settings file is a placeholder, not corrupt JSON.
func TestInstallAgentMCPEmptySettingsFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := agyMCPConfigPath(false)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpWriters()["agy"].install(false); err != nil {
		t.Fatalf("install over empty file: %v", err)
	}
	m, err := readJSONFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["mcpServers"].(map[string]any)["bashy"]; !ok {
		t.Fatalf("empty-file install wrote %v", m)
	}
}

// Install and uninstall round-trip through a scratch HOME without touching
// the user's real agent configs. Other tables in config.toml must survive.
func TestInstallAgentMCPCodexFileRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	w := mcpWriters()["codex"]
	path := codexMCPConfigPath()
	if dir := filepath.Dir(path); !strings.HasSuffix(dir, filepath.Join(".codex")) {
		t.Fatalf("codexMCPConfigPath = %q, want $HOME/.codex/config.toml", path)
	}
	seed := "[model]\nname = \"o3\"\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.install(false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), seed) {
		t.Fatalf("install clobbered existing config: %q", data)
	}
	if !strings.Contains(string(data), w.entry(false)) {
		t.Fatalf("install missing entry: %q", data)
	}
	// Installing twice keeps exactly one copy.
	if _, err := w.install(false); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if n := strings.Count(string(data), "[mcp_servers.bashy]"); n != 1 {
		t.Fatalf("double install wrote %d sections: %q", n, data)
	}
	if _, err := w.uninstall(false); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "[mcp_servers.bashy]") {
		t.Fatalf("uninstall left the section: %q", data)
	}
	if !strings.Contains(string(data), seed) {
		t.Fatalf("uninstall clobbered existing config: %q", data)
	}
}

func TestInstallAgentMCPOpencodeMergeRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	w := mcpWriters()["opencode"]
	if _, err := w.install(false); err != nil {
		t.Fatal(err)
	}
	m, err := readJSONFile(opencodeConfigPath(false))
	if err != nil {
		t.Fatal(err)
	}
	servers, _ := m["mcp"].(map[string]any)
	entry, _ := servers["bashy"].(map[string]any)
	if entry["type"] != "local" {
		t.Fatalf("mcp.bashy = %v", servers["bashy"])
	}
	// A sibling server entry survives install and uninstall.
	m["mcp"].(map[string]any)["other"] = map[string]any{"type": "local", "command": []string{"other"}}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(opencodeConfigPath(false), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.install(false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.uninstall(false); err != nil {
		t.Fatal(err)
	}
	m, err = readJSONFile(opencodeConfigPath(false))
	if err != nil {
		t.Fatal(err)
	}
	servers, _ = m["mcp"].(map[string]any)
	if _, ok := servers["bashy"]; ok {
		t.Fatalf("uninstall left mcp.bashy: %v", servers)
	}
	if servers["other"] == nil {
		t.Fatalf("uninstall removed sibling entry: %v", servers)
	}
}

// install-agent writes the lean profile, and an entry an older install wrote
// (bare `mcp serve`) is still recognized as bashy's own.
func TestInstallAgentWritesLeanProfileAndRecognizesLegacy(t *testing.T) {
	withFakeSelfExe(t)
	if got := strings.Join(mcpServeArgs(), " "); got != "mcp serve --tools lean" {
		t.Fatalf("mcpServeArgs = %q", got)
	}
	if !isBashyServeCommand(fakeSelfExe, mcpServeArgs()) || !isBashyServeCommand(fakeSelfExe, mcpServeArgsLegacy()) {
		t.Fatal("current and legacy serve args must both be recognized")
	}
	if isBashyServeCommand(fakeSelfExe, []string{"mcp", "serve", "--tools", "all"}) {
		t.Fatal("a user-chosen --tools all entry is custom, not bashy's default wiring")
	}
	// Approval user rides on either form.
	if got := mcpServeArgsWithoutApproval(append(mcpServeArgs(), "--app-approval-user", "u")); !slices.Equal(got, mcpServeArgs()) {
		t.Fatalf("lean approval strip = %v", got)
	}
	if got := mcpServeArgsWithoutApproval(append(mcpServeArgsLegacy(), "--app-approval-user", "u")); !slices.Equal(got, mcpServeArgsLegacy()) {
		t.Fatalf("legacy approval strip = %v", got)
	}
}

func TestInstallAgentMCPCodexProjectLeavesUserConfigUntouched(t *testing.T) {
	withFakeSelfExe(t)
	t.Setenv("BASHY_PREFS", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	userPath := codexMCPConfigPath()
	const userSeed = "# User-level Codex config\r\n[model]\r\nname = \"o3\"\r\n"
	if err := os.MkdirAll(filepath.Dir(userPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userPath, []byte(userSeed), 0o600); err != nil {
		t.Fatal(err)
	}

	proj := t.TempDir()
	t.Chdir(proj)
	projPath := filepath.Join(proj, ".codex", "config.toml")

	dryOut := captureStdout(t, func() {
		if code := dispatchInstallAgent([]string{"codex", "--mcp", "--project", "--dry-run"}); code != 0 {
			t.Fatalf("dry-run returned %d", code)
		}
	})
	if !strings.Contains(dryOut, ".codex/config.toml") || !strings.Contains(dryOut, "trusted folder") || !strings.Contains(dryOut, "[mcp_servers.bashy]") {
		t.Fatalf("dry-run output = %q", dryOut)
	}
	if _, err := os.Stat(projPath); !os.IsNotExist(err) {
		t.Fatalf("dry-run created project config: %v", err)
	}

	installOut := captureStdout(t, func() {
		if code := dispatchInstallAgent([]string{"codex", "--mcp", "--project"}); code != 0 {
			t.Fatalf("install returned %d", code)
		}
	})
	if !strings.Contains(installOut, filepath.Join(".codex", "config.toml")) || !strings.Contains(installOut, "trusted folder") {
		t.Fatalf("install output missing project path or trusted-folder notice: %q", installOut)
	}
	userData, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(userData) != userSeed {
		t.Fatalf("user config changed:\ngot  %q\nwant %q", userData, userSeed)
	}
	projData, err := os.ReadFile(projPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(projData), mcpWriters()["codex"].entry(false)) {
		t.Fatalf("project config missing [mcp_servers.bashy]: %q", projData)
	}
	if !mcpLocalWired("codex", true) {
		t.Fatal("project-level codex MCP check reported unwired")
	}
	if mcpLocalWired("codex", false) {
		t.Fatal("user-level codex MCP check unexpectedly reported wired")
	}

	if code := dispatchInstallAgent([]string{"codex", "--mcp", "--project", "--uninstall"}); code != 0 {
		t.Fatalf("uninstall returned %d", code)
	}
	if mcpLocalWired("codex", true) {
		t.Fatal("project-level codex MCP still wired after uninstall")
	}
	userData, err = os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(userData) != userSeed {
		t.Fatalf("uninstall changed user config:\ngot  %q\nwant %q", userData, userSeed)
	}
}
