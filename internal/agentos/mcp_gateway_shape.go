// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
)

// The typed shape tools of the vendor gateway (Sprint 767 V2). The master
// lists shape_list/show/diff/wish/preview/verify/approve/undo with host and
// app arguments and forwards each call on its sync/pull router; this is the
// sync end, on `bashy mcp serve --outpost`.
//
// There is no second shape implementation here: every tool is the site MCP
// shape handler (siteMCP.shape) for the app the call names, so the caller's
// tier and shape scope come from the outpost relationship stamp, a member
// gets the member view, and the work is done by yoke pkg/shape. What differs
// from the per-site /mcp is only the stamp (the gateway app's key, not the
// shaped app's) and the gate: a tool whose atlas.TypedTool entry gates an
// effect answers {state: "gated"} and settles on the pull route.
const mcpGatewayApp = "bashy-mcp"

type gatewayShapeAppInput struct {
	Host string `json:"host,omitempty" jsonschema:"the host the app runs on; the gateway routes on it"`
	App  string `json:"app" jsonschema:"shaped app name or owner-only src/ checkout selector"`
}

type gatewayShapeIDInput struct {
	Host string `json:"host,omitempty" jsonschema:"the host the app runs on; the gateway routes on it"`
	App  string `json:"app" jsonschema:"shaped app name or owner-only src/ checkout selector"`
	ID   string `json:"id" jsonschema:"candidate or local source PR id"`
}

type gatewayShapeWishInput struct {
	Host    string `json:"host,omitempty" jsonschema:"the host the app runs on; the gateway routes on it"`
	App     string `json:"app" jsonschema:"shaped app name or owner-only src/ checkout selector"`
	Request string `json:"request" jsonschema:"what to change, in words"`
	Page    string `json:"page,omitempty" jsonschema:"page path the wish is about"`
	Element string `json:"element,omitempty" jsonschema:"element context, e.g. 'section=ID revision=REV'"`
	Agent   string `json:"agent,omitempty" jsonschema:"shaping agent as tool:model"`
}

type gatewayShapeAutonomyInput struct {
	Host    string `json:"host,omitempty" jsonschema:"the host the app runs on; the gateway routes on it"`
	App     string `json:"app" jsonschema:"shaped app name"`
	Level   string `json:"level,omitempty" jsonschema:"observe, approve, auto or unset; omit to read the level in force"`
	ForUser string `json:"for_user,omitempty" jsonschema:"one represented user; omit for the whole app"`
}

// mcpGatewayShapeEffects declares the typed tools to the MCP policy, which
// audits them with these effects and leaves tier and gate to this file.
func mcpGatewayShapeEffects() map[string][]string {
	out := map[string][]string{}
	for _, tool := range atlas.TypedTools() {
		out[tool.Name] = tool.Effects
	}
	return out
}

func gatewayShapeApp(app string) (string, error) {
	app = strings.TrimSpace(app)
	if app == "" {
		return "", errors.New("app is required")
	}
	if selector, source := strings.CutPrefix(app, shapeSrcPrefix); source {
		if selector == "" {
			return "", errors.New("src/ requires a checkout selector, for example src/yoke")
		}
		return app, nil
	}
	if app == "." || app == ".." || strings.ContainsAny(app, "/\\") {
		return "", errors.New("app must be one path segment")
	}
	return app, nil
}

func gatewayShapeSite(ctx context.Context, app string) *siteMCP {
	s := newSiteMCP(ctx, app, "", true)
	s.stamp = mcpGatewayApp
	return s
}

// mcpGatewayShapeGate answers a typed shape call that must not execute on
// the sync route, or nil when it may. The order is the security property:
// the caller's tier and shape scope are checked first, so a member is
// refused here and never reaches the pull route, where the conductor runs
// as the host owner; only then does a gated tool hand off to that route.
func mcpGatewayShapeGate(ctx context.Context, call *mcpsdk.CallToolRequest, tool atlas.TypedTool) *mcpsdk.CallToolResult {
	var in gatewayShapeAppInput
	if len(call.Params.Arguments) > 0 {
		if err := json.Unmarshal(call.Params.Arguments, &in); err != nil {
			return mcpGatewayRefusal(tool.Name + ": " + err.Error())
		}
	}
	app, err := gatewayShapeApp(in.App)
	if err != nil {
		return mcpGatewayRefusal(tool.Name + ": " + err.Error())
	}
	s := gatewayShapeSite(ctx, app)
	caller := s.caller(requestHeader(call))
	if err := s.allowShape(caller, tool.Name); err != nil {
		return mcpGatewayRefusal(err.Error())
	}
	if caller.Tier == siteTierMember && tool.Name == "shape_approve" {
		return nil // The handler files a request; it never runs approval.
	}
	if len(tool.Gated) > 0 {
		return yokemcp.GatedResult(tool.Gated)
	}
	return nil
}

// registerGatewayShapeTools adds the typed shape tools to the gateway's
// sync server. Each handler is reached only after mcpGatewayShapeGate and
// the idempotency claim; it still refuses a gated tool itself, so a server
// built without the gate hook can never activate or undo on this route.
func registerGatewayShapeTools(ctx context.Context, srv *mcpsdk.Server) {
	run := func(callCtx context.Context, req *mcpsdk.CallToolRequest, tool atlas.TypedTool, app string, r shapeCLIRequest) (*mcpsdk.CallToolResult, siteShapeOutput, error) {
		app, err := gatewayShapeApp(app)
		if err != nil {
			return nil, siteShapeOutput{}, fmt.Errorf("%s: %w", tool.Name, err)
		}
		s := gatewayShapeSite(ctx, app)
		source := strings.HasPrefix(app, shapeSrcPrefix)
		// A member's approve on this route only ever files a request on the
		// owner's queue. Decided before the gated check, so it holds even if
		// the tool's effect list changes.
		if tool.Name == "shape_approve" && !source && s.caller(requestHeader(req)).Tier == siteTierMember {
			r.Verb = "request-approve"
			return s.shape(callCtx, req, tool.Name, r)
		}
		if len(tool.Gated) > 0 {
			if source {
				if err := s.allowShape(s.caller(requestHeader(req)), tool.Name); err != nil {
					return nil, siteShapeOutput{}, err
				}
			}
			return nil, siteShapeOutput{}, fmt.Errorf("gated: effects %s need pull-route approval; not executed", strings.Join(tool.Gated, ","))
		}
		r.Verb = tool.Sub
		return s.shape(callCtx, req, tool.Name, r)
	}
	for _, tool := range atlas.TypedTools() {
		tool := tool
		def := &mcpsdk.Tool{Name: tool.Name, Description: tool.Doc}
		if tool.Sub != "autonomy" {
			def.Description += " For managed source checkouts (owner only), use src/yoke, src/github.com/qiangli/yoke or src/local/NAME as app. Use the local PR ID where an id is required."
			switch tool.Sub {
			case "wish":
				def.Description += " A source wish opens a local PR and records the repository gate result."
			case "approve":
				def.Description += " Source approval merges the PR through the src merge gates."
			case "undo":
				def.Description += " For source, undo closes the latest open shape proposal for the checkout."
			}
		}
		if !slicesContainAny(tool.Effects, atlas.EffWrite, atlas.EffDestroy, atlas.EffSpend, atlas.EffPersist) {
			def.Annotations = &mcpsdk.ToolAnnotations{ReadOnlyHint: true}
		}
		switch tool.Operand {
		case "id":
			mcpsdk.AddTool(srv, def, func(ctx context.Context, req *mcpsdk.CallToolRequest, in gatewayShapeIDInput) (*mcpsdk.CallToolResult, siteShapeOutput, error) {
				if strings.TrimSpace(in.ID) == "" {
					return nil, siteShapeOutput{}, fmt.Errorf("%s: id is required", tool.Name)
				}
				return run(ctx, req, tool, in.App, shapeCLIRequest{ID: in.ID})
			})
		case "request":
			mcpsdk.AddTool(srv, def, func(ctx context.Context, req *mcpsdk.CallToolRequest, in gatewayShapeWishInput) (*mcpsdk.CallToolResult, siteShapeOutput, error) {
				if strings.TrimSpace(in.Request) == "" {
					return nil, siteShapeOutput{}, fmt.Errorf("%s: request is required", tool.Name)
				}
				return run(ctx, req, tool, in.App, shapeCLIRequest{Request: in.Request, Page: in.Page, Element: in.Element, Agent: in.Agent})
			})
		case "level":
			mcpsdk.AddTool(srv, def, func(ctx context.Context, req *mcpsdk.CallToolRequest, in gatewayShapeAutonomyInput) (*mcpsdk.CallToolResult, siteShapeOutput, error) {
				return run(ctx, req, tool, in.App, shapeCLIRequest{Level: strings.TrimSpace(in.Level), ForUser: strings.TrimSpace(in.ForUser)})
			})
		default:
			mcpsdk.AddTool(srv, def, func(ctx context.Context, req *mcpsdk.CallToolRequest, in gatewayShapeAppInput) (*mcpsdk.CallToolResult, siteShapeOutput, error) {
				return run(ctx, req, tool, in.App, shapeCLIRequest{})
			})
		}
	}
}

func slicesContainAny(have []string, want ...string) bool {
	for _, w := range want {
		for _, h := range have {
			if h == w {
				return true
			}
		}
	}
	return false
}
