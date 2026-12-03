package agentos

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/contacts"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/weave"
)

const (
	gatewayProfileShow  = "profile_show"
	gatewayContactsList = "contacts_list"
)

var gatewayContactEffects = map[string][]string{
	gatewayProfileShow:             {atlas.EffRead, atlas.EffNet},
	gatewayContactsList:            {atlas.EffRead},
	weave.GatewayContactsReachTool: {atlas.EffRead},
}

type gatewayProfileInput struct {
	Who string `json:"who,omitempty" jsonschema:"profile ID or email; omit to preview your own public card"`
}

type gatewayContactsReachInput struct {
	Name   string `json:"name" jsonschema:"cached contact display name or profile ID"`
	Herald bool   `json:"herald,omitempty" jsonschema:"register the published A2A card after owner approval and a local mcp reach grant"`
}

type gatewayContactsListOutput struct {
	Contacts []social.View `json:"contacts"`
}

// The HTTP front verifies the signed identity. Host credentials and the local
// book belong to the paired owner. Bind that identity to the task before it
// can access the book or replay a result.
func gatewayContactsOwner(header http.Header) bool {
	config, ok := readMCPOutpostConfig()
	user := header.Get(coopauth.HdrRemoteUser)
	return ok && strings.EqualFold(user, config.ownerEmail()) &&
		weave.GatewayTaskMatchesMember(user, header.Get(mcpGatewayKeyHeader), header.Get(mcpGatewayTaskHeader))
}

func mcpGatewayContactsGate(call *mcpsdk.CallToolRequest, header http.Header) *mcpsdk.CallToolResult {
	if !gatewayContactsOwner(header) {
		return mcpGatewayRefusal("contact book access refused")
	}
	if call.Params.Name == weave.GatewayContactsReachTool {
		var in gatewayContactsReachInput
		if json.Unmarshal(call.Params.Arguments, &in) != nil || !validGatewayContactName(in.Name) {
			return mcpGatewayRefusal("a contact name or profile ID is required")
		}
		if in.Herald {
			return yokemcp.GatedResult([]string{atlas.EffWrite})
		}
	}
	return nil
}

func validGatewayContactName(name string) bool {
	return strings.TrimSpace(name) != "" && len(name) <= social.MaxItemLen
}

func registerGatewayContactTools(srv *mcpsdk.Server) {
	read := &mcpsdk.ToolAnnotations{ReadOnlyHint: true}
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: gatewayProfileShow,
		Description: "Show the contact card visible to you by profile ID or email, or preview your own public card.",
		Annotations: read},
		func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayProfileInput) (*mcpsdk.CallToolResult, social.View, error) {
			who := strings.TrimSpace(in.Who)
			if len(who) > social.MaxItemLen || who == "." || who == ".." ||
				(!strings.Contains(who, "@") && strings.ContainsAny(who, "/\\")) {
				return mcpGatewayRefusal("invalid profile ID or email"), social.View{}, nil
			}
			base, _ := fleet.ResolveMaster("", "")
			client := social.Client{BaseURL: base}
			if member, err := fleet.NewMemberClient("", ""); err == nil {
				client = social.Client{BaseURL: member.BaseURL, Token: member.Token, HTTP: member.HTTP}
			}
			var view social.View
			var err error
			if who == "" {
				if client.Token == "" {
					return mcpGatewayRefusal("profile lookup unavailable"), social.View{}, nil
				}
				var self social.Profile
				self, err = client.GetSelf(ctx)
				if err == nil {
					_, card, ok := social.SelectCard(self, "", "", true, false)
					if !ok {
						return mcpGatewayRefusal("profile not visible"), social.View{}, nil
					}
					view = social.View{ID: self.ID, Card: card}
				}
			} else {
				view, err = client.GetProfile(ctx, who)
			}
			if social.IsNotFound(err) {
				return mcpGatewayRefusal("profile not visible"), social.View{}, nil
			}
			if err != nil {
				return mcpGatewayRefusal("profile lookup unavailable"), social.View{}, nil
			}
			return nil, view, nil
		})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: gatewayContactsList,
		Description: "List cards from your local contact book without refreshing them.",
		Annotations: read},
		func(_ context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, gatewayContactsListOutput, error) {
			views, err := contacts.List("", "")
			if err != nil {
				return mcpGatewayRefusal("contact book unavailable"), gatewayContactsListOutput{}, nil
			}
			return nil, gatewayContactsListOutput{Contacts: views}, nil
		})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: weave.GatewayContactsReachTool,
		Description: "Show the best published route to a cached contact. Set herald to register its A2A card with owner approval and a local mcp reach grant."},
		func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayContactsReachInput) (*mcpsdk.CallToolResult, contacts.Route, error) {
			if in.Herald {
				return yokemcp.GatedResult([]string{atlas.EffWrite}), contacts.Route{}, nil
			}
			route, err := contacts.Reach(ctx, "", "", strings.TrimSpace(in.Name), false, nil)
			if err != nil {
				return mcpGatewayRefusal("no matching contact route; check the contact name or profile ID"), contacts.Route{}, nil
			}
			return nil, route, nil
		})
}
