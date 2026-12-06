package agentos

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
)

const roomCardURI = "ui://bashy/room-card"
const roomCardMIME = "text/html;profile=mcp-app"

//go:embed room_card.html
var roomCardHTML string

type roomCardAccount struct{ base, token, profile string }
type roomCardBackend struct {
	identity func(context.Context, *mcpsdk.CallToolRequest) (roomCardAccount, error)
}
type roomCardInput struct {
	Circle string   `json:"circle"`
	Room   string   `json:"room,omitempty"`
	After  string   `json:"after,omitempty"`
	ID     string   `json:"id,omitempty"`
	To     []string `json:"to,omitempty"`
	Text   string   `json:"text,omitempty"`
}

// The January 2026 Apps spec delegates visibility enforcement to the host;
// it defines no authenticated app-origin marker. Do not invent one in args.
// Existing gateway/hosted tasks cannot distinguish an app from a model turn,
// so person posting fails closed for ALL task-bound calls pending that contract.
func roomCardPersonAllowed(req *mcpsdk.CallToolRequest) error {
	h := requestHeader(req)
	if h.Get(mcpGatewayTaskHeader) != "" || h.Get(mcpGatewayKeyHeader) != "" {
		return fmt.Errorf("task-bound call cannot prove a person is posting; call chat_send(name, text) for assistant posting or open the hub room page")
	}
	return nil
}

func roomCardForMode(outpost, hosted bool) roomCardBackend {
	return roomCardBackend{identity: func(ctx context.Context, req *mcpsdk.CallToolRequest) (roomCardAccount, error) {
		if hosted {
			return roomCardAccount{}, fmt.Errorf("hosted claims lack a profile-bound buffer credential; call hosts() and open the hub room page")
		}
		if outpost {
			if _, err := gatewayAccountSeat(ctx, requestHeader(req)); err != nil {
				return roomCardAccount{}, err
			}
		}
		_, base, token := fleet.PairedMaster()
		if base == "" || token == "" {
			return roomCardAccount{}, fmt.Errorf("no paired account credential; run outpost peers status and reconnect")
		}
		client := social.Client{BaseURL: base, Token: token, HTTP: social.AccountHTTPClient()}
		profile, err := client.GetSelf(ctx)
		if err != nil || !gatewaySeatPart.MatchString(profile.ID) {
			return roomCardAccount{}, fmt.Errorf("paired profile unavailable; run bashy profile show --json")
		}
		return roomCardAccount{base: strings.TrimRight(base, "/"), token: token, profile: profile.ID}, nil
	}}
}

func roomCardMeta(appOnly bool) mcpsdk.Meta {
	visibility := []string{"model", "app"}
	if appOnly {
		visibility = []string{"app"}
	}
	return mcpsdk.Meta{"ui": map[string]any{"resourceUri": roomCardURI, "visibility": visibility}}
}

func roomCardLinked(name string) bool {
	return name == "chat_read" || name == "room_read" || name == "room_list" || name == "room_brief" || strings.HasPrefix(name, "meet_room") || name == "meet_read" || name == "meet"
}

func registerRoomCard(srv *mcpsdk.Server, backend roomCardBackend) {
	srv.AddResource(&mcpsdk.Resource{URI: roomCardURI, Name: "Room card", MIMEType: roomCardMIME}, func(context.Context, *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		return &mcpsdk.ReadResourceResult{Contents: []*mcpsdk.ResourceContents{{URI: roomCardURI, MIMEType: roomCardMIME, Text: roomCardHTML, Meta: mcpsdk.Meta{"ui": map[string]any{"prefersBorder": true, "csp": map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}}}}}}}, nil
	})
	for _, name := range []string{"room_card_list", "room_card_read", "room_card_wait", "room_post_as_person"} {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: name, Description: roomCardDescription(name), Meta: roomCardMeta(name == "room_post_as_person"), Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: name != "room_post_as_person"}}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in roomCardInput) (*mcpsdk.CallToolResult, any, error) {
			result, err := backend.call(ctx, req, name, in)
			if err != nil {
				return mcpGatewayRefusal(err.Error()), nil, nil
			}
			raw, _ := json.Marshal(result)
			content := []mcpsdk.Content{&mcpsdk.TextContent{Text: string(raw)}}
			if link, ok := result["room_url"].(string); ok {
				content = append(content, &mcpsdk.TextContent{Text: "Open room: " + link})
			}
			return &mcpsdk.CallToolResult{Content: content, StructuredContent: result}, nil, nil
		})
	}
	// Decorate the final listing, including dynamically registered meet tools.
	// The host filters app-only tools from its MODEL listing per the Apps spec.
	srv.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			result, err := next(ctx, method, req)
			if list, ok := result.(*mcpsdk.ListToolsResult); ok && err == nil {
				copyList := *list
				copyList.Tools = slices.Clone(list.Tools)
				for i, t := range copyList.Tools {
					if roomCardLinked(t.Name) {
						copyTool := *t
						copyTool.Meta = maps.Clone(t.Meta)
						if copyTool.Meta == nil {
							copyTool.Meta = mcpsdk.Meta{}
						}
						copyTool.Meta["ui"] = roomCardMeta(false)["ui"]
						copyList.Tools[i] = &copyTool
					}
				}
				return &copyList, nil
			}

			if call, ok := req.(*mcpsdk.CallToolRequest); ok && call.Params != nil && roomCardLinked(call.Params.Name) && err == nil {
				if answer, ok := result.(*mcpsdk.CallToolResult); ok && !answer.IsError && backend.identity != nil {
					var ids struct {
						Circle string `json:"circle"`
						Room   string `json:"room"`
					}
					raw, _ := json.Marshal(answer.StructuredContent)
					_ = json.Unmarshal(raw, &ids)
					if ids.Circle == "" || ids.Room == "" {
						for _, content := range answer.Content {
							if text, ok := content.(*mcpsdk.TextContent); ok {
								_ = json.Unmarshal([]byte(text.Text), &ids)
							}
							if ids.Circle != "" && ids.Room != "" {
								break
							}
						}
					}
					if gatewaySeatPart.MatchString(ids.Circle) && gatewaySeatPart.MatchString(ids.Room) {
						if account, identityErr := backend.identity(ctx, call); identityErr == nil {
							copyAnswer := *answer
							copyAnswer.Content = append(slices.Clone(answer.Content), &mcpsdk.TextContent{Text: "Open room: " + strings.TrimRight(account.base, "/") + "/rooms/" + url.PathEscape(ids.Circle) + "/" + url.PathEscape(ids.Room)})
							return &copyAnswer, nil
						}
					}
				}
			}
			return result, err
		}
	})
}

func roomCardDescription(name string) string {
	switch name {
	case "room_card_list":
		return "List rooms visible in the circle's delivery buffer (last 24 hours)."
	case "room_card_wait":
		return "Wait up to 25 seconds for new circle posts; reuse the returned opaque cursor."
	case "room_post_as_person":
		return "Post directly from the room card as the signed-in person. App-only; task-bound calls are refused."
	default:
		return "Read the room's available delivery-buffer transcript and its browser link."
	}
}

func (b roomCardBackend) call(ctx context.Context, req *mcpsdk.CallToolRequest, name string, in roomCardInput) (map[string]any, error) {
	if name == "room_post_as_person" {
		if err := roomCardPersonAllowed(req); err != nil {
			return nil, err
		}
	}
	if !gatewaySeatPart.MatchString(in.Circle) || (in.Room != "" && !gatewaySeatPart.MatchString(in.Room)) || (name != "room_card_list" && in.Room == "") {
		return nil, fmt.Errorf("missing or invalid circle/room ID; call room_card_read(circle, room) with canonical IDs")
	}
	if b.identity == nil {
		return nil, fmt.Errorf("room card has no account resolver; run outpost peers status")
	}
	account, err := b.identity(ctx, req)
	if err != nil {
		return nil, err
	}
	seat := "human@" + account.profile
	path := "/api/v1/chat/circles/" + url.PathEscape(in.Circle) + "/posts"
	method := http.MethodGet
	var body io.Reader
	if name == "room_post_as_person" {
		if in.ID == "" || len(in.ID) > 128 || len(in.To) == 0 || len(in.Text) > 8192 || strings.TrimSpace(in.Text) == "" || !utf8.ValidString(in.Text) {
			return nil, fmt.Errorf("post requires an ID, recipients and 1–8192 bytes of UTF-8 text; call room_post_as_person(circle, room, id, to, text) from the card")
		}
		data, _ := json.Marshal(map[string]any{"room": in.Room, "id": in.ID, "from": seat, "to": in.To, "body": in.Text})
		body = bytes.NewReader(data)
		method = http.MethodPost
	} else {
		q := url.Values{"seat": {seat}, "after": {in.After}}
		if name == "room_card_wait" {
			path = "/api/v1/chat/circles/" + url.PathEscape(in.Circle) + "/wait"
			q.Set("timeout", "25")
		}
		path += "?" + q.Encode()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(account.base, "/")+path, body)
	if err != nil {
		return nil, fmt.Errorf("invalid paired hub URL; run outpost peers status")
	}
	request.Header.Set("Authorization", "Bearer "+account.token)
	request.Header.Set("Content-Type", "application/json")
	client := social.AccountHTTPClient()
	client.Timeout = 30 * time.Second
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("delivery buffer unavailable; call room_card_read(circle, room) to reconnect")
	}
	defer response.Body.Close()
	var result map[string]any
	if err = json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result); err != nil || result == nil {
		return nil, fmt.Errorf("invalid delivery buffer response; call room_card_read(circle, room) to retry")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		// Preserve the public wire contract's cause and runnable repair.
		cause, _ := result["error"].(string)
		fix, _ := result["fix"].(string)
		if cause == "" {
			cause = fmt.Sprintf("delivery buffer refused HTTP %d", response.StatusCode)
		}
		if fix == "" {
			fix = "call room_card_read(circle, room) after checking circle membership with bashy contacts sync"
		}
		return nil, fmt.Errorf("%s; fix: %s", cause, fix)
	}

	if name != "room_post_as_person" {
		_, hasPosts := result["posts"].([]any)
		_, hasCursor := result["cursor"].(string)
		if !hasPosts || !hasCursor {
			return nil, fmt.Errorf("delivery buffer omitted posts or cursor; call room_card_read(circle, room) to reconnect")
		}
	}
	if posts, ok := result["posts"].([]any); ok {
		filtered := []any{}
		rooms := []string{}
		for _, raw := range posts {
			p, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			room, _ := p["room"].(string)
			if room != "" && !slices.Contains(rooms, room) {
				rooms = append(rooms, room)
			}
			if in.Room == "" || room == in.Room {
				filtered = append(filtered, p)
			}
		}
		result["posts"] = filtered
		if name == "room_card_list" {
			slices.Sort(rooms)
			result["rooms"] = rooms
		}
	}
	if in.Room != "" {
		result["room_url"] = strings.TrimRight(account.base, "/") + "/rooms/" + url.PathEscape(in.Circle) + "/" + url.PathEscape(in.Room)
	}
	return result, nil
}
