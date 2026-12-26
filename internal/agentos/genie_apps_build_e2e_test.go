// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// TestGenieAppsBuildE2E exercises both owner reviews and the real build,
// registry and command invocation through Genie. The fixture supplies the
// generated artifact at the resume boundary because production's reference
// fetch and tool transport require public HTTPS. It never changes those guards.
func TestGenieAppsBuildE2E(t *testing.T) {
	scratch := newGenieAppsTestHome(t)
	requireNoAgentAbove(t) // the stand-in owner's allow must be a person's
	const owner = "BASHY_PRINCIPAL=dhnt:human/fixture-owner"
	const app = "Fixture Calendar API"
	const publisher = "aspen.example"
	const reference = "https://" + publisher + "/api"
	const declaration = `name: Aspen
mode: http
method: GET
host: aspen.example
path: /items
effects: [read, net]
guide: Read calendar entries
arguments:
  - {name: page, type: int, required: true}
test:
  args: {page: "1"}
  path: /items?page=1
  status: 200
  body: fixture calendar entry
  expect: calendar entry
`
	writeFile := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fixtureApps := filepath.Join(scratch.workspace, "bundled", "apps")
	for _, file := range []string{"apps.bsh", "go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "bundled", "apps", file))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(filepath.Join(fixtureApps, file), data)
	}
	sources, err := os.ReadFile(filepath.Join("..", "..", "bundled", "apps", "sources.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(sources, &config); err != nil {
		t.Fatal(err)
	}
	config["sources"] = []any{}
	configData, err := yaml.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(filepath.Join(fixtureApps, "sources.yaml"), configData)
	today := time.Now().UTC()
	fact := func(field string, value any) map[string]any {
		return map[string]any{"field": field, "value": value, "source": reference, "date": today.Format(time.DateOnly)}
	}
	starters, err := json.Marshal(map[string]any{"schema": "bashy-app-records-v1", "records": []any{map[string]any{
		"name": app, "url": reference, "publisher": publisher, "verified": today.Format(time.DateOnly),
		"expires": today.AddDate(0, 0, 30).Format(time.DateOnly),
		"evidence": []any{fact("publisher", publisher), fact("route", map[string]any{
			"kind": "api", "address": reference, "api_endpoint": "https://" + publisher + "/",
		}), fact("terms", map[string]any{"route": "api", "allows": true})},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(filepath.Join(fixtureApps, "starters.yaml"), starters)
	writeFile(filepath.Join(scratch.state, "cligw", "token"), []byte("fixture\n"))
	appHash := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ToLower(app))))
	connection := filepath.Join(scratch.state, "apps", "connected", appHash+".json")
	command := "app-fixture-calendar-api-" + appHash[:8]

	var mu sync.Mutex
	var script, observed string
	var toolRequested bool
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "missing fixture credential", http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /health":
			fmt.Fprint(w, `{"version":"fixture"}`)
			return
		case "GET /v1/models":
			fmt.Fprint(w, `{"data":[{"id":"fixture","x_kind":"agent"}]}`)
			return
		case "POST /v1/chat/completions":
		default:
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
		delta, reason := map[string]any{"content": "APP_BUILD_STEP_OBSERVED"}, "stop"
		if !toolRequested {
			toolRequested = true
			wrapped := "@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction app_step() {\n  " + script + "\n}\napp_step"
			args, _ := json.Marshal(map[string]string{"script": wrapped})
			delta = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "build_fixture_step", "type": "function",
				"function": map[string]string{"name": "bashy", "arguments": string(args)},
			}}}
			reason = "tool_calls"
		} else {
			for _, message := range body.Messages {
				if message.Role == "tool" {
					_ = json.Unmarshal(message.Content, &observed)
				}
			}
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(fixture.Close)
	_, port, err := net.SplitHostPort(fixture.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	askDir := filepath.Join(scratch.home, "ask")
	doorEnv := []string{"BASHY_LLM_PORT=" + port, "GENIE_EXTERNAL_MODEL=fixture", "GENIE_MODEL_ID=fixture", "GENIE_EXTERNAL_CONTEXT=32768"}
	env := append(scratch.env, owner, "BASHY_HOME="+scratch.state, "BASHY_ASK_DIR="+askDir, "BASHY_ASK_NO_SOCKET=1",
		"BASHY_HINTS=off", "BASHY_ADVISOR=off", "OPENAI_BASE_URL="+fixture.URL+"/v1", "OPENAI_API_KEY=fixture", "GENIE_TOOLCHAINS=none")
	env = append(env, doorEnv...)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, scratch.bin, args...)
		cmd.Dir, cmd.Env = scratch.workspace, env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Bashy %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	turn := func(tool, prompt string) string {
		t.Helper()
		mu.Lock()
		script, observed, toolRequested = tool, "", false
		mu.Unlock()
		out := run("genie", "--", prompt)
		mu.Lock()
		defer mu.Unlock()
		if observed == "" || !strings.Contains(out, "APP_BUILD_STEP_OBSERVED") {
			t.Fatalf("Genie did not observe %q: %s\n%s", tool, observed, out)
		}
		return observed
	}
	appScript := filepath.Join(fixtureApps, "apps.bsh")
	register := []string{"commands", "add", "apps", "--set", "exec.0=" + scratch.bin, "--set", "exec.1=--bashsharp", "--set", "exec.2=" + appScript}
	for i, effect := range []string{"read", "write", "exec", "net"} {
		register = append(register, "--set", fmt.Sprintf("effects.%d=%s", i, effect))
	}
	appEnv := append([]string{owner, "BASHY_ASK_DIR=" + askDir, "BASHY_ASK_NO_SOCKET=1", "BASHY_SCRIPT_PATH=" + appScript}, doorEnv...)
	for i, value := range appEnv {
		register = append(register, "--set", fmt.Sprintf("env.%d=%s", i, value))
	}
	run(register...)
	run("apps", "list", "--json")

	type action struct {
		Schema        string `json:"schema"`
		Status        string `json:"status"`
		ApprovalID    string `json:"approval_id"`
		ApprovalToken string `json:"approval_token"`
		Digest        string `json:"digest"`
		Timings       []struct {
			Stage string `json:"stage"`
		} `json:"step_timings"`
	}
	build := func(prompt, status string) action {
		t.Helper()
		out := turn("bashy apps build --json -- '"+app+"'", prompt)
		_, payload, _ := strings.Cut(out, "\n")
		var result action
		if err := json.Unmarshal([]byte(payload), &result); err != nil || result.Schema != "bashy-app-action-v1" ||
			result.Status != status || len(result.Digest) != 64 {
			t.Fatalf("expected build status %q: %v\n%s", status, err, out)
		}
		return result
	}
	approve := func(result action) {
		t.Helper()
		if result.ApprovalID == "" || result.ApprovalToken == "" {
			t.Fatalf("missing approval for digest %s", result.Digest)
		}
		if _, err := os.Stat(connection); !os.IsNotExist(err) {
			t.Fatalf("connector registered before the owner decision: %v", err)
		}
		run("approve", "allow", result.ApprovalID, "--option", "allow", "--token", result.ApprovalToken)
		var review struct{ State string }
		view := run("approve", "show", result.ApprovalID, "--json")
		if err := json.Unmarshal([]byte(view), &review); err != nil || review.State != "allow" {
			t.Fatalf("owner approval did not settle: %v\n%s", err, view)
		}
	}
	candidate := build("Request a calendar connector build and wait for the owner.", "gated")
	approve(candidate)
	turn("cat > tool.yaml <<'APP_BUILD_DECLARATION'\n"+declaration+"APP_BUILD_DECLARATION", "Generate the fixture calendar connector declaration.")
	generated, err := os.ReadFile(filepath.Join(scratch.workspace, "tool.yaml"))
	if err != nil || string(generated) != declaration {
		t.Fatalf("Genie did not generate the fixture declaration: %v\n%s", err, generated)
	}
	pendingTool := filepath.Join(scratch.state, "apps", "pending", candidate.Digest, "tool.yaml")
	writeFile(pendingTool, generated)
	registration := build("Validate the generated calendar connector and wait for its registration review.", "gated")
	if registration.ApprovalID == candidate.ApprovalID || registration.Digest == candidate.Digest {
		t.Fatal("generated connector reused the candidate approval")
	}
	stages := map[string]bool{}
	for _, step := range registration.Timings {
		stages[step.Stage] = true
	}
	if !stages["tool_test"] || !stages["conform_lint"] {
		t.Fatalf("missing generated artifact validation: %+v", registration.Timings)
	}
	approve(registration)
	attached := build("Register the calendar connector after the owner approved it.", "connected")
	var installed struct {
		Digest       string `json:"digest"`
		SourceDigest string `json:"source_digest"`
		Command      string `json:"command"`
	}
	record, err := os.ReadFile(connection)
	if err != nil || json.Unmarshal(record, &installed) != nil || attached.Digest != registration.Digest ||
		installed.Digest != registration.Digest || installed.SourceDigest != candidate.Digest || installed.Command != command {
		t.Fatalf("registered connector did not preserve its approved digests: %v\n%s", err, record)
	}
	// Exercise the registered executable's argument and digest guards without
	// sending a request to the public host declared in the fixture artifact.
	if out := turn("bashy "+command+" page=invalid", "Use the registered fixture tool with a malformed page argument."); !strings.Contains(out, "invalid integer argument") {
		t.Fatalf("registered connector did not validate its typed argument: %s", out)
	}
	writeFile(pendingTool, append(generated, []byte("# fixture changes the reviewed bytes\n")...))
	if out := turn("bashy "+command+" page=1", "Try the registered tool after its declaration changed."); !strings.Contains(out, "tool changed after approval") {
		t.Fatalf("registered connector accepted a changed declaration: %s", out)
	}
}
