package agentos

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/userprefs"
)

func TestPrefsFrontDoorMCPAndVisitorGate(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	t.Setenv(userprefs.DirEnv, filepath.Join(t.TempDir(), "prefs"))
	t.Setenv("TZ", "UTC")
	t.Setenv("LANG", "en_US.UTF-8")

	// 1. Front-door Cobra command (`bashy prefs set/get/list/forget --json`).
	runPrefs := func(args ...string) (string, error) {
		t.Helper()
		cmd, _, ok := newBusFrontDoorCmd("prefs")
		if !ok {
			t.Fatal("newBusFrontDoorCmd(prefs) returned !ok")
		}
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetErr(&buf)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return buf.String(), err
	}

	out, err := runPrefs("set", "reports", "as a table, never a PDF", "--json")
	if err != nil {
		t.Fatalf("prefs set: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"name":"reports"`) || !strings.Contains(out, `"how":"asked"`) {
		t.Fatalf("unexpected set output: %s", out)
	}

	// 2. MCP catalog includes prefs (`list_tools` and `run_tool`), and runs it cleanly.
	prevExec := mcpVerbExec
	mcpVerbExec = func(_ context.Context, argv []string, stdin, dir string) (string, string, int) {
		// Strip leading binary path and invoke the real front-door prefs command.
		cmd, _, ok := newBusFrontDoorCmd("prefs")
		if !ok {
			return "", "prefs missing", 1
		}
		var stdout, stderr bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetIn(strings.NewReader(stdin))
		cmd.SetArgs(argv[2:])
		if err := cmd.Execute(); err != nil {
			return stdout.String(), stderr.String() + err.Error(), 1
		}
		return stdout.String(), stderr.String(), 0
	}
	t.Cleanup(func() { mcpVerbExec = prevExec })

	opts := yokemcp.Options{DefaultTimeout: 5 * time.Second}
	ctx, cs, _ := mcpFrontClient(t, opts, func(_ context.Context, srv *mcpsdk.Server) {
		registerMCPCatalog(srv, opts, nil)
	})

	toolsRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "list_tools",
		Arguments: map[string]any{"name": "prefs"},
	})
	if err != nil || toolsRes.IsError {
		t.Fatalf("list_tools prefs: err=%v res=%+v", err, toolsRes)
	}
	runRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "run_tool",
		Arguments: map[string]any{"name": "prefs", "args": []string{"get", "reports", "--json"}},
	})
	if err != nil || runRes.IsError {
		t.Fatalf("run_tool prefs get: err=%v res=%+v", err, runRes)
	}
	text := runRes.Content[0].(*mcpsdk.TextContent).Text
	if !strings.Contains(text, "as a table, never a PDF") {
		t.Fatalf("MCP prefs get missing value: %s", text)
	}

	// 3. A visitor cannot read or write the record (both via mcpCallerGate and gateway cap).
	_, visitorCS, _ := mcpFrontClient(t, opts, func(_ context.Context, srv *mcpsdk.Server) {
		registerMCPCatalog(srv, opts, nil)
		srv.AddReceivingMiddleware(mcpCallerGate(true, func(*mcpsdk.CallToolRequest) string { return "visitor" }))
	})
	visitorRes, err := visitorCS.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "run_tool",
		Arguments: map[string]any{"name": "prefs", "args": []string{"list", "--json"}},
	})
	if err != nil {
		t.Fatalf("visitor call returned protocol error: %v", err)
	}
	if !visitorRes.IsError || !strings.Contains(visitorRes.Content[0].(*mcpsdk.TextContent).Text, "owner-only") {
		t.Fatalf("visitor was not refused: %+v", visitorRes)
	}

	t.Setenv(EnvGatewayCap, "read")
	t.Setenv(EnvGatewayCaller, "visitor@example.test")
	if _, err := runPrefs("list", "--json"); err == nil || !strings.Contains(err.Error(), "cannot be accessed") {
		t.Fatalf("gateway visitor was not refused by prefs command: err=%v", err)
	}
	t.Setenv(EnvGatewayCap, "")
	t.Setenv(EnvGatewayCaller, "")

	// 4. Same preference set once is seen at SessionStart by multiple vendor tools,
	//    in `bashy inspect context --json`, and in `stewardBootstrapBrief`.
	for _, tc := range []struct {
		name   string
		format string
		stdin  string
	}{
		{"claude", inboxHookFormatAdditionalContext, `{"hook_event_name":"SessionStart","source":"startup","session_id":"c1"}`},
		{"codex", inboxHookFormatAdditionalContext, `{"hook_event_name":"SessionStart","source":"startup","session_id":"x1"}`},
		{"agy", inboxHookFormatInjectSteps, `{"hookEventName":"SessionStart","source":"startup","sessionId":"a1"}`},
	} {
		var stdout, stderr bytes.Buffer
		args := []string{"--as", inboxTestReader}
		if tc.format != inboxHookFormatAdditionalContext {
			args = append(args, "--format", tc.format)
		}
		if rc := dispatchInboxHookTo(args, strings.NewReader(tc.stdin), &stdout, &stderr); rc != 0 {
			t.Fatalf("%s hook rc=%d stderr=%q", tc.name, rc, stderr.String())
		}
		if !strings.Contains(stdout.String(), "reports") || !strings.Contains(stdout.String(), "time_zone=UTC (assumed)") {
			t.Fatalf("%s SessionStart missing prefs: %s", tc.name, stdout.String())
		}
	}

	ctxRep := collectContext()
	if ctxRep.UserPrefs == nil || len(ctxRep.UserPrefs.Entries) < 5 {
		t.Fatalf("context.UserPrefs = %+v, want well-known + reports", ctxRep.UserPrefs)
	}

	brief, _ := stewardBootstrapBrief(&stewardSession{Agent: "ada", Binding: "codex:gpt-5.5", SeatHeld: true, Topic: "steward.host"}, stewardStartOptions{StaleAfter: time.Hour})
	if !strings.Contains(brief, userprefs.StartMarker) || !strings.Contains(brief, "reports") {
		t.Fatalf("stewardBootstrapBrief missing prefs:\n%s", brief)
	}
}
