package agentos

import (
	"context"
	"fmt"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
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
	if _, ok := atlas.Lookup(name); ok {
		return slices.Contains(atlas.VerbNames(), name)
	}
	_, ok := bashyOwnedVerbAtlas[name]
	return ok || packOnly(name)
}

// gatewayEntry resolves name's classification the way bashy's own records
// do: the shared atlas first, then bashy's table of the verbs it owns. The
// gate groups and caps a call by this entry, so a bashy-owned verb is
// neither unknown to the gateway nor classified twice.
func gatewayEntry(name string) (atlas.Entry, bool) {
	if e, ok := atlas.Lookup(name); ok {
		return e, true
	}
	e, ok := bashyOwnedVerbAtlas[name]
	if !ok && packOnly(name) {
		return packAtlasEntry(), true
	}
	return e, ok
}

// gatewayVerbNames lists every name gatewayVerb may admit, shared atlas
// verbs first, then bashy's own, sorted.
func gatewayVerbNames() []string {
	names := atlas.VerbNames()
	own := make([]string, 0, len(bashyOwnedVerbAtlas))
	for name := range bashyOwnedVerbAtlas {
		if !slices.Contains(names, name) {
			own = append(own, name)
		}
	}
	own = append(own, packNames()...)
	slices.Sort(own)
	return append(names, own...)
}

// gatewayUnknownCommand is the refusal for a name this host does not run.
// An MCP caller cannot type a CLI flag, so the fix it names is a tool call.
func gatewayUnknownCommand(name string) string {
	if version, active := packCommand(name); version != "" && !active {
		return missingPack(name, version)
	}
	return "run_tool: \"" + name + "\" is not a command on this host. Call list_tools for the commands it runs, then call run_tool with one of those names and its arguments in args.\n"
}

// The generic Yoke pair dispatches the static coreutils registry. On an
// outpost the member's registered commands are also part of that pair, and
// the catalog is read for each call so a new command needs no reconnect.
// Yoke's Policy middleware still checks effects and records the call before
// either handler runs.
func registerGatewayCommandTools(srv *mcpsdk.Server, policy *yokemcp.Policy) {
	srv.AddReceivingMiddleware(gatewayGroupGate(policy))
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
			for _, name := range gatewayVerbNames() {
				if seen[name] || !gatewayVerb(name) {
					continue
				}
				entry, _ := gatewayEntry(name)
				infos = append(infos, yokemcp.ToolInfo{Name: name, Synopsis: synopsisOf(name), Usage: "bashy " + name + " --help", Group: entry.Group, Caps: entry.Caps})
				seen[name] = true
			}
			commands, err := mcpRegisteredCommands()
			if err != nil {
				return nil, yokemcp.ListToolsOutput{}, err
			}
			for _, command := range commands {
				if !seen[command.Name] && len(command.Effects) > 0 {
					infos = append(infos, yokemcp.ToolInfo{Name: command.Name, Synopsis: command.Synopsis, Usage: command.Usage})
				}
			}
			slices.SortFunc(infos, func(a, b yokemcp.ToolInfo) int { return strings.Compare(a.Name, b.Name) })
			return nil, yokemcp.ListToolsOutput{Tools: infos}, nil
		})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "run_tool", Description: "Run one command on this host under its effect policy and audit."},
		func(ctx context.Context, _ *mcpsdk.CallToolRequest, in yokemcp.RunToolInput) (*mcpsdk.CallToolResult, yokemcp.RunToolOutput, error) {
			plan, ok := ctx.Value(gatewayPlanKey{}).(*gatewayPlan)
			if !ok {
				return nil, yokemcp.RunToolOutput{}, fmt.Errorf("gateway policy unavailable; run it at the machine")
			}
			out, err := plan.run(ctx, in)
			if err == nil && plan.external(gatewayArgv(in)[0]) && gatewayNeedsNetwork(out) {
				plan.networkGated = true
			}
			return nil, out, err
		})
}
