package agentos

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/weave"
)

const mcpGatewayOAuthClientHeader = "X-Gateway-OAuth-Client"

var gatewayRoomEffects = map[string][]string{
	"room_list": {atlas.EffRead},
	"room_read": {atlas.EffRead},
	"room_post": {atlas.EffWrite},
}

func gatewayRoomIdentity(header http.Header) (string, meet.RoomOAuthClient, bool) {
	member := header.Get(coopauth.HdrRemoteUser)
	var client meet.RoomOAuthClient
	raw, err := base64.RawURLEncoding.DecodeString(header.Get(mcpGatewayOAuthClientHeader))
	if err != nil || json.Unmarshal(raw, &client) != nil || client.ID == "" {
		return "", client, false
	}
	return member, client, weave.GatewayTaskMatchesMember(member, header.Get(mcpGatewayKeyHeader), header.Get(mcpGatewayTaskHeader))
}

type gatewayRoomInput struct {
	Ref   string `json:"ref,omitempty"`
	After int    `json:"after,omitempty"`
	Text  string `json:"text,omitempty"`
}

func registerGatewayRoomTools(srv *mcpsdk.Server) {
	for verb := range gatewayRoomEffects {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: verb, Description: "Use a shared Meet room on this outpost."}, func(_ context.Context, req *mcpsdk.CallToolRequest, in gatewayRoomInput) (*mcpsdk.CallToolResult, any, error) {
			member, client, valid := gatewayRoomIdentity(requestHeader(req))
			if !valid {
				return mcpGatewayRefusal("meet room access refused"), nil, nil
			}
			if in.After < 0 || len(in.Ref) > 128 || (verb != "room_list" && strings.TrimSpace(in.Ref) == "") ||
				(verb == "room_post" && (strings.TrimSpace(in.Text) == "" || len(in.Text) > 1024 || !utf8.ValidString(in.Text))) {
				return mcpGatewayRefusal("invalid room arguments"), nil, nil
			}
			result, err := meet.GatewayRoom(member, client.Name, client.ID, verb, in.Ref, in.Text, in.After)
			if err != nil {
				return mcpGatewayRefusal(err.Error()), nil, nil
			}
			return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: string(result)}}}, nil, nil
		})
	}
}
