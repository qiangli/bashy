//go:build !windows

// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallAgentVendorRoundTrip(t *testing.T) {
	for _, name := range []string{"copilot", "grok"} {
		t.Run(name, func(t *testing.T) {
			home := setupAllHome(t)
			shell := fakeAllShell(t)
			t.Setenv("GROK_HOME", "")
			t.Setenv("COPILOT_HOME", "")
			override := "BASHY_TOOL_BINARY_" + strings.ToUpper(name)
			t.Setenv(override, "")
			bin := filepath.Join(home, name)
			if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
			if !agentToolInstalled(name) {
				t.Fatal("fake CLI not found")
			}
			t.Setenv(override, bin+".missing")
			if agentToolInstalled(name) {
				t.Fatal("ignored broken override")
			}
			t.Setenv(override, bin)

			run := func(want int, args ...string) string {
				t.Helper()
				out, code := captureInstallAgentStdout(t, func() int { return dispatchInstallAgent(append([]string{name}, args...)) })
				if code != want {
					t.Fatalf("%s %v exit %d, want %d\n%s", name, args, code, want, out)
				}
				return out
			}
			base := filepath.Join(home, "."+name)
			path := filepath.Join(base, "config.toml")
			seed := "[mcp_servers.other]\ncommand = \"keep\"\n"
			events := []string{"PreToolUse"}
			if name == "copilot" {
				path = filepath.Join(base, "mcp-config.json")
				seed = `{"mcpServers":{"other":{"command":"keep"}}}`
				events = []string{"sessionStart", "userPromptSubmitted"}
			}
			if err := writeFileAtomic(path, []byte(seed)); err != nil {
				t.Fatal(err)
			}
			hook := filepath.Join(base, "hooks", "bashy-inbox.json")
			if err := writeFileAtomic(hook, []byte(`{"hooks":{"custom":[{"other":"keep"}]}}`)); err != nil {
				t.Fatal(err)
			}
			read := func(file string) string {
				t.Helper()
				b, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			run(1, "--check")
			run(0, "--dry-run")
			if read(path) != seed {
				t.Fatal("dry run wrote config")
			}
			run(0, "--yes")
			run(0, "--yes")
			run(0, "--check")
			run(0, "--json", "--check")
			if !rowNamed(t, statusEnvelope(t, shell), name).Connected {
				t.Fatal("status did not discover installed CLI")
			}
			if got := read(hook); strings.Count(got, "inbox-hook") != len(events) {
				t.Fatalf("duplicate/missing hooks: %s", got)
			}
			for _, event := range events {
				if !strings.Contains(read(hook), "--for "+event) {
					t.Fatalf("missing event: %s", event)
				}
			}
			run(0, "--uninstall")
			run(1, "--check")
			if mcpLocalWired(name, false) || skillWired(filepath.Join(base, "skills")) || strings.Contains(read(hook), "inbox-hook") || !strings.Contains(read(hook), "keep") || !strings.Contains(read(path), "keep") {
				t.Fatalf("invalid uninstall\n%s\n%s", read(path), read(hook))
			}
		})
	}
}

func TestInstallAgentCopilotHookEnvelope(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	seedHintMail(t, inboxTestReader)
	var stdout, stderr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--as", inboxTestReader, "--format", "copilot"}, strings.NewReader(`{"sessionId":"vendor"}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("hook failed: %s", stderr.String())
	}
	var out map[string]string
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || !strings.Contains(out["additionalContext"], "bashy inbox") {
		t.Fatalf("invalid copilot hook output %v: %s", err, stdout.String())
	}
}
