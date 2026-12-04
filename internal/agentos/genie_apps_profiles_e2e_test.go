// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// checkGenieAppApprovalProfiles retries the still-pending Genie action on the
// real local MCP server. These are protocol capabilities, independent of the
// client identity. The app approval result remains usable without elicitation.
func checkGenieAppApprovalProfiles(t *testing.T, ctx context.Context, scratch genieAppsTestHome, env []string, name, approvalID, digest string) {
	t.Helper()
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, catalogElicitation string
		capabilities             *mcpsdk.ElicitationCapabilities
	}{
		{"form", "form", &mcpsdk.ElicitationCapabilities{Form: &mcpsdk.FormElicitationCapabilities{}}},
		{"url-only", "form+url", &mcpsdk.ElicitationCapabilities{URL: &mcpsdk.URLElicitationCapabilities{}}},
		{"none", "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var matchingSurfaces int
			for _, recipe := range recipes {
				for _, surface := range recipe.Surfaces {
					if surface.Elicitation == tc.catalogElicitation {
						matchingSurfaces++
					}
				}
			}
			if tc.catalogElicitation == "" {
				t.Log("no-capability client is synthetic; unverified catalog entries do not establish absence")
			} else {
				if matchingSurfaces == 0 {
					t.Fatalf("no shipped surface describes %q", tc.catalogElicitation)
				}
				t.Logf("catalog declares %q on %d surfaces", tc.catalogElicitation, matchingSurfaces)
			}
			if tc.name == "url-only" {
				t.Log("URL-only is a synthetic projection of the catalog's form+url capability")
			}
			cmd := exec.CommandContext(ctx, scratch.bin, "mcp", "serve", "--transport", "stdio", "--tools", "apps")
			cmd.Dir, cmd.Env = scratch.workspace, env
			options := &mcpsdk.ClientOptions{Capabilities: &mcpsdk.ClientCapabilities{Elicitation: tc.capabilities}}
			if tc.capabilities != nil {
				options.ElicitationHandler = func(context.Context, *mcpsdk.ElicitRequest) (*mcpsdk.ElicitResult, error) {
					return nil, errors.New("offline fallback fixture delegates all decisions to the host owner")
				}
			}
			client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "fixture", Version: "1"}, options)
			session, err := client.Connect(ctx, &mcpsdk.CommandTransport{Command: cmd}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
				Name: "apps",
				Arguments: map[string]any{
					"args": []string{"add", "--json", "--", name},
					"dir":  scratch.workspace,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			reply := mcpVerbDecode(t, result)
			var review struct {
				Schema, Status, Digest string
				ApprovalID             string `json:"approval_id"`
			}
			if err := json.Unmarshal([]byte(reply.Stdout), &review); err != nil || result.IsError || reply.ExitCode != 0 ||
				review.Schema != "bashy-app-action-v1" || review.Status != "gated" ||
				review.ApprovalID != approvalID || review.Digest != digest {
				t.Fatalf("expected the pending Genie approval in the MCP fallback: %v, %+v", err, reply)
			}
			t.Log("verified the digest-bound approval fallback; native form and URL elicitation are not implemented by this Bashy action")
		})
	}
	if t.Failed() {
		t.FailNow()
	}
}
