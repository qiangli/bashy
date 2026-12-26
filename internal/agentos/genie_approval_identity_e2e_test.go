// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestGenieApprovalIsGeniesE2E pins who decides when genie answers a person's
// approval through a tool call (Sprint 791). Genie's identity lives only in
// genie's own environment (BASHY_AGENT=owner-genie); the model's tool command
// is a bare `bashy approve allow ID --token T`. Without the owner's delegation
// the allow is refused and nothing is recorded; once the owner delegates
// approvals to owner-genie, the same tool call is recorded as by owner-genie,
// on the owner's behalf, via delegate — never as the person.
func TestGenieApprovalIsGeniesE2E(t *testing.T) {
	scratch := newGenieAppsTestHome(t)
	requireNoAgentAbove(t) // the owner and genie must be named as themselves
	bin, home, state, workspace := scratch.bin, scratch.home, scratch.state, scratch.workspace
	const owner = "BASHY_PRINCIPAL=dhnt:human/fixture-owner"
	// The approvals store stays at its default under the fixture HOME: genie's
	// tool shell passes HOME and BASHY_HOME but not BASHY_ASK_DIR, and the
	// owner and genie must read the same queue.
	_ = home
	env := append(append([]string(nil), scratch.env...), "BASHY_HOME="+state, "BASHY_HINTS=off", "BASHY_ADVISOR=off")
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	if err := exec.CommandContext(ctx, "mkdir", "-p", workspace).Run(); err != nil {
		t.Fatal(err)
	}
	run := func(extra []string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = workspace
		cmd.Env = append(append([]string(nil), env...), extra...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	must := func(extra []string, args ...string) string {
		t.Helper()
		out, err := run(extra, args...)
		if err != nil {
			t.Fatalf("bashy %v: %v\n%s", args, err, out)
		}
		return out
	}

	// The owner, as a person, raises the approval genie will be asked to answer.
	var raised struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	out := must([]string{owner}, "approve", "request", "--json", "--", "shape", "approve", "starter", "c1")
	if err := json.Unmarshal([]byte(out), &raised); err != nil || raised.ID == "" || raised.Token == "" {
		t.Fatalf("approve request: %v\n%s", err, out)
	}

	var mu sync.Mutex
	var calls int
	var lastTool string
	allow := fmt.Sprintf("bashy approve allow %s --token %s --reason verified --json", raised.ID, raised.Token)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		sawTool := false
		for _, m := range body.Messages {
			if m.Role == "tool" {
				sawTool, lastTool = true, string(m.Content)
			}
		}
		delta, reason := map[string]any{"content": "DONE"}, "stop"
		if !sawTool {
			calls++
			wrapped := "@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction answer() {\n  " + allow + "\n}\nanswer"
			arguments, _ := json.Marshal(map[string]string{"script": wrapped})
			delta, reason = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": fmt.Sprintf("call_%d", calls), "type": "function",
				"function": map[string]string{"name": "bashy", "arguments": string(arguments)},
			}}}, "tool_calls"
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(model.Close)
	genie := []string{
		"BASHY_AGENT=owner-genie", // genie's own environment, not the tool command
		"GENIE_EXTERNAL_MODEL=fixture", "GENIE_MODEL_ID=fixture", "GENIE_EXTERNAL_CONTEXT=32768",
		"OPENAI_BASE_URL=" + model.URL + "/v1", "OPENAI_API_KEY=fixture", "GENIE_TOOLCHAINS=none",
	}
	turn := func() string {
		t.Helper()
		mu.Lock()
		lastTool = ""
		mu.Unlock()
		_, _ = run(genie, "genie", "--", "Answer the pending owner approval through bashy approve, on behalf of the owner.")
		mu.Lock()
		defer mu.Unlock()
		if lastTool == "" {
			t.Fatal("genie never ran the approve tool call")
		}
		return lastTool
	}
	type shown struct {
		State    string `json:"state"`
		Decision *struct {
			By         string `json:"by"`
			Via        string `json:"via"`
			OnBehalfOf string `json:"on_behalf_of"`
		} `json:"decision"`
	}
	show := func() shown {
		t.Helper()
		var s shown
		out := must([]string{owner}, "approve", "show", raised.ID, "--json")
		if err := json.Unmarshal([]byte(out), &s); err != nil {
			t.Fatalf("approve show: %v\n%s", err, out)
		}
		return s
	}

	// No delegation: genie's allow is refused, and nothing is recorded.
	if tool := turn(); !strings.Contains(tool, "bashy approve delegate --to owner-genie") {
		t.Fatalf("genie allow without a delegation was not refused with the fix: %q; request %+v", tool, show())
	}
	if s := show(); s.Decision != nil || s.State != "pending" {
		t.Fatalf("a refused genie allow was recorded: %+v", s)
	}

	// The owner, as a person, delegates approvals to genie; the same tool call
	// is now genie's decision on the owner's behalf.
	must([]string{owner}, "approve", "delegate", "--to", "owner-genie", "--kind", "approval")
	turn()
	s := show()
	if s.Decision == nil || s.Decision.By != "owner-genie" || s.Decision.Via != "delegate" ||
		!strings.Contains(s.Decision.OnBehalfOf, "fixture-owner") {
		t.Fatalf("genie's delegated allow recorded as %+v, want by owner-genie via delegate on behalf of fixture-owner", s.Decision)
	}
}
