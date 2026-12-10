// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestInstallAgentJSONApprovalUserSlot covers the approval-user slot on the
// JSON MCP writers: the review user lands in the server args, the check still
// recognizes the entry, a routine reinstall keeps the opt-in, a custom entry
// is refused, and a writer without the slot refuses the flag.
func TestInstallAgentJSONApprovalUserSlot(t *testing.T) {
	for _, tc := range []struct {
		agent string
		path  func(bool) string
	}{
		{"muse", museMCPConfigPath},
		{"agy", agyMCPConfigPath},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			withFakeSelfExe(t)
			t.Setenv("BASHY_PREFS", "")
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			const owner = "fixture-owner"
			want := []string{"mcp", "serve", "--tools", "lean", "--app-approval-user", owner}

			args := func() []string {
				t.Helper()
				data, err := os.ReadFile(tc.path(false))
				if err != nil {
					t.Fatal(err)
				}
				var doc struct {
					MCPServers map[string]struct {
						Args []string `json:"args"`
					} `json:"mcpServers"`
				}
				if err := json.Unmarshal(data, &doc); err != nil {
					t.Fatalf("parse %s: %v\n%s", tc.path(false), err, data)
				}
				return doc.MCPServers[mcpServerName].Args
			}

			if got := dispatchInstallAgent([]string{"--app-approval-user", owner, tc.agent, "--mcp"}); got != 0 {
				t.Fatalf("install with approval user returned %d", got)
			}
			if got := args(); !slices.Equal(got, want) {
				t.Fatalf("args = %q, want %q", got, want)
			}
			if !mcpLocalWired(tc.agent, false) {
				t.Fatal("check did not recognize the entry carrying the approval user")
			}
			if got := dispatchInstallAgent([]string{tc.agent, "--mcp"}); got != 0 {
				t.Fatalf("routine reinstall returned %d", got)
			}
			if got := args(); !slices.Equal(got, want) {
				t.Fatalf("routine reinstall dropped the opt-in: args = %q", got)
			}

			custom := map[string]any{"mcpServers": map[string]any{mcpServerName: map[string]any{"command": "custom-server"}}}
			data, _ := json.Marshal(custom)
			if err := os.WriteFile(tc.path(false), data, 0o600); err != nil {
				t.Fatal(err)
			}
			if got := dispatchInstallAgent([]string{"--app-approval-user", owner, tc.agent, "--mcp"}); got == 0 {
				t.Fatal("approval opt-in replaced a custom server entry")
			}
			if after, _ := os.ReadFile(tc.path(false)); string(after) != string(data) {
				t.Fatalf("refused install changed the file: %s", after)
			}
		})
	}

	t.Run("writer-without-slot", func(t *testing.T) {
		withFakeSelfExe(t)
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		for name, w := range mcpWriters() {
			if w.approvalUser != nil {
				continue
			}
			if got := dispatchInstallAgent([]string{"--app-approval-user", "fixture-owner", name, "--mcp", "--dry-run"}); got != 2 {
				t.Fatalf("%s without an approval slot returned %d, want 2", name, got)
			}
			return
		}
		t.Skip("every MCP writer has an approval slot")
	})
}
