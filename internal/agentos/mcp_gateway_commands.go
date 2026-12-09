package agentos

import (
	"bytes"
	"context"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/coreutils/multicall"
	"github.com/qiangli/coreutils/tool"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
)

var gatewayRegisteredRun = func(ctx context.Context, command yokemcp.RegisteredCommand, in yokemcp.RunToolInput) (string, string, int) {
	return command.Run(ctx, in.Args, in.Stdin, in.Dir)
}

// gatewayVerbRun runs one of bashy's own verbs (sprint, todo, inbox, kb, ...)
// as `bashy VERB ARGS`, the same execution the pull route gives a run
// directive, so a vendor assistant gets one answer on either route.
var gatewayVerbRun = func(ctx context.Context, in yokemcp.RunToolInput) (string, string, int) {
	return mcpExecVerb(ctx, append([]string{in.Name}, in.Args...), in.Stdin, in.Dir)
}

// gatewayVerb reports whether name is a bashy verb run_tool should run as
// `bashy NAME`: an atlas verb that is neither an in-process tool nor one of
// the tools this server bounds to its own typed surface. The effect policy
// has already admitted the call by the time run_tool sees it.
func gatewayVerb(name string) bool {
	if name == "" || strings.HasPrefix(name, "-") || tool.Lookup(name) != nil || mcpBoundedTool(name, true) {
		return false
	}
	if _, ok := atlas.Lookup(name); !ok {
		return false
	}
	return slices.Contains(atlas.VerbNames(), name)
}

// gatewayGatedEffect returns the first effect of name (a registered command
// or an atlas verb, narrowed by its subcommand) that the effect policy gates
// behind an approval, or "" when it has none or name is unknown.
func gatewayGatedEffect(name string, args []string, commands []yokemcp.RegisteredCommand) string {
	var effects []string
	found := false
	for _, command := range commands {
		if command.Name == name {
			effects, found = command.Effects, true
			break
		}
	}
	if !found {
		entry, ok := atlas.Lookup(name)
		if !ok {
			return ""
		}
		effects = atlas.NarrowEffects(append([]string{name}, args...), entry.Effects)
	}
	for _, effect := range effects {
		switch effect {
		case atlas.EffDestroy, atlas.EffSpend, atlas.EffCred, "priv":
			return effect
		}
	}
	return ""
}

// gatewayUnknownCommand is the refusal for a name this host does not run.
// An MCP caller cannot type a CLI flag, so the fix it names is a tool call.
func gatewayUnknownCommand(name string) string {
	return "run_tool: \"" + name + "\" is not a command on this host. Call list_tools for the commands it runs, then call run_tool with one of those names and its arguments in args.\n"
}

// The generic Yoke pair dispatches the static coreutils registry. On an
// outpost the member's registered commands are also part of that pair, and
// the catalog is read for each call so a new command needs no reconnect.
// Yoke's Policy middleware still checks effects and records the call before
// either handler runs.
func registerGatewayCommandTools(srv *mcpsdk.Server) {
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "list_tools", Description: "List this host's commands, including commands registered after connection."},
		func(_ context.Context, _ *mcpsdk.CallToolRequest, _ yokemcp.ListToolsInput) (*mcpsdk.CallToolResult, yokemcp.ListToolsOutput, error) {
			infos := make([]yokemcp.ToolInfo, 0)
			seen := make(map[string]bool)
			for _, name := range tool.Names() {
				item := tool.Lookup(name)
				if item == nil {
					continue
				}
				info := yokemcp.ToolInfo{Name: item.Name, Synopsis: item.Synopsis, Usage: item.Usage}
				if entry, ok := atlas.Lookup(name); ok {
					info.Group, info.Caps = entry.Group, entry.Caps
				}
				infos = append(infos, info)
				seen[name] = true
			}
			for _, name := range atlas.VerbNames() {
				if seen[name] || !gatewayVerb(name) {
					continue
				}
				entry, _ := atlas.Lookup(name)
				infos = append(infos, yokemcp.ToolInfo{Name: name, Synopsis: synopsisOf(name), Usage: "bashy " + name + " --help", Group: entry.Group, Caps: entry.Caps})
				seen[name] = true
			}
			commands, err := mcpRegisteredCommands()
			if err != nil {
				return nil, yokemcp.ListToolsOutput{}, err
			}
			for _, command := range commands {
				if !seen[command.Name] {
					infos = append(infos, yokemcp.ToolInfo{Name: command.Name, Synopsis: command.Synopsis, Usage: command.Usage})
				}
			}
			slices.SortFunc(infos, func(a, b yokemcp.ToolInfo) int { return strings.Compare(a.Name, b.Name) })
			return nil, yokemcp.ListToolsOutput{Tools: infos}, nil
		})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "run_tool", Description: "Run one command on this host under its effect policy and audit."},
		func(ctx context.Context, _ *mcpsdk.CallToolRequest, in yokemcp.RunToolInput) (*mcpsdk.CallToolResult, yokemcp.RunToolOutput, error) {
			commands, err := mcpRegisteredCommands()
			if err != nil {
				return nil, yokemcp.RunToolOutput{}, err
			}
			// Agents write the command as they would type it: `bashy sprint
			// board`. A leading bashy names this host's own front door, so
			// run_tool runs the command after it (dots and Duet, 2026-12-09).
			// The effect policy judged the name bashy, not the command, so a
			// command with a gated effect is refused here with the direct call
			// that puts it through its approval.
			if in.Name == "bashy" && len(in.Args) > 0 && !strings.HasPrefix(in.Args[0], "-") {
				name, args := in.Args[0], in.Args[1:]
				if effect := gatewayGatedEffect(name, args, commands); effect != "" {
					return nil, yokemcp.RunToolOutput{ExitCode: 2, Stderr: "run_tool: " + name + " has the " + effect + " effect, which needs approval. Call run_tool with name \"" + name + "\" and the rest in args, so the approval applies.\n"}, nil
				}
				in.Name, in.Args = name, args
			}
			for _, command := range commands {
				if command.Name == in.Name && tool.Lookup(in.Name) == nil {
					stdout, stderr, exit := gatewayRegisteredRun(ctx, command, in)
					return nil, yokemcp.RunToolOutput{Stdout: stdout, Stderr: stderr, ExitCode: exit}, nil
				}
			}
			if gatewayVerb(in.Name) {
				stdout, stderr, exit := gatewayVerbRun(ctx, in)
				return nil, yokemcp.RunToolOutput{Stdout: stdout, Stderr: stderr, ExitCode: exit}, nil
			}
			if tool.Lookup(in.Name) == nil {
				return nil, yokemcp.RunToolOutput{Stderr: gatewayUnknownCommand(in.Name), ExitCode: 127}, nil
			}
			var out, errout bytes.Buffer
			env := make([]string, 0, len(in.Env))
			for k, v := range in.Env {
				env = append(env, k+"="+v)
			}
			rc := &tool.RunContext{Ctx: ctx, Dir: in.Dir, Env: env, FS: tool.NewLocalFS(),
				Stdio: tool.Stdio{In: strings.NewReader(in.Stdin), Out: &out, Err: &errout}}
			exit := multicall.Dispatch(rc, in.Name, in.Args)
			return nil, yokemcp.RunToolOutput{Stdout: out.String(), Stderr: errout.String(), ExitCode: exit}, nil
		})
}
