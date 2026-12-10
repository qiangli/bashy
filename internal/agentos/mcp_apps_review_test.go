package agentos

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		protocol, risk                      string
		forged, expired, urlOnly            bool
	}{
		{name: "stateless allow", action: "accept", decision: "allow", owner: "fixture", want: "allow", protocol: "2026-07-28"},
		{name: "legacy allow", action: "accept", decision: "allow", owner: "fixture", want: "allow", protocol: "2025-11-25"},
		{name: "decline", action: "decline", owner: "fixture", want: "deny"},
		{name: "cancel", action: "cancel", owner: "fixture"},
		{name: "unsupported", owner: "fixture"},
		{name: "URL-only", owner: "fixture", urlOnly: true},
		{name: "wrong owner", action: "accept", decision: "allow", owner: "someone-else"},
		{name: "forged response", owner: "fixture", forged: true},
		{name: "expired", owner: "fixture", expired: true},
		{name: "legacy spend effect", owner: "fixture", risk: "spend"},
		{name: "budget risk", owner: "fixture", risk: "money"},
		{name: "deployment risk", owner: "fixture", risk: "deploy"},
		{name: "credential risk", owner: "fixture", risk: "credentials"},
		{name: "deletion risk", owner: "fixture", risk: "delete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Chdir(home)
			// RaiseNeed also consults the decision journal and KB rules for precedent.
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
			t.Setenv("BASHY_KB_DIR", filepath.Join(home, "kb"))
			t.Setenv("BASHY_ASK_DIR", filepath.Join(home, "ask"))
			t.Setenv("BASHY_ROOM_DIR", filepath.Join(home, "room"))
			t.Setenv("BASHY_ASK_NO_SOCKET", "1")
			t.Setenv("BASHY_PRINCIPAL", "fixture")
			digest := strings.Repeat("a", 64)
			spec := ask.NeedSpec{
				Kind: ask.NeedApproval, Title: "Allow apps add Calendar?", Key: "apps-add-" + digest,
				Refs: []string{"digest:sha256:" + digest}, Options: []ask.ApprovalOption{{ID: "allow", Name: "Allow"}},
			}
			if tc.risk != "" {
				spec.Risk = []string{tc.risk}
			}
			r, err := ask.RaiseNeed(spec)
			if err != nil {
				t.Fatal(err)
			}
			if decision, ok := ask.LoadDecision(r.ID); ok {
				t.Fatalf("fresh approval %s already settled via %q (%s). Check that BASHY_HOME and BASHY_KB_DIR are private to this case, then rerun go test ./internal/agentos -run '^TestMCPAppReviewNeedsClientDecision$' on the gate host",
					r.ID, decision.Via, decision.Verdict)
			}
			if tc.expired {
				r.Expires = time.Now().Add(-time.Minute)
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(ask.Dir(), r.ID, "request.json"), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ctx := t.Context()
			server := mcp.NewServer(&mcp.Implementation{Name: "bashy", Version: "test"}, nil)
			registerMCPAppReview(server, tc.owner)
			transport, serverTransport := mcp.NewInMemoryTransports()
			if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
				t.Fatal(err)
			}
			opts := &mcp.ClientOptions{}
			if tc.urlOnly {
				opts.Capabilities = &mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapabilities{URL: &mcp.URLElicitationCapabilities{}}}
			}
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
			if tc.protocol != "" && session.InitializeResult().ProtocolVersion != tc.protocol {
				t.Fatalf("negotiated protocol = %q, want %q", session.InitializeResult().ProtocolVersion, tc.protocol)
			}
			params := &mcp.CallToolParams{Name: "apps_review", Arguments: map[string]string{"approval_id": r.ID}}
			if tc.forged {
				params.RequestState = strings.Repeat("0", 64)
				params.InputResponses = mcp.InputResponseMap{"review": &mcp.ElicitResult{Action: "accept", Content: map[string]any{"decision": "allow"}}}
			}
			result, err := session.CallTool(ctx, params)
			if err != nil || result.IsError != (tc.want == "") {
				resultJSON, _ := json.Marshal(result)
				t.Fatalf("review: %s, %v", resultJSON, err)
			}
			if prompted != (tc.action != "" && tc.owner == "fixture") {
				t.Fatalf("unexpected prompt result: %t", prompted)
			}
			if decision, ok := ask.LoadDecision(r.ID); ok != (tc.want != "") || decision.Verdict != tc.want {
				t.Fatalf("recorded decision = %+v, %t, want %q", decision, ok, tc.want)
			}
			if tc.want != "" {
				prompted = false
				repeat, err := session.CallTool(ctx, params)
				if err != nil || !repeat.IsError || prompted {
					t.Fatalf("the decided approval was opened again: %+v, %v", repeat, err)
				}
			}
		})
	}
}
