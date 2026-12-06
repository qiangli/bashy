package agentos

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/fleet"
)

var gatewayChatEffects = map[string][]string{
	"chat_send": socialMCPBindings["chat send"].effects,
	"chat_read": socialMCPBindings["chat read"].effects,
	"chat_list": {atlas.EffRead, atlas.EffNet},
}

type gatewaySeatKey struct{}

type gatewayChatSendInput struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type gatewayChatReadInput struct {
	Name string `json:"name,omitempty"`
}

var gatewaySeatPart = regexp.MustCompile(`^[[:alnum:]][[:alnum:]_.-]*$`)

// Resolve against the paired account, including offline outposts. An online
// subset would silently move a product's seat when the home goes offline.
func gatewayAssistantSeat(ctx context.Context, header http.Header) (string, error) {
	member, client, valid := gatewayRoomIdentity(header)
	caller := (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(header)
	if caller.Tier != siteTierOwner {
		return "", fmt.Errorf("assistant seats require the outpost owner; reconnect as its owner and call hosts()")
	}
	product := strings.ToLower(strings.TrimSpace(client.Name))
	if !valid || !gatewaySeatPart.MatchString(product) {
		return "", fmt.Errorf("missing or invalid gateway product identity; reconnect with a seat-compatible OAuth client name and call hosts()")
	}
	owner, base, token := fleet.PairedMaster()
	_, local := fleet.PairedHostIdentity()
	if !strings.EqualFold(member, owner) || base == "" || token == "" || local == "" {
		return "", fmt.Errorf("gateway owner does not match the outpost pairing; verify the pairing with outpost peers status")
	}
	c := fleet.PairedHostsClient{BaseURL: base, Token: token, HTTP: &http.Client{Timeout: 10 * time.Second}}
	peers, _, err := c.ListPeers()
	if err != nil {
		return "", fmt.Errorf("account outpost list unavailable; check outpost peers status and retry")
	}
	owned := map[string]string{}
	for _, peer := range peers {
		if !peer.Owned {
			continue
		}
		if !gatewaySeatPart.MatchString(peer.Host) {
			return "", fmt.Errorf("invalid owned outpost name; inspect outpost peers status")
		}
		owned[strings.ToLower(peer.Host)] = peer.Host
	}
	names := slices.Sorted(maps.Values(owned))
	if len(names) == 0 {
		return "", fmt.Errorf("no owned outpost found; check outpost peers status")
	}
	home := names[0]
	if len(names) > 1 {
		homes, err := assistantHomes(ctx)
		if err != nil {
			return "", err
		}
		selected := homes[product]
		fix := assistantHomeSetCall(product, home)
		if selected == "" {
			return "", fmt.Errorf("multiple owned outposts (%s) and no home configured for %s; call %s", strings.Join(names, ", "), product, fix)
		}
		home = owned[strings.ToLower(selected)]
		if home == "" {
			return "", fmt.Errorf("home %q for %s is not owned; owned outposts: %s; call %s", selected, product, strings.Join(names, ", "), fix)
		}
	}
	if !strings.EqualFold(local, home) {
		return "", fmt.Errorf("the home outpost is %q; call hosts() and retry with host %q", home, home)
	}
	return product + "@" + home, nil
}

func registerGatewayChatTools(srv *mcpsdk.Server) {
	run := func(ctx context.Context, args ...string) (*mcpsdk.CallToolResult, any, error) {
		if seat, _ := ctx.Value(gatewaySeatKey{}).(string); seat == "" {
			return mcpGatewayRefusal("missing verified assistant seat; reconnect as the owner and call hosts()"), nil, nil
		}
		stdout, stderr, exit := mcpExecVerb(ctx, append([]string{"chat"}, args...), "", "")
		return mcpHostedOutput(stdout, stderr, exit), nil, nil
	}
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "chat_send", Description: "Send a message from your assistant seat."}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayChatSendInput) (*mcpsdk.CallToolResult, any, error) {
		return run(ctx, "send", "--", in.Name, in.Text)
	})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "chat_read", Description: "Read chat messages, optionally from a named peer."}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayChatReadInput) (*mcpsdk.CallToolResult, any, error) {
		if in.Name == "" {
			return run(ctx, "read")
		}
		return run(ctx, "read", "--", in.Name)
	})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "chat_list", Description: "List local chat rooms.", Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, any, error) {
		return run(ctx, "list")
	})
}
