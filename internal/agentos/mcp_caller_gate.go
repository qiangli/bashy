package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
)

// These names designate built-in handlers on the identity-carrying servers.
// Registry commands can declare their own effects and schemas, so neither
// their annotations nor their argument schemas establish that they are bounded.
func mcpBoundedTool(name string, outpost bool) bool {
	switch name {
	case "list_tools", "server_info", "room_card_list", "room_card_read",
		"room_card_wait", "room_post_as_person", "agent", "llm", "offer_ledger", "offer_usage_totals":
		return true
	}
	if isSocialMCPTool(name) {
		return true
	}
	if !outpost {
		return false
	}
	switch name {
	case "db_lifecycle", "kb_search", "kb_session_context", "kb_memory", "kb_memory_retrieve", "kb_memory_index_sync", "kb_memory_maintain":
		return true
	}
	_, shape := atlas.LookupTypedTool(name)
	_, chat := gatewayChatEffects[name]
	_, room := gatewayRoomEffects[name]
	_, contacts := gatewayContactEffects[name]
	_, apps := gatewayAppsEffects[name]
	return shape || chat || room || contacts || apps
}

func mcpCallerGate(outpost bool, relation func(*mcpsdk.CallToolRequest) string) mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			call, ok := req.(*mcpsdk.CallToolRequest)
			if method != "tools/call" || !ok || call.Params == nil || mcpBoundedTool(call.Params.Name, outpost) {
				return next(ctx, method, req)
			}
			tier := relation(call)
			if tier == siteTierOwner {
				return next(ctx, method, req)
			}
			status := "not a member"
			if tier == siteTierMember {
				status = "a member"
			}
			step := "Ask the owner to run it."
			if outpost && call.Params.Name == "run_tool" {
				var in yokemcp.RunToolInput
				if json.Unmarshal(call.Params.Arguments, &in) == nil {
					for _, tool := range atlas.TypedTools() {
						if in.Name == tool.Verb && len(in.Args) > 0 && in.Args[0] == tool.Sub {
							step = "Ask the owner to use " + tool.Name + " for this operation."
							break
						}
					}
					if name := strings.Join(append([]string{in.Name}, in.Args...), "_"); mcpBoundedTool(name, true) {
						step = "Ask the owner to use " + name + " for this operation."
					}
				}
			}
			return mcpGatewayRefusal(fmt.Sprintf("%s runs commands and is owner-only. You are %s. %s", call.Params.Name, status, step)), nil
		}
	}
}

// An arbitrary registered runner must never replace a bounded handler by
// choosing its name, including during a live registry refresh.
func mcpIdentityRegistry(outpost bool) func() ([]yokemcp.RegisteredCommand, error) {
	return func() ([]yokemcp.RegisteredCommand, error) {
		commands, err := mcpRegisteredCommands()
		return slices.DeleteFunc(commands, func(command yokemcp.RegisteredCommand) bool {
			return mcpBoundedTool(command.Name, outpost)
		}), err
	}
}
