package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/userprefs"
)

func asPrefsOwner(t *testing.T) {
	t.Helper()
	for _, k := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "WEAVE_AGENT", "BASHY_INSTANCE", "BASHY_PRINCIPAL", EnvGatewayCap, EnvGatewayCaller, ask.PersonProofEnv} {
		t.Setenv(k, "")
	}
	prevDetect := principal.DetectAgentTool
	principal.DetectAgentTool = func() (string, bool) { return "", false }
	t.Cleanup(func() { principal.DetectAgentTool = prevDetect })
}

func TestPrefsFrontDoorMCPAndVisitorGate(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	asPrefsOwner(t)
	prefsDir := filepath.Join(t.TempDir(), "prefs")
	t.Setenv(userprefs.DirEnv, prefsDir)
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

	out, err := runPrefs("set", "custom_table_layout", "as a table, never a PDF", "--json")
	if err != nil {
		t.Fatalf("prefs set: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"name":"custom_table_layout"`) || !strings.Contains(out, `"how":"asked"`) {
		t.Fatalf("unexpected set output: %s", out)
	}

	// Agent-driven prefs set is marked "noted by AGENT", never "asked".
	t.Setenv("BASHY_AGENT", "claude")
	agentOut, err := runPrefs("set", "commit_style", "short imperative", "--json")
	if err != nil {
		t.Fatalf("agent prefs set: %v\n%s", err, agentOut)
	}
	if !strings.Contains(agentOut, `"how":"noticed"`) || !strings.Contains(agentOut, `"by":"claude"`) {
		t.Fatalf("agent set was not marked noticed by claude: %s", agentOut)
	}
	listText, err := runPrefs("list")
	if err != nil || !strings.Contains(listText, "noted by claude") {
		t.Fatalf("prefs list missing 'noted by claude': err=%v\n%s", err, listText)
	}
	t.Setenv("BASHY_AGENT", "")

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
		Arguments: map[string]any{"name": "prefs", "args": []string{"get", "custom_table_layout", "--json"}},
	})
	if err != nil || runRes.IsError {
		t.Fatalf("run_tool prefs get: err=%v res=%+v", err, runRes)
	}
	text := runRes.Content[0].(*mcpsdk.TextContent).Text
	if !strings.Contains(text, "as a table, never a PDF") {
		t.Fatalf("MCP prefs get missing value: %s", text)
	}

	// 3. A visitor through the gateway cannot read prefs via MCP, prefs CLI,
	//    inspect context, or SessionStart (neither values nor custom names).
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
	visitorCtx := collectContext()
	if visitorCtx.UserPrefs != nil {
		t.Fatalf("gateway visitor inspect context exposed UserPrefs: %+v", visitorCtx.UserPrefs)
	}
	visitorCtxJSON, err := json.Marshal(visitorCtx)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"custom_table_layout", "commit_style", "as a table", "short imperative"} {
		if strings.Contains(string(visitorCtxJSON), forbidden) {
			t.Fatalf("gateway visitor context JSON leaked %q:\n%s", forbidden, visitorCtxJSON)
		}
	}
	var vOut, vErr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--as", inboxTestReader}, strings.NewReader(`{"hook_event_name":"SessionStart","source":"startup"}`), &vOut, &vErr); rc != 0 {
		t.Fatalf("visitor SessionStart rc=%d stderr=%q", rc, vErr.String())
	}
	for _, forbidden := range []string{userprefs.StartMarker, "custom_table_layout", "commit_style", "as a table", "short imperative"} {
		if strings.Contains(vOut.String(), forbidden) {
			t.Fatalf("gateway visitor SessionStart leaked %q: %s", forbidden, vOut.String())
		}
	}
	t.Setenv(EnvGatewayCap, "")
	t.Setenv(EnvGatewayCaller, "")

	// 4. Same preference set once is seen by owner at SessionStart across vendor tools,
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
		if !strings.Contains(stdout.String(), "custom_table_layout") || !strings.Contains(stdout.String(), "time_zone=UTC (assumed)") {
			t.Fatalf("%s SessionStart missing prefs: %s", tc.name, stdout.String())
		}
	}

	ctxRep := collectContext()
	if ctxRep.UserPrefs == nil || len(ctxRep.UserPrefs.Entries) < 6 {
		t.Fatalf("context.UserPrefs = %+v, want well-known + custom_table_layout + commit_style", ctxRep.UserPrefs)
	}

	brief, _ := stewardBootstrapBrief(&stewardSession{Agent: "ada", Binding: "codex:gpt-5.5", SeatHeld: true, Topic: "steward.host"}, stewardStartOptions{StaleAfter: time.Hour})
	if !strings.Contains(brief, userprefs.StartMarker) || !strings.Contains(brief, "custom_table_layout") {
		t.Fatalf("stewardBootstrapBrief missing prefs:\n%s", brief)
	}

	// 5. Unreadable record: SessionStart still succeeds with a short notice.
	person, err := userprefs.HostPerson()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(person))
	prefix := strings.ToLower(person)
	if len(prefix) > 24 {
		prefix = prefix[:24]
	}
	recordPath := filepath.Join(prefsDir, prefix+"-"+hex.EncodeToString(sum[:8])+".json")
	if err := os.WriteFile(recordPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	var badOut, badErr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--as", inboxTestReader}, strings.NewReader(`{"hook_event_name":"SessionStart","source":"startup"}`), &badOut, &badErr); rc != 0 {
		t.Fatalf("unreadable prefs SessionStart rc=%d stderr=%q", rc, badErr.String())
	}
	if !strings.Contains(badOut.String(), userprefs.UnreadableNotice) {
		t.Fatalf("unreadable prefs SessionStart missing short notice: %s", badOut.String())
	}
}
