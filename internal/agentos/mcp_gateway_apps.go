package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
)

const (
	gatewayAppsDiscover = "apps_discover"
	gatewayAppsHostList = "apps_host_list"
	gatewayAppsAdd      = "apps_add"
	gatewayAppsBuild    = "apps_build"
)

var gatewayAppsEffects = map[string][]string{
	gatewayAppsDiscover: {atlas.EffRead, atlas.EffNet},
	gatewayAppsHostList: {atlas.EffRead},
	gatewayAppsAdd:      {atlas.EffRead, atlas.EffWrite, atlas.EffNet},
	gatewayAppsBuild:    {atlas.EffRead, atlas.EffWrite, atlas.EffExec, atlas.EffNet},
}

type gatewayAppsDiscoverInput struct {
	Host   string `json:"host,omitempty" jsonschema:"own host selected by the gateway"`
	Need   string `json:"need,omitempty" jsonschema:"what app or capability to find"`
	Max    int    `json:"max,omitempty" jsonschema:"maximum candidates, 1 through 100"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"preview without inventory, network or writes"`
}

type gatewayAppsHostInput struct {
	Host string `json:"host,omitempty" jsonschema:"own host selected by the gateway"`
}

type gatewayAppsActionInput struct {
	Host   string `json:"host,omitempty" jsonschema:"own host selected by the gateway"`
	Name   string `json:"name" jsonschema:"candidate name from apps_discover"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"preview without registration"`
}

// Tests replace this seam with a fake; production invokes the release's
// Bash# skill-script through the same Bashy command runner as other verbs.
var gatewayAppsRun = func(ctx context.Context, args []string) (string, string, int) {
	script := resolveAdapterScript("examples", "apps")
	if script == "" {
		return "", "apps skill-script unavailable", 126
	}
	// Apps reads its packaged sources and starter records from this directory.
	script, err := filepath.Abs(script)
	if err != nil {
		return "", err.Error(), 126
	}
	return mcpVerbExec(ctx, append([]string{bashySelfPath(), "--bashsharp", script}, args...), "", filepath.Dir(script))
}

func mcpGatewayAppsGate(call *mcpsdk.CallToolRequest) *mcpsdk.CallToolResult {
	switch call.Params.Name {
	case gatewayAppsDiscover:
		var in gatewayAppsDiscoverInput
		if err := json.Unmarshal(call.Params.Arguments, &in); err != nil || in.Max < 0 || in.Max > 100 || strings.HasPrefix(in.Need, "-") {
			return mcpGatewayRefusal("invalid apps_discover arguments")
		}
	case gatewayAppsAdd, gatewayAppsBuild:
		var in gatewayAppsActionInput
		if err := json.Unmarshal(call.Params.Arguments, &in); err != nil || strings.TrimSpace(in.Name) == "" || strings.HasPrefix(in.Name, "-") {
			return mcpGatewayRefusal("app name is required")
		}
	}
	return nil
}

func gatewayAppsReply(ctx context.Context, args []string) (*mcpsdk.CallToolResult, any, error) {
	if i := slices.Index(args, "--"); i >= 0 {
		args = slices.Insert(args, i, "--json")
	} else {
		args = append(args, "--json")
	}
	stdout, stderr, exit := gatewayAppsRun(ctx, args)
	if !json.Valid([]byte(stdout)) {
		return mcpGatewayRefusal(fmt.Sprintf("apps skill-script returned invalid JSON (exit %d): %s", exit, stderr)), nil, nil
	}
	return &mcpsdk.CallToolResult{IsError: exit != 0,
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: stdout}}}, nil, nil
}

func registerGatewayAppsTools(srv *mcpsdk.Server) {
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: gatewayAppsDiscover, Description: "Discover apps on your own host from public evidence and local inventory."},
		func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayAppsDiscoverInput) (*mcpsdk.CallToolResult, any, error) {
			args := []string{"discover"}
			if in.Max != 0 {
				args = append(args, "--max", fmt.Sprint(in.Max))
			}
			if in.DryRun {
				args = append(args, "--dry-run")
			}
			if in.Need != "" {
				args = append(args, "--", in.Need)
			}
			return gatewayAppsReply(ctx, args)
		})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: gatewayAppsHostList, Description: "List connected apps and inventory on your own host."},
		func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ gatewayAppsHostInput) (*mcpsdk.CallToolResult, any, error) {
			return gatewayAppsReply(ctx, []string{"list"})
		})
	for _, tool := range []struct{ name, verb string }{{gatewayAppsAdd, "add"}, {gatewayAppsBuild, "build"}} {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: tool.name, Description: "Run an app action on your own host; the apps skill-script asks for digest-bound approval before registration."},
			func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayAppsActionInput) (*mcpsdk.CallToolResult, any, error) {
				args := []string{tool.verb}
				if in.DryRun {
					args = append(args, "--dry-run")
				}
				args = append(args, "--", in.Name)
				return gatewayAppsReply(ctx, args)
			})
	}
}
