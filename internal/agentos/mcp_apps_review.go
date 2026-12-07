// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
)

const mcpAppReviewTool = "apps_review"

var localAppApprovalID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var localAppApprovalKey = regexp.MustCompile(`^apps-(add|build|register|remove)-([0-9a-f]{64})$`)

type mcpAppReviewInput struct {
	ApprovalID string `json:"approval_id" jsonschema:"Full ID of the pending Bashy app approval"`
}

func reserveMCPAppReview(opts *yokemcp.Options) {
	if opts.Policy == nil {
		opts.Policy = &yokemcp.Policy{}
	}
	if opts.Policy.Typed == nil {
		opts.Policy.Typed = make(map[string][]string)
	}
	opts.Policy.Typed[mcpAppReviewTool] = []string{atlas.EffRead, atlas.EffWrite}
	opts.Tools = slices.DeleteFunc(opts.Tools, func(name string) bool { return name == mcpAppReviewTool })
	registered := opts.Registered
	opts.Registered = func() []yokemcp.RegisteredCommand {
		return slices.DeleteFunc(slices.Clone(registered()), func(command yokemcp.RegisteredCommand) bool {
			return command.Name == mcpAppReviewTool
		})
	}
}

// registerMCPAppReview serves an explicitly trusted stdio client. The SDK
// translates the multi-round-trip form for clients on earlier MCP versions.
func registerMCPAppReview(server *mcp.Server, human string) {
	var stateKey [32]byte
	rand.Read(stateKey[:])
	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpAppReviewTool,
		Description: "Show a pending Bashy app approval in the client's human prompt. After approval, retry the original app action.",
	}, func(ctx context.Context, call *mcp.CallToolRequest, input mcpAppReviewInput) (*mcp.CallToolResult, any, error) {
		r, digest, err := loadMCPAppReview(input.ApprovalID, human)
		if err != nil {
			return mcpGatewayRefusal(err.Error()), nil, nil
		}
		host, err := os.Hostname()
		if err != nil {
			return mcpGatewayRefusal("cannot identify the local Bashy host"), nil, nil
		}
		prompt := fmt.Sprintf("%s\nBashy host: %q\nApproval: %s\nPlan: sha256:%s", r.Prompt, host, r.ID, digest)
		if refs := r.Approval.Need.Refs[1:]; len(refs) != 0 {
			prompt += fmt.Sprintf("\nReview files: %q", refs)
		}
		if risks := r.Approval.Need.Risk; len(risks) != 0 {
			prompt += fmt.Sprintf("\nEffects: %q", risks)
		}

		mac := hmac.New(sha256.New, stateKey[:])
		fmt.Fprint(mac, prompt, "\x00", r.Approval.Token)
		state := hex.EncodeToString(mac.Sum(nil))
		if len(call.Params.InputResponses) == 0 && call.Params.RequestState == "" {
			init := call.Session.InitializeParams()
			if init == nil || init.Capabilities == nil || init.Capabilities.Elicitation == nil ||
				(init.Capabilities.Elicitation.Form == nil && init.Capabilities.Elicitation.URL != nil) {
				return mcpGatewayRefusal("approval remains pending; this client cannot show a review prompt"), nil, nil
			}
			return &mcp.CallToolResult{RequestState: state, InputRequests: mcp.InputRequestMap{
				"review": &mcp.ElicitParams{Message: prompt, RequestedSchema: &jsonschema.Schema{
					Type: "object",
					Properties: map[string]*jsonschema.Schema{
						"decision": {Type: "string", Enum: []any{ask.VerdictAllow, ask.VerdictDeny}},
					},
					Required: []string{"decision"},
				}},
			}}, nil, nil
		}
		if !hmac.Equal([]byte(state), []byte(call.Params.RequestState)) || len(call.Params.InputResponses) != 1 {
			return mcpGatewayRefusal("approval changed or did not match the review prompt"), nil, nil
		}
		answer, ok := call.Params.InputResponses["review"].(*mcp.ElicitResult)
		if !ok || answer == nil || answer.Action == "cancel" {
			return mcpGatewayRefusal("approval remains pending; this client did not return a human decision"), nil, nil
		}
		verdict := ask.VerdictDeny
		if answer.Action == "accept" {
			decision, ok := answer.Content["decision"].(string)
			if !ok || (decision != ask.VerdictAllow && decision != ask.VerdictDeny) {
				return mcpGatewayRefusal("approval remains pending; invalid review decision"), nil, nil
			}
			verdict = decision
		} else if answer.Action != "decline" {
			return mcpGatewayRefusal("approval remains pending; invalid review response"), nil, nil
		}
		if ctx.Err() != nil {
			return mcpGatewayRefusal("approval remains pending; the review was interrupted"), nil, nil
		}
		if _, err := ask.Decide(r.ID, ask.Decision{Verdict: verdict}, ask.DecideOpts{
			Token: r.Approval.Token, Caller: ask.Caller{Human: human},
		}); err != nil {
			return mcpGatewayRefusal("could not record this app approval decision"), nil, nil
		}
		message := "App review recorded: " + verdict
		if verdict == ask.VerdictAllow {
			message += ". Retry the original app action with the same arguments."
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: message}}}, nil, nil
	})
}

func loadMCPAppReview(id, human string) (ask.Request, string, error) {
	if !localAppApprovalID.MatchString(id) {
		return ask.Request{}, "", fmt.Errorf("full app approval ID required")
	}
	r, err := ask.Load(id)
	if err != nil || !r.IsNeed() || !strings.EqualFold(r.Approval.Need.Human, human) || r.Approval.Need.Kind != ask.NeedApproval {
		return ask.Request{}, "", fmt.Errorf("no matching app approval on this host")
	}
	need := r.Approval.Need
	key := localAppApprovalKey.FindStringSubmatch(need.Key)
	if len(key) == 0 || r.Prompt != need.Title || len(need.Refs) == 0 || need.Refs[0] != "digest:sha256:"+key[2] ||
		r.Approval.Token != ask.PlanToken([]string{need.Key}) || !time.Now().Before(r.Expires) ||
		!slices.ContainsFunc(r.Approval.Options, func(option ask.ApprovalOption) bool { return option.ID == ask.VerdictAllow }) {
		return ask.Request{}, "", fmt.Errorf("no matching pending app approval on this host")
	}
	if _, decided := ask.LoadDecision(id); decided {
		return ask.Request{}, "", ask.ErrDecided
	}
	if slices.ContainsFunc(need.Risk, func(risk string) bool {
		return slices.Contains(ask.NonDelegable, risk) || clientReviewRequiresHost(risk)
	}) || slices.ContainsFunc(r.Approval.Effects, clientReviewRequiresHost) {
		return ask.Request{}, "", fmt.Errorf("this approval carries a restricted risk; review it on the Bashy host with bashy approve")
	}
	return r, key[2], nil
}

func clientReviewRequiresHost(effect string) bool {
	return inboundApprovalRisk(effect) != "" || effect == atlas.EffPriv
}
