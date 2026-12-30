package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/coreutils/multicall"
	"github.com/qiangli/coreutils/tool"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
)

// The generic list_tools / run_tool pair lives in yoke/mcp/server.go and only
// knows the coreutils registry. bashy serves two more kinds of command: the
// front-door verbs (mcpVerbCommands) and the operator's registered ring. So
// that a lean tool list (--tools lean) still reaches all of them in one call,
// bashy replaces both tools after BuildServer with the wider ones below. The
// effect policy, gating, audit and Execute hook stay yoke's: its middleware
// already runs for a run_tool call of any name it has been told about, and
// mcpCatalogDeclare tells it (DeclareSyntheticEffects) just before each call.

// mcpCatalogEntry is one command list_tools can name and run_tool can run.
type mcpCatalogEntry struct {
	Name, Synopsis, Usage string
	Effects               []string
	// Run is nil for a coreutils registry command (dispatched in-process).
	Run func(ctx context.Context, argv []string, stdin, dir string) (string, string, int)
}

type mcpListToolsInput struct {
	Name string `json:"name,omitempty" jsonschema:"one command name: return its full usage instead of the listing"`
}

// mcpCatalog is every command, sorted by name: registry, front-door verbs and
// registered commands. A registered command shadows a verb of the same name;
// a registry command shadows both (it is what run_tool has always run).
func mcpCatalog(registry func() []yokemcp.RegisteredCommand) []mcpCatalogEntry {
	byName := map[string]mcpCatalogEntry{}
	add := func(c yokemcp.RegisteredCommand) {
		if c.Run != nil {
			byName[c.Name] = mcpCatalogEntry{Name: c.Name, Synopsis: c.Synopsis, Usage: c.Usage, Effects: slices.Clone(c.Effects), Run: c.Run}
		}
	}
	for _, c := range mcpVerbCommands() {
		add(c)
	}
	// Unknown effects require every MCP privilege. Keep this in the live
	// catalog so a pack update never creates a stale direct tool.
	for _, name := range packNames() {
		entry := packAtlasEntry()
		entry.Effects = atlas.Effects()
		add(mcpVerbCommand(name, entry))
	}
	if registry != nil {
		for _, c := range registry() {
			add(c)
		}
	}
	for _, name := range tool.Names() {
		t := tool.Lookup(name)
		if t == nil {
			continue
		}
		var effects []string
		if entry, ok := atlas.Lookup(name); ok {
			if entry.AliasOf != "" || !slices.Contains(entry.OS, runtime.GOOS) {
				continue
			}
			effects = slices.Clone(entry.Effects)
		}
		byName[name] = mcpCatalogEntry{Name: name, Synopsis: t.Synopsis, Usage: t.Usage, Effects: effects}
	}
	out := make([]mcpCatalogEntry, 0, len(byName))
	for _, e := range byName {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b mcpCatalogEntry) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func oneLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// registerMCPCatalog replaces list_tools and run_tool on srv with the
// catalog-wide versions. registry is the FULL registered ring (not the
// profile-filtered one): the lean profile advertises almost none of it.
func registerMCPCatalog(srv *mcpsdk.Server, opts yokemcp.Options, registry func() []yokemcp.RegisteredCommand) {
	srv.AddReceivingMiddleware(mcpInlineView)
	// Tell yoke's policy middleware about a non-registry command before it
	// judges the call; it only knows names it was told of.
	srv.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			if call, ok := req.(*mcpsdk.CallToolRequest); ok && method == "tools/call" && call.Params != nil && call.Params.Name == "run_tool" {
				var in yokemcp.RunToolInput
				if json.Unmarshal(call.Params.Arguments, &in) == nil && tool.Lookup(in.Name) == nil {
					if version, active := packCommand(in.Name); version != "" && !active {
						msg := missingPack(in.Name, version)
						res := mcpGatewayRefusal(msg)
						res.StructuredContent = yokemcp.RunToolOutput{ExitCode: 127, Stderr: msg}
						return res, nil
					}
					for _, e := range mcpCatalog(registry) {
						if e.Name == in.Name {
							yokemcp.DeclareSyntheticEffects(srv, e.Name, e.Effects)
							break
						}
					}
				}
			}
			return next(ctx, method, req)
		}
	})

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name: "list_tools",
		Description: "List every command this host runs (coreutils, front-door verbs, registered commands): name and one-line synopsis. " +
			"Pass name for one command's full usage. Run any of them with run_tool.",
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest, in mcpListToolsInput) (*mcpsdk.CallToolResult, yokemcp.ListToolsOutput, error) {
		out := yokemcp.ListToolsOutput{Tools: []yokemcp.ToolInfo{}}
		for _, e := range mcpCatalog(registry) {
			if in.Name != "" && e.Name != in.Name {
				continue
			}
			info := yokemcp.ToolInfo{Name: e.Name, Synopsis: oneLine(e.Synopsis)}
			if entry, ok := atlas.Lookup(e.Name); ok {
				info.Group, info.Caps = entry.Group, entry.Caps
			}
			if in.Name != "" {
				info.Usage = e.Usage
			}
			out.Tools = append(out.Tools, info)
		}
		if in.Name != "" && len(out.Tools) == 0 {
			msg := fmt.Sprintf("%s: not a supported command; call list_tools with no name for the commands this host runs", in.Name)
			return &mcpsdk.CallToolResult{IsError: true, Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: msg}}}, out, nil
		}
		return nil, out, nil
	})

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name: "run_tool",
		Description: "Run one command from list_tools: name + args (and optional stdin/dir/env/timeout_ms); " +
			"returns stdout, stderr and exit_code.",
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in yokemcp.RunToolInput) (*mcpsdk.CallToolResult, yokemcp.RunToolOutput, error) {
		fail := func(stderr string, code int) (*mcpsdk.CallToolResult, yokemcp.RunToolOutput, error) {
			out := yokemcp.RunToolOutput{Stderr: stderr, ExitCode: code}
			return &mcpsdk.CallToolResult{IsError: true, Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: stderr}}, StructuredContent: out}, out, nil
		}
		if in.TimeoutMs < 0 {
			return fail("timeout_ms must be a non-negative number of milliseconds\n", 2)
		}
		var entry *mcpCatalogEntry
		for _, e := range mcpCatalog(registry) {
			if e.Name == in.Name {
				entry = &e
				break
			}
		}
		if entry == nil {
			return fail(fmt.Sprintf("%s: not a supported command\n", in.Name), 2)
		}
		// yoke's run_tool gate reads atlas effects only, so it cannot see the
		// declared effects of a registered command: judge those here, the way
		// a direct tool is judged (a privileged effect without --allow is the
		// pull-route handoff, never an execution).
		if entry.Run != nil {
			var gated []string
			for _, effect := range atlas.NarrowEffects(append([]string{in.Name}, in.Args...), entry.Effects) {
				if (effect == "destroy" || effect == "spend" || effect == "cred" || effect == "priv") &&
					!(opts.Policy != nil && opts.Policy.Allow[effect]) && !slices.Contains(gated, effect) {
					gated = append(gated, effect)
				}
			}
			if len(gated) > 0 {
				return yokemcp.GatedResult(gated), yokemcp.RunToolOutput{Stderr: "gated\n", ExitCode: 126}, nil
			}
		}
		timeout := opts.DefaultTimeout
		if in.TimeoutMs > 0 {
			timeout = time.Duration(in.TimeoutMs) * time.Millisecond
		}
		runCtx, cancel := ctx, context.CancelFunc(func() {})
		if timeout > 0 {
			runCtx, cancel = context.WithTimeout(ctx, timeout)
		}
		defer cancel()
		type result struct {
			stdout, stderr string
			code           int
		}
		done := make(chan result, 1)
		var capOut, capErr mcpCapture
		go func() {
			if entry.Run != nil {
				stdout, stderr, code := entry.Run(runCtx, in.Args, in.Stdin, in.Dir)
				done <- result{stdout, stderr, code}
				return
			}
			rc := &tool.RunContext{Ctx: runCtx, Dir: in.Dir, Env: mcpEnvSlice(in.Env), FS: tool.NewLocalFS(),
				Stdio: tool.Stdio{In: strings.NewReader(in.Stdin), Out: &capOut, Err: &capErr}}
			code := multicall.Dispatch(rc, in.Name, in.Args)
			done <- result{capOut.String(), capErr.String(), code}
		}()
		select {
		case r := <-done:
			if timeout > 0 && runCtx.Err() == context.DeadlineExceeded {
				r.stderr += fmt.Sprintf("bashy mcp: %s timed out after %s\n", in.Name, timeout)
				r.code = yokemcp.TimeoutExitCode
			}
			return nil, yokemcp.RunToolOutput{Stdout: r.stdout, Stderr: r.stderr, ExitCode: r.code}, nil
		case <-runCtx.Done():
			// Give a cooperative command a moment to flush, then answer
			// with what it captured so far.
			var r result
			select {
			case r = <-done:
			case <-time.After(500 * time.Millisecond):
				r = result{capOut.String(), capErr.String(), 0}
			}
			if runCtx.Err() == context.DeadlineExceeded {
				r.stderr += fmt.Sprintf("bashy mcp: %s timed out after %s\n", in.Name, timeout)
				r.code = yokemcp.TimeoutExitCode
			} else {
				r.code = 1
			}
			return nil, yokemcp.RunToolOutput{Stdout: r.stdout, Stderr: r.stderr, ExitCode: r.code}, nil
		}
	})
}

// mcpCapture is a concurrency-safe buffer: a command that ignores its context
// may still be writing when the deadline returns partial output.
type mcpCapture struct {
	mu  sync.Mutex
	buf []byte
}

func (b *mcpCapture) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *mcpCapture) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func mcpEnvSlice(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}

// mcpRing adapts a registry loader to the infallible form the catalog wants;
// a failed refresh yields the empty ring (the error surfaces at serve start).
func mcpRing(load func() ([]yokemcp.RegisteredCommand, error)) func() []yokemcp.RegisteredCommand {
	return func() []yokemcp.RegisteredCommand {
		commands, _ := load()
		return commands
	}
}
