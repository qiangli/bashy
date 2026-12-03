package contactcard

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sync/atomic"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/qiangli/yoke/pkg/acp"
	"github.com/qiangli/yoke/pkg/fleet"
)

const fixtureBase = "https://contact-control:" + controlTLSPort

func mountTaskPeer(mux *http.ServeMux) {
	var calls atomic.Int64
	mux.HandleFunc("GET /agent-card", func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, http.StatusOK, a2a.AgentCard{
			Name: "Contact fixture", Version: "1",
			SupportedInterfaces: []*a2a.AgentInterface{{
				URL: fixtureBase + "/a2a", ProtocolBinding: a2a.TransportProtocolJSONRPC,
				ProtocolVersion: a2a.ProtocolVersion("1.0"),
			}},
		})
	})
	mux.HandleFunc("POST /a2a", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			http.Error(w, "invalid task request", http.StatusBadRequest)
			return
		}
		calls.Add(1)
		msg := a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart("fixture task complete"))
		jsonResponse(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0", "id": req.ID, "result": a2a.StreamResponse{Event: msg},
		})
	})
	mux.HandleFunc("GET /task-calls", func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, http.StatusOK, calls.Load())
	})
}

func TestSeedAgents(t *testing.T) {
	if os.Getenv("CONTACT_FIXTURE_MODE") != "seed" {
		t.Skip("sandbox fixture")
	}
	catalog := fleet.New()
	if err := catalog.SaveTool(fleet.Tool{
		Name: "fixture-agent", Kind: fleet.ToolKindCLI,
		CLI: fleet.ToolCLI{
			Binary: "/state/fixture-agent",
			Launch: fleet.ToolLaunch{
				Exec: "fixture-agent --model {model} {prompt}", ACPExec: "fixture-agent --model {model}",
				SteerExec: "fixture-agent --model {model}",
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a1", "a2"} {
		model := "fixture-" + name
		if err := catalog.SaveModel(fleet.Model{Name: model, Kind: "local", Source: "local", UpstreamID: model}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveAgent(fleet.Agent{Name: name, Tool: "fixture-agent", Model: model}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgent(t *testing.T) {
	if os.Getenv("CONTACT_FIXTURE_MODE") != "agent" {
		t.Skip("sandbox fixture")
	}
	agent := acp.NewAgent(acp.RunnerFunc(func(_ context.Context, _ acp.TurnRequest) (acp.TurnResponse, error) {
		return acp.TurnResponse{Text: "acknowledged", StopReason: acp.StopReasonEndTurn}, nil
	}), acp.AgentOptions{}, os.Stdin, os.Stdout)
	<-agent.Done()
	// Keep the Go test summary off the ACP stream.
	os.Exit(0)
}
