// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallAgentCodexAppReviewOptIn(t *testing.T) {
	withFakeSelfExe(t)
	t.Setenv("BASHY_PREFS", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	const owner = `domain\app"owner,one`
	args := []string{"--app-approval-user", owner, "codex", "--mcp"}
	preview := captureStdout(t, func() {
		if got := dispatchInstallAgent(append(args, "--dry-run")); got != 0 {
			t.Fatalf("dry run returned %d", got)
		}
	})
	want := "[mcp_servers.bashy]\ncommand = \"" + fakeSelfExe + "\"\n" +
		`args = ["mcp", "serve", "--tools", "lean", "--app-approval-user", "domain\\app\"owner,one"]` + "\n"
	if preview != want {
		t.Fatalf("preview = %q, want %q", preview, want)
	}
	path := codexMCPConfigPath()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("preview changed Codex config: %v", err)
	}
	if got := dispatchInstallAgent(args); got != 0 {
		t.Fatalf("install returned %d", got)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Fatalf("fresh config = %q, err %v", data, err)
	}
	if !mcpLocalWired("codex", false) {
		t.Fatal("Codex MCP check did not recognize the reviewed stanza")
	}
	const peer = "[mcp_servers.other]\ncommand = \"custom\" # Keep this comment.\n"
	if err := os.WriteFile(path, []byte(peer), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := dispatchInstallAgent(args); got != 0 {
		t.Fatalf("install beside another MCP server returned %d", got)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != peer+"\n"+want {
		t.Fatalf("install changed a neighboring MCP server: %q, err %v", data, err)
	}
}

func TestInstallAgentCodexAppReviewManagedUpgrade(t *testing.T) {
	withFakeSelfExe(t)
	t.Setenv("BASHY_PREFS", prefsMCPFixture)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := codexMCPConfigPath()
	const before = "# Keep this model comment.\r\n[model]\r\nname = \"o3\"\r\n\r\n"
	const after = "\r\n[mcp_servers.other]\r\ncommand = \"custom\" # Keep this comment.\r\n"
	seed := before + strings.ReplaceAll(codexMCPEntry(), "\n", "\r\n") + after
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_PREFS", "")
	args := []string{"codex", "--mcp", "--app-approval-user=fixture-owner"}
	for _, attempt := range [][]string{args, args, {"codex", "--mcp"}} {
		if got := dispatchInstallAgent(attempt); got != 0 {
			t.Fatalf("install returned %d", got)
		}
	}
	want := strings.Replace(seed, codexMCPArgsLine(""), codexMCPArgsLine("fixture-owner"), 1)
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Fatalf("upgrade changed unrelated data or prefs: %q, err %v", data, err)
	}
}

func TestInstallAgentCodexAppReviewRefusesCustomConfig(t *testing.T) {
	withFakeSelfExe(t)
	t.Setenv("BASHY_PREFS", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := codexMCPConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	standard := codexMCPServerEntry()
	for name, seed := range map[string]string{
		"different command": strings.Replace(standard, fakeSelfExe, "/custom/bin/bashy", 1),
		"custom args":       strings.Replace(standard, codexMCPArgsLine(""), `args = ["mcp", "serve", "--tools", "site"]`, 1),
		"custom key":        standard + "enabled = false\n",
		"quoted section":    strings.Replace(standard, "[mcp_servers.bashy]", `[mcp_servers."bashy"]`, 1),
		"literal decoy":     "notes = '''\n" + standard + "'''\n" + strings.Replace(standard, "[mcp_servers.bashy]", `[mcp_servers."bashy"]`, 1),
		"inline server map": `mcp_servers = { other = { command = "custom" } }` + "\n",
		"another user":      strings.Replace(standard, codexMCPArgsLine(""), codexMCPArgsLine("other-owner"), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := dispatchInstallAgent([]string{"codex", "--mcp", "--app-approval-user=fixture-owner"}); got == 0 {
				t.Fatal("custom config accepted")
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != seed {
				t.Fatalf("refused install changed config: %q, err %v", data, err)
			}
		})
	}
}

func TestInstallAgentCodexAppReviewFlagScope(t *testing.T) {
	for _, args := range [][]string{
		{"opencode", "--mcp", "--app-approval-user=fixture-owner"},
		{"codex", "--app-approval-user=fixture-owner"},
		{"opencode", "--all", "--app-approval-user=fixture-owner"},
		{"codex", "--all", "--check", "--app-approval-user=fixture-owner"},
		{"codex", "--all", "--uninstall", "--app-approval-user=fixture-owner"},
		{"codex", "--all", "--project", "--app-approval-user=fixture-owner"},
		{"codex", "--mcp", "--project", "--app-approval-user=fixture-owner"},
		{"codex", "--mcp", "--uninstall", "--app-approval-user=fixture-owner"},
		{"codex", "--mcp", "--app-approval-user="},
		{"codex", "--mcp", "--app-approval-user=fixture\nowner"},
	} {
		if got := dispatchInstallAgent(args); got != 2 {
			t.Fatalf("invalid opt-in returned %d for %q", got, args)
		}
	}
}
