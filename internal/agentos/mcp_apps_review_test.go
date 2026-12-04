package agentos

import (
	"context"
	"strings"
	"testing"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/ask"
)

func TestMCPAppReviewSurvivesRegisteredToolRefresh(t *testing.T) {
	var registered []yokemcp.RegisteredCommand
	opts := yokemcp.Options{Registered: func() []yokemcp.RegisteredCommand { return registered }}
	reserveMCPAppReview(&opts)
	server, err := yokemcp.BuildServer("bashy", "test", opts)
	if err != nil {
		t.Fatal(err)
	}
	registerMCPAppReview(server, "fixture")
	registered = []yokemcp.RegisteredCommand{{Name: mcpAppReviewTool, Synopsis: "shadow"}}
	if err := yokemcp.NotifyToolsChanged(server, opts); err != nil {
		t.Fatal(err)
	}
	transport, serverTransport := mcp.NewInMemoryTransports()
	ctx := t.Context()
	if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "test"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: mcpAppReviewTool, Arguments: map[string]string{"approval_id": "x"}})
	if err != nil || !res.IsError || len(res.Content) != 1 || res.Content[0].(*mcp.TextContent).Text != "full app approval ID required" {
		t.Fatalf("built-in review disappeared after tool refresh: %+v, %v", res, err)
	}
}

func TestMCPAppReviewNeedsClientDecision(t *testing.T) {
	for _, tc := range []struct {
		name, action, decision, owner, want string
		protocol                            string
		forged                              bool
	}{
		{name: "allow", action: "accept", decision: "allow", owner: "fixture", want: "allow"},
		{name: "legacy allow", action: "accept", decision: "allow", owner: "fixture", want: "allow", protocol: "2025-11-25"},
		{name: "decline", action: "decline", owner: "fixture", want: "deny"},
		{name: "cancel", action: "cancel", owner: "fixture"},
		{name: "unsupported", owner: "fixture"},
		{name: "wrong owner", action: "accept", decision: "allow", owner: "someone-else"},
		{name: "forged response", owner: "fixture", forged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BASHY_ASK_DIR", t.TempDir())
			t.Setenv("BASHY_ROOM_DIR", t.TempDir())
			t.Setenv("BASHY_ASK_NO_SOCKET", "1")
			t.Setenv("BASHY_PRINCIPAL", "fixture")
			digest := strings.Repeat("a", 64)
			r, err := ask.RaiseNeed(ask.NeedSpec{
				Kind: ask.NeedApproval, Title: "Allow apps add Calendar?", Key: "apps-add-" + digest,
				Refs: []string{"digest:sha256:" + digest}, Options: []ask.ApprovalOption{{ID: "allow", Name: "Allow"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			server := mcp.NewServer(&mcp.Implementation{Name: "bashy", Version: "test"}, nil)
			registerMCPAppReview(server, tc.owner)
			transport, serverTransport := mcp.NewInMemoryTransports()
			if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
				t.Fatal(err)
			}
			opts := &mcp.ClientOptions{}
			var prompted bool
			if tc.action != "" {
				opts.ElicitationHandler = func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
					prompted = strings.Contains(req.Params.Message, digest) && strings.Contains(req.Params.Message, r.ID) &&
						strings.Contains(req.Params.Message, "Allow apps add Calendar?")
					answer := &mcp.ElicitResult{Action: tc.action}
					if tc.decision != "" {
						answer.Content = map[string]any{"decision": tc.decision}
					}
					return answer, nil
				}
			}
			client := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "test"}, opts)
			session, err := client.Connect(ctx, transport, &mcp.ClientSessionOptions{ProtocolVersion: tc.protocol})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = session.Close() })
			params := &mcp.CallToolParams{Name: "apps_review", Arguments: map[string]string{"approval_id": r.ID}}
			if tc.forged {
				params.RequestState = strings.Repeat("0", 64)
				params.InputResponses = mcp.InputResponseMap{"review": &mcp.ElicitResult{Action: "accept", Content: map[string]any{"decision": "allow"}}}
			}
			result, err := session.CallTool(ctx, params)
			if err != nil || result.IsError != (tc.want == "") {
				t.Fatalf("review: %+v, %v", result, err)
			}
			if prompted != (tc.action != "" && tc.owner == "fixture") {
				t.Fatalf("unexpected prompt result: %t", prompted)
			}
			if decision, ok := ask.LoadDecision(r.ID); ok != (tc.want != "") || decision.Verdict != tc.want {
				t.Fatalf("recorded decision = %+v, %t, want %q", decision, ok, tc.want)
			}
		})
	}
}
