package agentos

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
)

const (
	assistantHomeSet  = "assistant_home_set"
	assistantHomeShow = "assistant_home_show"
)

type assistantHomeInput struct {
	Product     string `json:"product"`
	Outpost     string `json:"outpost"`
	OwnerSecret string `json:"owner_secret" jsonschema:"name of the owner's bashy secret"`
}

func assistantHomeSetCall(product, outpost string) string {
	return fmt.Sprintf(`assistant_home_set({"product":%q,"outpost":%q,"owner_secret":"NAME"})`, product, outpost)
}

func assistantHomes(ctx context.Context) (map[string]string, error) {
	profile, err := social.CircleStorageProfile(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not read owner profile; check bashy profile show --json")
	}
	return social.HomeOutposts(profile)
}

// Serialize the read and both card edits across calls to this server.
var assistantHomeMu sync.Mutex

func setAssistantHome(ctx context.Context, in assistantHomeInput) (map[string]string, error) {
	product := strings.ToLower(strings.TrimSpace(in.Product))
	outpost := strings.TrimSpace(in.Outpost)
	entry := social.HomeOutpostEntry(product, outpost)
	if !gatewaySeatPart.MatchString(product) || !gatewaySeatPart.MatchString(outpost) || len(entry) > social.MaxAgentName || strings.TrimSpace(in.OwnerSecret) == "" {
		return nil, fmt.Errorf("a valid product, outpost, and owner secret name are required; call %s", assistantHomeSetCall("PRODUCT", "OUTPOST"))
	}
	assistantHomeMu.Lock()
	defer assistantHomeMu.Unlock()
	homes, err := assistantHomes(ctx)
	if err != nil {
		return nil, err
	}
	previous := homes[product]
	if previous == outpost {
		return homes, nil
	}
	// Pin the write to the same issuer as the owner profile read.
	base, _, _ := fleet.ResolveSocialAccount("", "")
	edit := func(verb, name string) error {
		cmd := social.NewProfileCmd()
		cmd.SetArgs([]string{"card", "agent", verb, "--master", base, "--circle", "owner", name, "--owner-secret", in.OwnerSecret})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.ExecuteContext(ctx); err != nil {
			return fmt.Errorf("could not %s %s: %w; check bashy secret list and retry %s", verb, name, err, assistantHomeSetCall(product, outpost))
		}
		return nil
	}
	if previous != "" {
		if err := edit("rm", social.HomeOutpostEntry(product, previous)); err != nil {
			return nil, err
		}
	}
	if err := edit("add", entry); err != nil {
		return nil, err
	}
	homes[product] = outpost
	return homes, nil
}

func registerAssistantHomeTools(srv *mcpsdk.Server) {
	yokemcp.DeclareSyntheticEffects(srv, assistantHomeShow, socialReadNet)
	yokemcp.DeclareSyntheticEffects(srv, assistantHomeSet, []string{atlas.EffWrite, atlas.EffNet})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: assistantHomeShow, Description: "List the owner's home outpost for each assistant product.", Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, map[string]string, error) {
		homes, err := assistantHomes(ctx)
		return nil, homes, err
	})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: assistantHomeSet, Description: "Set the owner's home outpost for an assistant product."}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in assistantHomeInput) (*mcpsdk.CallToolResult, map[string]string, error) {
		homes, err := setAssistantHome(ctx, in)
		return nil, homes, err
	})
}
