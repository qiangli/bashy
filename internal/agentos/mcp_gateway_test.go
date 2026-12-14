package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/qiangli/bashy/internal/gatewaypolicy"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/dag"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/policy/advice"
	"github.com/qiangli/yoke/pkg/weave"
)

// mcpGatewayTransport signs like outpost and forwards the master's gateway
// headers; an empty value omits that header.
type mcpGatewayTransport struct{ taskID, key string }

func (g mcpGatewayTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	mcpSignedRequest(r, mcpFixtureKey)
	if g.taskID != "" {
		r.Header.Set(mcpGatewayTaskHeader, g.taskID)
	}
	if g.key != "" {
		r.Header.Set(mcpGatewayKeyHeader, g.key)
	}
	return http.DefaultTransport.RoundTrip(r)
}

// mcpOutpostGatewayServer serves what `bashy mcp serve --outpost` serves:
// signed loopback HTTP with the gateway claim hook.
func mcpOutpostGatewayServer(t *testing.T, allow string) (context.Context, func(mcpGatewayTransport) *mcpsdk.ClientSession) {
	t.Helper()
	return mcpOutpostGatewayServerAudited(t, allow, nil)
}

func mcpOutpostGatewayServerAudited(t *testing.T, allow string, audit func(yokemcp.Record)) (context.Context, func(mcpGatewayTransport) *mcpsdk.ClientSession) {
	t.Helper()
	ringDir(t)
	mcpFixtureConfig(t)
	t.Setenv("BASHY_HOME", t.TempDir())
	opts := mcpVerbOptions(t, allow, "all")
	if audit != nil {
		opts.Policy.Audit = audit
	}
	configureMCPOutpost(&opts)
	srv, err := yokemcp.BuildServer("bashy", "test", opts)
	if err != nil {
		t.Fatal(err)
	}
	registerGatewayCommandTools(srv, opts.Policy)
	registerGatewayAppsTools(srv)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	watchMCPRegistered(ctx, srv, opts, 10*time.Millisecond)
	addr, stop, err := yokemcp.ServeHTTPServerWithAuth(ctx, srv, "127.0.0.1:0", mcpOutpostAuthenticate)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	return ctx, func(tr mcpGatewayTransport) *mcpsdk.ClientSession {
		cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx,
			&mcpsdk.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp", HTTPClient: &http.Client{Transport: tr}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		return cs
	}
}

func TestGatewayAppsTypedJSONAndGate(t *testing.T) {
	old := gatewayAppsRun
	t.Cleanup(func() { gatewayAppsRun = old })
	var calls [][]string
	gatewayAppsRun = func(_ context.Context, args []string) (string, string, int) {
		calls = append(calls, slices.Clone(args))
		if (args[0] == "add" || args[0] == "build") && !slices.Contains(args, "--dry-run") {
			return `{"schema":"bashy-app-action-v1","status":"gated","digest":"digest-1","approval_id":"ask-1","approval":"ask-1"}` + "\n", "", 0
		}
		return `{"schema_version":"fixture","items":[1, 2]}` + "\n", "", 0
	}
	ctx, connect := mcpOutpostGatewayServer(t, "")
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{gatewayAppsDiscover, map[string]any{"need": "calendar", "max": 3, "dry_run": true}},
		{gatewayAppsHostList, map[string]any{}},
		{gatewayAppsAdd, map[string]any{"name": "Aspen", "dry_run": true}},
		{gatewayAppsBuild, map[string]any{"name": "Aspen", "dry_run": true}},
	} {
		cs := connect(mcpGatewayTransport{taskID: tc.name, key: tc.name})
		res := mcpSessionCall(t, ctx, cs, tc.name, tc.args)
		if res.IsError || len(res.Content) != 1 || res.Content[0].(*mcpsdk.TextContent).Text != `{"schema_version":"fixture","items":[1, 2]}`+"\n" {
			t.Fatalf("%s changed script JSON: %+v", tc.name, res)
		}
	}
	if len(calls) != 4 || !slices.Equal(calls[0], []string{"discover", "--max", "3", "--dry-run", "--json", "--", "calendar"}) ||
		!slices.Equal(calls[1], []string{"list", "--json"}) ||
		!slices.Equal(calls[2], []string{"add", "--dry-run", "--json", "--", "Aspen"}) ||
		!slices.Equal(calls[3], []string{"build", "--dry-run", "--json", "--", "Aspen"}) {
		t.Fatalf("script argv: %v", calls)
	}
	for i, name := range []string{gatewayAppsAdd, gatewayAppsBuild} {
		key := name + "-gate"
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: key, key: key}), name, map[string]any{"name": "Aspen"})
		if mcpGatedDecode(t, res).State != yokemcp.GatedState || len(calls) != 5+i {
			t.Fatalf("%s executed before approval: %+v", name, res)
		}
		if res.Content[0].(*mcpsdk.TextContent).Text != `{"schema":"bashy-app-action-v1","status":"gated","digest":"digest-1","approval_id":"ask-1","approval":"ask-1"}`+"\n" {
			t.Fatalf("%s changed the approval JSON: %+v", name, res)
		}
		if _, err := weave.GatewayTaskOnHost(key); err == nil {
			t.Fatalf("%s claimed a gated key", name)
		}
	}
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: "bad", key: "bad"}), gatewayAppsAdd, map[string]any{"name": ""})
	if !res.IsError || len(calls) != 6 {
		t.Fatalf("refused call executed: %+v", res)
	}
	if _, err := weave.GatewayTaskOnHost("bad"); err == nil {
		t.Fatal("refused call claimed a key")
	}
}

func TestGatewayAppsPassesEstimateInMachineAnswer(t *testing.T) {
	old := gatewayAppsRun
	t.Cleanup(func() { gatewayAppsRun = old })
	want := `{"schema":"bashy-app-action-v1","estimate":{"status":"estimated","median_ms":120,"p90_ms":900},"actual_ms":140}` + "\n"
	gatewayAppsRun = func(_ context.Context, _ []string) (string, string, int) { return want, "", 0 }
	ctx, connect := mcpOutpostGatewayServer(t, "")
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{gatewayAppsDiscover, map[string]any{"need": "calendar"}},
		{gatewayAppsBuild, map[string]any{"name": "Aspen", "dry_run": true}},
	} {
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: tc.name, key: tc.name}), tc.name, tc.args)
		if res.IsError || res.Content[0].(*mcpsdk.TextContent).Text != want {
			t.Fatalf("%s estimate changed: %+v", tc.name, res)
		}
	}
}

func TestGatewayAppsRejectsFlagValues(t *testing.T) {
	old := gatewayAppsRun
	t.Cleanup(func() { gatewayAppsRun = old })
	calls := 0
	gatewayAppsRun = func(context.Context, []string) (string, string, int) {
		calls++
		return `{}`, "", 0
	}
	ctx, connect := mcpOutpostGatewayServer(t, "")
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{gatewayAppsDiscover, map[string]any{"need": "--json"}},
		{gatewayAppsAdd, map[string]any{"name": "--json"}},
		{gatewayAppsBuild, map[string]any{"name": "-bad"}},
	} {
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: tc.tool, key: tc.tool}), tc.tool, tc.args)
		if !res.IsError || calls != 0 {
			t.Fatalf("%s accepted flag value: %+v", tc.tool, res)
		}
	}
}

func TestGatewayAppsApprovedRetryExecutesOnce(t *testing.T) {
	old := gatewayAppsRun
	t.Cleanup(func() { gatewayAppsRun = old })
	approved := false
	var calls []string
	gatewayAppsRun = func(_ context.Context, args []string) (string, string, int) {
		calls = append(calls, args[0])
		if !approved {
			return `{"schema":"bashy-app-action-v1","status":"gated","approval":"ask-1","digest":"digest-1"}`, "", 0
		}
		return `{"schema":"bashy-app-action-v1","status":"connected","digest":"digest-1"}`, "", 0
	}
	ctx, connect := mcpOutpostGatewayServer(t, "")
	for _, name := range []string{gatewayAppsAdd, gatewayAppsBuild} {
		key := name + "-approved"
		cs := connect(mcpGatewayTransport{taskID: key, key: key})
		args := map[string]any{"name": "Aspen"}
		if got := mcpSessionCall(t, ctx, cs, name, args); mcpGatedDecode(t, got).State != yokemcp.GatedState {
			t.Fatalf("%s: pending answer: %+v", name, got)
		}
		if _, err := weave.GatewayTaskOnHost(key); err == nil {
			t.Fatalf("%s claimed pending key", name)
		}
		approved = true // fake the person's digest-bound approval on the host
		first := mcpSessionCall(t, ctx, cs, name, args)
		second := mcpSessionCall(t, ctx, cs, name, args)
		if first.IsError || second.IsError || len(first.Content) != 1 ||
			first.Content[0].(*mcpsdk.TextContent).Text != second.Content[0].(*mcpsdk.TextContent).Text ||
			first.Content[0].(*mcpsdk.TextContent).Text != `{"schema":"bashy-app-action-v1","status":"connected","digest":"digest-1"}` {
			t.Fatalf("%s: approved reply or replay: %+v %+v", name, first, second)
		}
		approved = false
	}
	if !slices.Equal(calls, []string{"add", "add", "build", "build"}) {
		t.Fatalf("apps script called more than once after approval: %v", calls)
	}
}

func TestGatewayRunToolFindsCommandRegisteredAfterConnect(t *testing.T) {
	old := gatewayRegisteredRun
	t.Cleanup(func() { gatewayRegisteredRun = old })
	calls := 0
	gatewayRegisteredRun = func(_ context.Context, command yokemcp.RegisteredCommand, in yokemcp.RunToolInput) (string, string, int) {
		if command.Name != "gateway-new-command" || !slices.Equal(in.Args, []string{"hi"}) {
			t.Fatalf("wrong registered command: %s %v", command.Name, in.Args)
		}
		calls++
		return "late command", "", 0
	}
	ctx, connect := mcpOutpostGatewayServer(t, "")
	cs := connect(mcpGatewayTransport{taskID: "new-task", key: "new-key"})
	writeRecord(t, fleet.Command{Name: "gateway-new-command", Synopsis: "fixture", Exec: []string{"bashy", "--version"}, Effects: []string{"pure"}})
	deadline := time.Now().Add(3 * time.Second)
	for {
		listed, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(listed.Tools, func(tool *mcpsdk.Tool) bool { return tool.Name == "gateway-new-command" }) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("registered command did not enter the live server")
		}
		time.Sleep(10 * time.Millisecond)
	}
	listed := mcpSessionCall(t, ctx, cs, "list_tools", map[string]any{})
	listedRaw, err := json.Marshal(listed.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var inventory yokemcp.ListToolsOutput
	if err := json.Unmarshal(listedRaw, &inventory); err != nil || !slices.ContainsFunc(inventory.Tools, func(info yokemcp.ToolInfo) bool { return info.Name == "gateway-new-command" }) {
		t.Fatalf("member command missing from list_tools: %s %v", listedRaw, err)
	}
	res := mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": "gateway-new-command", "args": []string{"hi"}})
	if res.IsError || calls != 1 {
		t.Fatalf("late command unavailable: %+v calls=%d", res, calls)
	}
	var out yokemcp.RunToolOutput
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Stdout != "late command" {
		t.Fatalf("late command output: %+v %v", out, err)
	}
}

func TestMCPOutpostGatewayHeadersRequired(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	for _, tr := range []mcpGatewayTransport{{}, {taskID: "task"}, {key: "key"}} {
		cs := connect(tr)
		result := mcpSessionCall(t, ctx, cs, "sprint", map[string]any{"args": []string{"--help"}})
		if !result.IsError || got.Calls != 0 {
			t.Fatalf("headers %+v: executed=%d result=%+v", tr, got.Calls, result)
		}
		result = mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": "echo", "args": []string{"hi"}})
		if !result.IsError {
			t.Fatalf("headers %+v: run_tool not refused: %+v", tr, result)
		}
		// Discovery does not execute and needs no gateway identity.
		if _, err := cs.ListTools(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMCPOutpostGatewayDuplicateKeyExecutesOnce(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	tr := mcpGatewayTransport{taskID: "task-1", key: "key-1"}
	first := mcpVerbDecode(t, mcpSessionCall(t, ctx, connect(tr), "sprint", map[string]any{"args": []string{"--help"}}))
	// A retried sync call (a new satellite connection) with the same key.
	second := mcpVerbDecode(t, mcpSessionCall(t, ctx, connect(tr), "sprint", map[string]any{"args": []string{"--help"}}))
	if got.Calls != 1 {
		t.Fatalf("executed %d times", got.Calls)
	}
	if first != second || first.Stdout != "canned stdout" || first.ExitCode != 7 {
		t.Fatalf("replay differs: %+v vs %+v", first, second)
	}
	task, err := weave.GatewayTaskOnHost("key-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.TaskID != "task-1" || task.State != "failed" || !task.HasResult || task.Exit != 7 || task.Text != "canned stdoutcanned stderr" || !task.Verified {
		t.Fatalf("host record: %+v", task)
	}
}

// A gated call answers before the claim, so the pull route can still claim
// the key and own the approval.
func TestMCPOutpostGatewayGatedDoesNotClaim(t *testing.T) {
	fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	name := mcpPrivilegedVerb(t)
	result := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: "task-g", key: "key-g"}), name, map[string]any{"args": []string{"--help"}})
	if gated := mcpGatedDecode(t, result); gated.State != yokemcp.GatedState {
		t.Fatalf("not gated: %+v", gated)
	}
	if _, err := weave.GatewayTaskOnHost("key-g"); err == nil {
		t.Fatal("gated call claimed the key")
	}
}

func TestMCPOutpostGatewayEffectGrantStillRequiresApproval(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "destroy,spend,cred")
	name := mcpPrivilegedVerb(t)
	tr := mcpGatewayTransport{taskID: "task-risk", key: "key-risk"}
	result := mcpSessionCall(t, ctx, connect(tr), name, map[string]any{"args": []string{"--help"}})
	if gated := mcpGatedDecode(t, result); gated.State != yokemcp.GatedState || got.Calls != 0 {
		t.Fatalf("gated=%+v executed=%d", gated, got.Calls)
	}
	if _, err := weave.GatewayTaskOnHost(tr.key); err == nil {
		t.Fatal("call awaiting approval claimed the pull route's key")
	}
}

func mcpPrivilegedVerb(t *testing.T) string {
	t.Helper()
	for _, command := range mcpVerbCommands() {
		if slices.Contains(command.OS, runtime.GOOS) && (slices.Contains(command.Effects, "destroy") || slices.Contains(command.Effects, "spend")) {
			return command.Name
		}
	}
	t.Fatal("no privileged verb fixture")
	return ""
}

// A vendor assistant reaches bashy's own verbs through run_tool on the sync
// route (dots, 2026-12-09: run_tool sprint exited 2 with a CLI-only hint).
func TestGatewayRunToolRunsBashyVerb(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	cs := connect(mcpGatewayTransport{taskID: "task-verb", key: "key-verb"})
	listed := mcpSessionCall(t, ctx, cs, "list_tools", map[string]any{})
	raw, err := json.Marshal(listed.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var inventory yokemcp.ListToolsOutput
	if err := json.Unmarshal(raw, &inventory); err != nil || !slices.ContainsFunc(inventory.Tools, func(info yokemcp.ToolInfo) bool { return info.Name == "sprint" }) {
		t.Fatalf("sprint missing from list_tools: %v", err)
	}
	res := mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": "sprint", "args": []string{"board"}})
	raw, err = json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out yokemcp.RunToolOutput
	if err := json.Unmarshal(raw, &out); err != nil || out.Stdout != "canned stdout" || out.ExitCode != 7 {
		t.Fatalf("run_tool sprint: %+v %v (%+v)", out, err, res)
	}
	if got.Calls != 1 || len(got.Argv) < 2 || !slices.Equal(got.Argv[len(got.Argv)-2:], []string{"sprint", "board"}) {
		t.Fatalf("verb argv %v calls %d", got.Argv, got.Calls)
	}
}

func TestGatewayRunToolPrivilegedVerbStillGates(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	name := mcpPrivilegedVerb(t)
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: "task-rg", key: "key-rg"}), "run_tool", map[string]any{"name": name, "args": []string{"--help"}})
	if gated := mcpGatedDecode(t, res); gated.State != yokemcp.GatedState || got.Calls != 0 {
		t.Fatalf("run_tool %s: gated=%+v executed=%d", name, gated, got.Calls)
	}
}

func TestGatewayRunToolUnknownNamesListTools(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: "task-u", key: "key-u"}), "run_tool", map[string]any{"name": "--list"})
	raw, _ := json.Marshal(res)
	if got.Calls != 0 || !strings.Contains(string(raw), "list_tools") {
		t.Fatalf("unknown name refusal does not name list_tools: %s", raw)
	}
}

// An agent that writes run_tool bashy sprint board gets the verb run, not
// "bashy is not a command on this host" (dots and Duet, 2026-12-09).
func TestGatewayRunToolAcceptsLeadingBashy(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: "task-lb", key: "key-lb"}), "run_tool", map[string]any{"name": "bashy", "args": []string{"sprint", "board"}})
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out yokemcp.RunToolOutput
	if err := json.Unmarshal(raw, &out); err != nil || out.Stdout != "canned stdout" {
		t.Fatalf("run_tool bashy sprint board: %+v %v (%+v)", out, err, res)
	}
	if got.Calls != 1 || len(got.Argv) < 2 || !slices.Equal(got.Argv[len(got.Argv)-2:], []string{"sprint", "board"}) {
		t.Fatalf("verb argv %v calls %d", got.Argv, got.Calls)
	}
}

// A leading bashy must not carry a gated command past the effect policy,
// which judged the name bashy.
func TestGatewayRunToolLeadingBashyKeepsTheGate(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{taskID: "task-lbg", key: "key-lbg"}), "run_tool", map[string]any{"name": "bashy", "args": []string{"secret", "show", "X"}})
	raw, _ := json.Marshal(res)
	if got.Calls != 0 || !strings.Contains(string(raw), "run it at the machine") {
		t.Fatalf("run_tool bashy secret ran or did not name the machine: calls=%d %s", got.Calls, raw)
	}
}

func TestGatewayRunToolGroupPolicy(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "destroy")
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	dst := filepath.Join(dir, "destination")
	if err := os.WriteFile(src, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	prog := "gateway-path-fixture"
	if err := os.WriteFile(filepath.Join(dir, prog), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, tc := range []struct {
		name    string
		args    []string
		exit    int
		message string
	}{
		{"rm", []string{src}, 126, "run it at the machine"},
		{"bashy", []string{"rm", src}, 126, "run it at the machine"},
		{prog, nil, 127, "list_tools"},
	} {
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{tc.name, tc.name}), "run_tool", map[string]any{"name": tc.name, "args": append([]string{}, tc.args...)})
		out := mcpVerbDecode(t, res)
		if !res.IsError || out.ExitCode != tc.exit || !strings.Contains(out.Stderr, tc.message) {
			t.Errorf("%s: %+v", tc.name, out)
		}
	}
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"copy", "copy"}), "run_tool", map[string]any{"name": "cp", "args": []string{src, dst}})
	if g := mcpGatedDecode(t, res); g.State != yokemcp.GatedState || !slices.Contains(g.Effects, "write") {
		t.Fatalf("copy: %+v", res)
	}
	if _, err := weave.GatewayTaskOnHost("copy"); err == nil {
		t.Fatal("copy claimed pull approval key")
	}
	if b, err := os.ReadFile(src); err != nil || string(b) != "original" {
		t.Fatalf("source: %q %v", b, err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("destination: %v", err)
	}
}

func TestLocalMCPRunToolRmStillHonorsGrant(t *testing.T) {
	ringDir(t)
	ctx, cs, _ := mcpFrontClient(t, mcpVerbOptions(t, "destroy", "all"))
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	res := mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": "rm", "args": []string{file}})
	if out := mcpVerbDecode(t, res); res.IsError || out.ExitCode != 0 {
		t.Fatalf("local rm: %+v", res)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("local rm: %v", err)
	}
}

func TestGatewayRunToolAuditAndLiteralArgs(t *testing.T) {
	var records []yokemcp.Record
	ctx, connect := mcpOutpostGatewayServerAudited(t, "", func(r yokemcp.Record) {
		if r.Tool == "gateway" {
			records = append(records, r)
		}
	})
	old := gatewayVerbRun
	t.Cleanup(func() { gatewayVerbRun = old })
	gatewayVerbRun = func(ctx context.Context, in yokemcp.RunToolInput) (string, string, int) {
		if _, ok := advice.CapFrom(ctx); !ok {
			t.Error("verb dispatched without a cap")
		}
		if in.Name != "todo" || !slices.Equal(in.Args, []string{"add", "one $(uname) * ' ; |"}) {
			t.Errorf("verb argv: %s %q", in.Name, in.Args)
		}
		return "added", "", 0
	}
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"todo", "todo"}), "run_tool", map[string]any{"name": "todo", "args": []string{"add", "one $(uname) * ' ; |"}})
	if out := mcpVerbDecode(t, res); out.Stdout != "added" || out.ExitCode != 0 || len(records) != 1 || records[0].Command != "todo" || !records[0].Allowed {
		t.Fatalf("response %+v audit %+v", res, records)
	}
}

func TestGatewayRunToolHostOverride(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	dir := filepath.Join(os.Getenv("BASHY_HOME"), "defaults")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Override a legacy privileged effect to exercise both group precedence
	// and the real outpost middleware ordering. rm operates on a temp file.
	if err := os.WriteFile(filepath.Join(dir, "gateway-groups.yaml"), []byte("names:\n  audit: [rm]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0600); err != nil {
		t.Fatal(err)
	}
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"override", "override"}), "run_tool", map[string]any{"name": "rm", "args": []string{f}})
	if out := mcpVerbDecode(t, res); res.IsError || out.ExitCode != 0 {
		t.Fatalf("override: %+v", res)
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatalf("override did not execute: %v", err)
	}
}

func TestGatewayRunToolRegisteredExecutable(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const name = "gateway-test-executable"
	writeRecord(t, fleet.Command{Name: name, Synopsis: "registered fixture", Exec: []string{self, "-test.run=^TestGatewayRegisteredChild$", "--"}, Env: []string{"BASHY_GATEWAY_TEST_CHILD=1"}, Effects: []string{"pure"}})
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"registered", "registered"}), "run_tool", map[string]any{"name": name, "args": []string{"one $(uname) * ' ; |", ""}})
	if out := mcpVerbDecode(t, res); res.IsError || out.ExitCode != 0 || !strings.Contains(out.Stdout, "registered argv OK") {
		t.Fatalf("registered executable: %+v", res)
	}
}

func TestGatewayRegisteredChild(t *testing.T) {
	if os.Getenv("BASHY_GATEWAY_TEST_CHILD") == "" {
		return
	}
	if !slices.Equal(os.Args[len(os.Args)-2:], []string{"one $(uname) * ' ; |", ""}) || os.Getenv("PATH") != "" {
		t.Fatalf("argv %q PATH %q", os.Args, os.Getenv("PATH"))
	}
	fmt.Println("registered argv OK")
}

// A compound AST is host-owned. Caller arguments enter only as literal
// words. Every external leaf in a function, pipe or subshell hits the ring.
func TestGatewayRunnerCompoundLeaves(t *testing.T) {
	ringDir(t)
	t.Setenv("BASHY_HOME", t.TempDir())
	p, err := loadGatewayPlan()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{`f() { bashy rm "$1"; }; f "$1"`, `(bashy rm "$1")`, `echo data | bashy rm "$1"`} {
		f, err := syntax.NewParser().Parse(strings.NewReader(src), "fixture")
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		// Include destroy in the outer effect ceiling so this exercises the
		// independent never group, including when the caller has a broader cap.
		cap, err := advice.ParseCap("read,write,destroy")
		if err != nil {
			t.Fatal(err)
		}
		runner, err := interp.New(interp.StdIO(nil, io.Discard, &stderr), interp.Params("--", path), interp.Env(expand.ListEnviron("PATH=")), interp.ExecHandlers(dag.CapExecHandler(), p.dispatch(yokemcp.RunToolInput{})))
		if err != nil {
			t.Fatal(err)
		}
		err = runner.Run(advice.WithCap(context.Background(), cap), f)
		if status, ok := interp.IsExitStatus(err); !ok || status != 126 || !strings.Contains(stderr.String(), "run it at the machine") {
			t.Errorf("compound %q: %v %q", src, err, stderr.String())
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}

// today is the person's daily surface: from a gateway call it runs logged,
// not behind an approval, and a child it starts finds bashy with no PATH.
func TestGatewayTodayAuditedAndChildFindsBashy(t *testing.T) {
	table, err := gatewaypolicy.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := table.Group("today", []string{"read", "write", "exec", "net"}); got != "audit" {
		t.Fatalf("today group = %q", got)
	}
	env := gatewayChildEnv(nil)
	self, exe := "", ""
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "BASHY_SELF":
			self = v
		case "BASHY_EXE":
			exe = v
		case "PATH":
			t.Fatalf("child env keeps PATH: %s", kv)
		}
	}
	if self == "" || self != exe {
		t.Fatalf("child env BASHY_SELF=%q BASHY_EXE=%q", self, exe)
	}
}

func TestGatewaySyncCopyApproval(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	dir := t.TempDir()
	for _, changed := range []bool{false, true} {
		key := fmt.Sprintf("copy-%t", changed)
		src, dst := "A", key
		if err := os.WriteFile(filepath.Join(dir, src), []byte("first"), 0600); err != nil {
			t.Fatal(err)
		}
		result := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), "run_tool", map[string]any{"name": "cp", "args": []string{src, dst}, "dir": dir})
		data, _ := json.Marshal(result.StructuredContent)
		var plan gatewayDescription
		if err := json.Unmarshal(data, &plan); err != nil || plan.Digest == "" || !strings.Contains(plan.Plan, "copy from") || !strings.Contains(plan.Plan, dst) {
			t.Fatalf("missing copy plan: %s", data)
		}
		if _, err := os.Stat(filepath.Join(dir, dst)); !os.IsNotExist(err) {
			t.Fatal("copy ran during preview")
		}
		if changed {
			if err := os.WriteFile(filepath.Join(dir, src), []byte("other"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		var out, errout bytes.Buffer
		code := dispatchGateway(ctx, []string{"run", "--caller", "member", "--task", key, "--key", key, "--approved-plan", plan.Digest, "--", "cp", src, dst}, &out, &errout)
		copied, err := os.ReadFile(filepath.Join(dir, dst))
		if changed {
			if code != 126 || !strings.Contains(errout.String(), "the plan changed; ask again") || !os.IsNotExist(err) {
				t.Fatalf("changed: %d %q %v", code, &errout, err)
			}
		} else if code != 0 || err != nil || string(copied) != "first" {
			t.Fatalf("approved: %d %q %v", code, &errout, err)
		}
	}
}

func TestGatewayInlineUIRequiresCommandApproval(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	verb := fakeMCPVerb(t)
	for _, tool := range []string{"ui", "run_tool"} {
		args := map[string]any{"args": []string{"-c", "echo inline", "--json"}}
		if tool == "run_tool" {
			args["name"] = "ui"
		}
		key := "inline-" + tool
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), tool, args)
		if g := mcpGatedDecode(t, res); g.State != yokemcp.GatedState || !slices.Contains(g.Effects, "exec") {
			t.Fatalf("expected approval for %s: %+v", tool, res)
		}
		if _, err := weave.GatewayTaskOnHost(key); err == nil || verb.Calls != 0 {
			t.Fatalf("%s executed or claimed the approval key", tool)
		}
	}
}
