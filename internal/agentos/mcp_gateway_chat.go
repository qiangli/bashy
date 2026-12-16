package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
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

// Use the canonical pairing for both the ownership check and the self profile.
// Interactive credential overrides must never select the gateway's account.
func gatewayAccountSeat(ctx context.Context, header http.Header) (string, error) {
	member, client, valid := gatewayRoomIdentity(header)
	if !valid {
		return "", fmt.Errorf("missing or invalid gateway OAuth exchange; reconnect the client and call hosts()")
	}
	caller := (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(header)
	owner, base, token := fleet.PairedMaster()
	if owner == "" || base == "" || token == "" {
		return "", fmt.Errorf("outpost lacks a complete account pairing; check outpost peers status")
	}
	if caller.Tier != siteTierOwner || !strings.EqualFold(member, owner) {
		return "", fmt.Errorf("gateway sign-in does not own the paired account; reconnect as its owner and call hosts()")
	}
	product := strings.ToLower(strings.TrimSpace(client.Name))
	if !gatewaySeatPart.MatchString(product) {
		return "", fmt.Errorf("missing or invalid gateway product identity; reconnect with a seat-compatible OAuth client name and call hosts()")
	}
	httpClient := social.AccountHTTPClient()
	// The paired host's own credential proves this outpost to the master
	// (GET /api/v1/hosts/self/grants, served by master and standalone hubs;
	// a master serves no peer list). The copy names the host's current owner.
	owned, err := gatewayPairedHostOwner(ctx, httpClient, base, token)
	switch {
	case errors.Is(err, errGatewayHostNotRegistered):
		return hostedDeliveryBufferSeat(ctx, member, product)
	case err != nil:
		return "", fmt.Errorf("account outpost list unavailable; check outpost peers status and retry")
	}
	if owned.Owner == "" {
		return "", fmt.Errorf("paired outpost grant copy names no owner; check outpost peers status and retry")
	}
	if owned.Host == "" {
		return "", fmt.Errorf("paired outpost grant copy names no host; check outpost peers status and retry")
	}
	if !strings.EqualFold(owned.Owner, member) {
		return "", fmt.Errorf("paired outpost belongs to another account; reconnect as its owner and call hosts()")
	}
	if host, _, _ := fleet.PairedOutpost(); host != "" && owned.Host != host {
		return "", fmt.Errorf("paired outpost credential names a different host; check outpost peers status")
	}
	profiles := social.Client{BaseURL: base, Token: token, HTTP: httpClient}
	profile, err := profiles.GetSelf(ctx)
	if err != nil || !gatewaySeatPart.MatchString(profile.ID) {
		return "", fmt.Errorf("paired account profile ID unavailable; check bashy profile show --json")
	}
	return product + "@" + profile.ID, nil
}

var errGatewayHostNotRegistered = errors.New("paired outpost is not registered with the account")

type gatewayHostGrantOwner struct {
	Host  string `json:"host"`
	Owner string `json:"owner"`
}

// gatewayPairedHostOwner reads the host and owner from the paired host's
// own grant copy. A 404 whose code is not_found means the master knows no
// such host for this credential; any other failure, a bare 404 included, is
// returned as an error, never as empty.
func gatewayPairedHostOwner(ctx context.Context, httpClient *http.Client, base, token string) (gatewayHostGrantOwner, error) {
	var out gatewayHostGrantOwner
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/hosts/self/grants", nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		// Only the handler's own answer means no host is registered for this
		// credential; a bare 404 (a hub without the route) is a failure.
		var refusal struct {
			Code string `json:"code"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&refusal) == nil && refusal.Code == "not_found" {
			return out, errGatewayHostNotRegistered
		}
		return out, fmt.Errorf("host grant copy: status %d without a host refusal", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return out, fmt.Errorf("host grant copy: status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return out, fmt.Errorf("host grant copy: %w", err)
	}
	out.Host, out.Owner = strings.TrimSpace(out.Host), strings.TrimSpace(out.Owner)
	return out, nil
}

// hostedDeliveryBufferSeat is the handoff for an account without an outpost.
func hostedDeliveryBufferSeat(ctx context.Context, member, product string) (string, error) {
	return "", fmt.Errorf("account has no owned outpost and the hosted delivery buffer is not available yet; pair an outpost with outpost register --code CODE --server URL --name NAME and retry")
}

func registerGatewayChatTools(srv *mcpsdk.Server) {
	run := func(ctx context.Context, verb, target string, operands ...string) (*mcpsdk.CallToolResult, any, error) {
		seat, _ := ctx.Value(gatewaySeatKey{}).(string)
		if seat == "" {
			return mcpGatewayRefusal("missing verified assistant seat; reconnect as the owner and call hosts()"), nil, nil
		}
		args := []string{"chat", verb}
		if target != "" || verb == "send" {
			_, account, _ := bus.SplitSeatAddress(seat)
			address := bus.NormalizeSeatAddress(target)
			_, host, qualified := bus.SplitSeatAddress(address)
			// Until yoke recognizes account destinations, keep them out of its relay resolver.
			if qualified && strings.EqualFold(host, account) && bus.IsRemoteAddress(address) {
				return mcpGatewayRefusal("this outpost lacks owner-store routing for account seats; call hosts() and retry on an outpost with account routing support"), nil, nil
			}
			args = append(args, "--", target)
			args = append(args, operands...)
		}
		stdout, stderr, exit := mcpExecVerb(ctx, args, "", "")
		return mcpHostedOutput(stdout, stderr, exit), nil, nil
	}
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "chat_send", Description: "Send a message from your assistant seat."}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayChatSendInput) (*mcpsdk.CallToolResult, any, error) {
		return run(ctx, "send", in.Name, in.Text)
	})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "chat_read", Description: "Read chat messages, optionally from a named peer."}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in gatewayChatReadInput) (*mcpsdk.CallToolResult, any, error) {
		return run(ctx, "read", in.Name)
	})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "chat_list", Description: "List local chat rooms.", Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, any, error) {
		return run(ctx, "list", "")
	})
}
