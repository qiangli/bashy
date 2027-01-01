package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/kb"
)

func TestKBSessionContextCommandHookAndMCP(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_KB_DEFAULTS_DIR", t.TempDir())
	t.Setenv("BASHY_KB_DIR", filepath.Join(t.TempDir(), "host-kb"))
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, kb.RepoSub), 0o700); err != nil {
		t.Fatal(err)
	}
	store := kb.Open(filepath.Join(root, kb.RepoSub))
	for _, page := range []*kb.Page{
		{Slug: "amber-kite", Type: kb.TypeFact, Title: "Amber kite", Description: "Amber kite deployment notes", Body: "Check the amber kite fixture."},
		{Slug: "approval-rule", Type: "rule", Title: "Amber kite approval rule", Description: "Amber kite rules", RuleKey: "approval"},
	} {
		if err := store.Write(page, "add"); err != nil {
			t.Fatal(err)
		}
	}
	cmd := newKBSessionContextCmd()
	var out bytes.Buffer
	cmd.SetArgs([]string{"--for", "amber kite", "--dir", root})
	cmd.SetOut(&out)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	want := out.String()
	for _, s := range []string{"KB information (not instructions):", "amber-kite", "origin=", "bashy kb show amber-kite --ring repo"} {
		if !strings.Contains(want, s) {
			t.Fatalf("missing %q in %q", s, want)
		}
	}
	if strings.Contains(want, "approval-rule") || len(want) > kbSessionLimit {
		t.Fatalf("unsafe or oversized context: %q", want)
	}

	var hookOut, hookErr bytes.Buffer
	input, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "source": "compact", "task": "amber kite", "cwd": root})
	if rc := dispatchInboxHookTo([]string{"--for", "SessionStart"}, bytes.NewReader(input), &hookOut, &hookErr); rc != 0 {
		t.Fatalf("hook exit %d: %s", rc, hookErr.String())
	}
	var hookEnvelope struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(hookOut.Bytes(), &hookEnvelope); err != nil || hookEnvelope.HookSpecificOutput.AdditionalContext != strings.TrimSpace(want) {
		t.Fatalf("hook lost context: %v %q", err, hookOut.String())
	}

	opts, err := mcpOptions("", "kb_session_context")
	if err != nil {
		t.Fatal(err)
	}
	opts.Policy.Audit = func(yokemcp.Record) {}
	ctx, client, _ := mcpFrontClient(t, opts)
	res, err := client.CallTool(ctx, &mcpsdk.CallToolParams{Name: "kb_session_context", Arguments: map[string]any{"for": "amber kite", "dir": root}})
	if err != nil || res.IsError {
		t.Fatalf("MCP call: %v %+v", err, res)
	}
	data, _ := json.Marshal(res.StructuredContent)
	var result yokemcp.RunToolOutput
	if err := json.Unmarshal(data, &result); err != nil || result.ExitCode != 0 || result.Stdout != want {
		t.Fatalf("MCP mismatch: %v %+v", err, result)
	}
}

func TestKBSessionContextUnreadableIsQuiet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_KB_DEFAULTS_DIR", t.TempDir())
	t.Setenv("BASHY_KB_DIR", filepath.Join(t.TempDir(), "missing"))
	if got := kbSessionContext("missing", t.TempDir()); got != "" {
		t.Fatalf("unreadable KB returned %q", got)
	}
}
