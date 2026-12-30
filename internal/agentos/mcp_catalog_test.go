package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
)

// leanClient serves the lean profile the way `bashy mcp serve --tools lean`
// does (catalog tools, shell tools, room card) behind an in-memory client.
func leanClient(t *testing.T) (context.Context, *mcpsdk.ClientSession) {
	t.Helper()
	opts, err := mcpOptions("", "lean")
	if err != nil {
		t.Fatal(err)
	}
	opts.Policy.Audit = func(yokemcp.Record) {}
	ctx, cs, _ := mcpFrontClient(t, opts, func(ctx context.Context, srv *mcpsdk.Server) {
		registerMCPCatalog(srv, opts, mcpRing(mcpRegisteredCommands))
		registerRoomCard(srv, roomCardForMode(false, false))
		registerMCPShells(ctx, srv, 0, 0)
	})
	return ctx, cs
}

func leanFixtures(t *testing.T) {
	dir := ringDir(t)
	writeRecord(t, fleet.Command{Name: "plain-one", Synopsis: "plain one", Exec: []string{shPath(t), "-c", "printf ring-ran"}, Effects: []string{"pure"}})
	writeRecord(t, fleet.Command{Name: "view-one", Synopsis: "view one", Script: "true", Effects: []string{"pure"}, UI: "card.html"})
	if err := os.WriteFile(filepath.Join(dir, "card.html"), []byte("<main>v</main>"), 0600); err != nil {
		t.Fatal(err)
	}
}

// Root cause pinned: the default profile advertised every registered command,
// 46 social tools and the typed tools (~183 KB); the lean profile lists the
// core tools plus the commands that declare a view, and nothing else.
func TestMCPLeanProfileListsCoreAndViewsOnly(t *testing.T) {
	leanFixtures(t)
	ctx, cs := leanClient(t)
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	want := []string{"bashy", "list_tools", "room_card_list", "room_card_read", "room_card_wait", "room_post_as_person", "run_tool", "server_info", "shell_close", "shell_exec", "shell_open", "view-one"}
	if !slices.Equal(names, want) {
		t.Fatalf("lean tools = %v, want %v", names, want)
	}
	for _, tl := range list.Tools {
		if tl.Name == "view-one" {
			if ui, _ := tl.Meta["ui"].(map[string]any); ui["resourceUri"] != "ui://bashy/view-one" {
				t.Fatalf("view-one lost its view binding: %v", tl.Meta)
			}
		}
	}
}

// The lean list must not grow back unnoticed: pin its serialized size.
func TestMCPLeanListSizeIsPinned(t *testing.T) {
	ringDir(t) // empty ring: the pin covers the core tools alone
	ctx, cs := leanClient(t)
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(list.Tools)
	if err != nil {
		t.Fatal(err)
	}
	const budget = 9 * 1024
	t.Logf("lean tools/list: %d tools, %d bytes (budget %d)", len(list.Tools), len(data), budget)
	if len(data) > budget {
		t.Fatalf("lean tools/list is %d bytes, over the %d-byte budget; the lean profile must stay lean", len(data), budget)
	}
}

func TestMCPListToolsReachesEveryCommand(t *testing.T) {
	leanFixtures(t)
	ctx, cs := leanClient(t)
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_tools"})
	if err != nil || res.IsError {
		t.Fatalf("list_tools: %v %+v", err, res)
	}
	var out yokemcp.ListToolsOutput
	data, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	has := func(name string) *yokemcp.ToolInfo {
		for i := range out.Tools {
			if out.Tools[i].Name == name {
				return &out.Tools[i]
			}
		}
		return nil
	}
	verb := mcpVerbCommands()
	if len(verb) == 0 {
		t.Fatal("no front-door verbs to check")
	}
	for _, name := range []string{"cat", "plain-one", "view-one", verb[0].Name} {
		info := has(name)
		if info == nil {
			t.Fatalf("list_tools misses %s", name)
		}
		if info.Usage != "" {
			t.Errorf("%s: listing carries usage %q; only a named lookup should", name, info.Usage)
		}
	}
	if info := has("plain-one"); info.Synopsis != "plain one" {
		t.Errorf("plain-one synopsis = %q", info.Synopsis)
	}
	// One name returns its usage.
	res, err = cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_tools", Arguments: map[string]any{"name": "cat"}})
	if err != nil || res.IsError {
		t.Fatalf("list_tools cat: %v %+v", err, res)
	}
	data, _ = json.Marshal(res.StructuredContent)
	out = yokemcp.ListToolsOutput{}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Tools) != 1 || out.Tools[0].Name != "cat" || out.Tools[0].Usage == "" {
		t.Fatalf("list_tools name=cat = %s (%v)", data, err)
	}
	res, _ = cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_tools", Arguments: map[string]any{"name": "no-such-cmd"}})
	if !res.IsError {
		t.Fatal("unknown name must be an error result")
	}
}

func TestMCPRunToolRunsRegistryVerbAndRegisteredCommands(t *testing.T) {
	leanFixtures(t)
	ctx, cs := leanClient(t)
	run := func(name string, args []string, stdin string) yokemcp.RunToolOutput {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "run_tool", Arguments: map[string]any{"name": name, "args": args, "stdin": stdin}})
		if err != nil {
			t.Fatal(err)
		}
		var out yokemcp.RunToolOutput
		data, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatalf("%s: %s: %v", name, data, err)
		}
		return out
	}
	if out := run("cat", nil, "from-stdin"); out.Stdout != "from-stdin" || out.ExitCode != 0 {
		t.Fatalf("registry cat = %+v", out)
	}
	// A registered command is not a listed tool in the lean profile, yet runs.
	if out := run("plain-one", nil, ""); out.Stdout != "ring-ran" || out.ExitCode != 0 {
		t.Fatalf("registered plain-one = %+v", out)
	}
	// A front-door verb runs through run_tool (its help is cheap and offline).
	verb := mcpVerbCommands()[0].Name
	if out := run(verb, []string{"--help"}, ""); out.ExitCode == 126 || out.Stderr == verb+": not a supported command\n" {
		t.Fatalf("verb %s = %+v", verb, out)
	}
	if out := run("no-such-cmd", nil, ""); out.ExitCode != 2 {
		t.Fatalf("unknown = %+v", out)
	}
}

// The effect policy still judges a command the lean profile does not list.
func TestMCPRunToolPolicyAppliesToRegisteredCommand(t *testing.T) {
	dir := ringDir(t)
	_ = dir
	writeRecord(t, fleet.Command{Name: "danger-one", Synopsis: "d", Exec: []string{shPath(t), "-c", "echo ran"}, Effects: []string{"priv"}})
	ctx, cs := leanClient(t)
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "run_tool", Arguments: map[string]any{"name": "danger-one"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || strings.Contains(fmt.Sprint(res.StructuredContent), "ran") {
		t.Fatalf("priv command ran without --allow: %+v", res)
	}
}

func TestGitReadCatalog(t *testing.T) {
	srv := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "catalog", Version: "test"}, nil)
	registerMCPCatalog(srv, yokemcp.Options{}, func() []yokemcp.RegisteredCommand {
		return []yokemcp.RegisteredCommand{{Name: "git", Effects: []string{"read", "cred"}, Run: func(context.Context, []string, string, string) (string, string, int) { return "ran", "", 0 }}}
	})
	st, ct := mcpsdk.NewInMemoryTransports()
	ctx := t.Context()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res := mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": "git", "args": []string{"diff"}})
	if out := mcpVerbDecode(t, res); !res.IsError || out.ExitCode != 126 || out.Stderr != "gated\n" || out.Stdout != "" {
		t.Fatalf("registered git: %+v", res)
	}
}

func TestGitReadChildEffects(t *testing.T) {
	if got := GatewayCommandEffects([]string{"git", "show"}); !slices.Contains(got, "cred") {
		t.Fatalf("child effects %v", got)
	}
}
