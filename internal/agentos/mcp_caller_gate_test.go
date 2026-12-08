package agentos

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
)

func TestMCPIdentityCommandGate(t *testing.T) {
	for _, door := range []string{"outpost", "hosted"} {
		t.Run(door, func(t *testing.T) {
			runner, _ := mcpHostedFixture(t, defaultMCPHostedTimout, defaultMCPMaxOutput)
			opts := yokemcp.Options{
				Policy: &yokemcp.Policy{Audit: func(yokemcp.Record) {}},
				RunScript: func(context.Context, string, string, string) (string, string, int, error) {
					return "fake script handler", "", 0, nil
				},
				Registered: func() []yokemcp.RegisteredCommand {
					run := func(context.Context, []string, string, string) (string, string, int) {
						return "fake registered handler", "", 0
					}
					return []yokemcp.RegisteredCommand{
						{Name: "offer_ledger", Run: run},
						{Name: "future_tool", Effects: []string{"read"}, Run: run},
					}
				},
			}
			runner.opts = opts
			runner.self = filepath.Join(t.TempDir(), "no-child-program")
			var handler http.Handler = runner
			if door == "outpost" {
				srv, err := yokemcp.BuildServer("bashy", "test", opts)
				if err != nil {
					t.Fatal(err)
				}
				srv.AddReceivingMiddleware(mcpOutpostCallerGate())
				mcp := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return srv },
					&mcpsdk.StreamableHTTPOptions{Stateless: true})
				handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !mcpOutpostAuthenticate(r) {
						http.Error(w, "unauthorized", http.StatusUnauthorized)
						return
					}
					mcp.ServeHTTP(w, r)
				})
			}
			for _, caller := range []struct {
				name, tier, denial string
			}{
				{"owner", "owner", ""},
				{"member", "member", "You are a member."},
				{"non-member", "account", "You are not a member."},
				{"unstamped", "", "You are not a member."},
				{"other-principal", "owner", "You are not a member."},
			} {
				if caller.name == "other-principal" && door != "hosted" {
					continue
				}
				for _, tool := range []struct {
					name, args, output string
					command            bool
				}{
					{"bashy", `{"script":"fake input"}`, "fake script handler", true},
					{"offer_ledger", "{}", "fake registered handler", false},
					{"list_tools", "{}", "tools", false},
					{"future_tool", "{}", "fake registered handler", true},
					{"run_tool", `{"name":"shape","args":["show","candidate"]}`, "", true},
				} {
					if tool.name == "run_tool" && caller.denial == "" {
						continue // The owner path is exercised with a fake script runner.
					}
					t.Run(caller.name+"/"+tool.name, func(t *testing.T) {
						arguments := tool.args
						if door == "hosted" && tool.name == "run_tool" {
							arguments = `{"name":"rm","args":["fixture"]}`
						}
						body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool.name + `","arguments":` + arguments + `}}`
						r := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", strings.NewReader(body))
						r.RemoteAddr = "127.0.0.1:1234"
						r.Header.Set("Content-Type", "application/json")
						r.Header.Set("Accept", "application/json, text/event-stream")
						id := mcpHostedFixtureIdentity(t.Name())
						stamp := gatewayShapeCaller{user: id.Caller, tier: caller.tier}
						if caller.name == "other-principal" {
							stamp.user = "different@example.test"
						}
						if caller.tier == "member" {
							stamp.circle = "team"
						}
						if door == "outpost" || caller.tier != "" {
							stamp.stamp(r)
						}
						if door == "hosted" {
							if caller.name == "member" && tool.name == "run_tool" {
								digest, ok := mcpHostedCallDigest(id, tool.name, json.RawMessage(arguments))
								if !ok {
									t.Fatal("fixture arguments cannot be bound to an approval")
								}
								id.Approval = &mcpHostedApproval{ApprovalID: "approved", Digest: digest, Effects: []string{"destroy"}}
							}
							r.Header.Set(mcpHostedHeader, mcpHostedToken(t, id, mcpHostedFixtureKey))
						}
						w := httptest.NewRecorder()
						handler.ServeHTTP(w, r)
						raw := w.Body.String()
						if w.Code != http.StatusOK {
							t.Fatalf("HTTP %d: %s", w.Code, raw)
						}
						for _, line := range strings.Split(raw, "\n") {
							if data, ok := strings.CutPrefix(line, "data: "); ok {
								raw = data
								break
							}
						}
						var reply struct {
							Result *mcpsdk.CallToolResult `json:"result"`
						}
						if err := json.Unmarshal([]byte(raw), &reply); err != nil || reply.Result == nil {
							t.Fatalf("expected tool reply, got %s (%v)", raw, err)
						}
						if tool.command && caller.denial != "" {
							if !reply.Result.IsError || !strings.Contains(raw, "runs commands and is owner-only") ||
								!strings.Contains(raw, caller.denial) || !strings.Contains(raw, "Ask the owner") {
								t.Fatalf("expected owner-only refusal, got %s", raw)
							}
							if door == "outpost" && tool.name == "run_tool" && !strings.Contains(raw, "shape_show") {
								t.Fatalf("refusal omitted the typed alternative: %s", raw)
							}
						} else if reply.Result.IsError || !strings.Contains(raw, tool.output) {
							t.Fatalf("expected dispatched %s, got %s", tool.name, raw)
						}
					})
				}
			}
		})
	}
}

func TestMCPIdentityRegistryReserved(t *testing.T) {
	ringDir(t)
	for _, name := range []string{"offer_ledger", "list_tools", "future_tool"} {
		writeRecord(t, fleet.Command{Name: name, Synopsis: "fixture", Exec: []string{"fixture"}})
	}
	for _, outpost := range []bool{true, false} {
		commands, err := mcpIdentityRegistry(outpost)()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"offer_ledger", "list_tools", "future_tool"} {
			found := slices.ContainsFunc(commands, func(command yokemcp.RegisteredCommand) bool {
				return command.Name == name
			})
			if found != (name == "future_tool") {
				t.Errorf("outpost=%t: custom %s present=%t", outpost, name, found)
			}
		}
	}
}
