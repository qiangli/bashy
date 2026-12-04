// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestGenieAppsRoutesE2E uses the shipped route policy with reviewed fixture
// records. Suggest reads the catalog locally without visiting publishers.
func TestGenieAppsRoutesE2E(t *testing.T) {
	scratch := newGenieAppsTestHome(t)
	apps, err := filepath.Abs(filepath.Join("..", "..", "examples", "apps", "apps.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	appData := filepath.Join(scratch.workspace, "examples", "apps")
	if err := os.MkdirAll(appData, 0o700); err != nil {
		t.Fatal(err)
	}
	sources, err := os.ReadFile(filepath.Join(filepath.Dir(apps), "sources.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appData, "sources.yaml"), sources, 0o600); err != nil {
		t.Fatal(err)
	}

	const blocked = "Fixture Blocked Calendar"
	const setupLink = "https://blocked.example/setup"
	const setupStep = "Open the manual calendar setup."
	const termsLink = "https://blocked.example/terms"
	today := time.Now().UTC()
	fact := func(field, source string, value any) map[string]any {
		return map[string]any{"field": field, "value": value, "source": source, "date": today.Format(time.DateOnly)}
	}
	tests := []struct {
		name, publisher, route, next, address string
		evidence                              []map[string]any
	}{
		{"Fixture Site Calendar", "portal.example", "site", "add", "https://portal.example/", []map[string]any{
			fact("site_description", "https://portal.example/agents.txt", map[string]any{"address": "https://portal.example/"}),
			fact("route", "https://portal.example/cli", map[string]any{"kind": "cli", "address": "https://portal.example/cli", "requires": "fixture-cli"}),
			fact("terms", "https://portal.example/terms", map[string]any{"route": "site", "allows": true}),
		}},
		{"Fixture Channel Calendar", "slack.com", "channel", "add", "https://api.slack.com/bot-users", []map[string]any{
			fact("route", "https://api.slack.com/bot-users", map[string]any{"kind": "channel", "address": "https://api.slack.com/bot-users", "adapter": "slack", "access": "account"}),
		}},
		{"Fixture Browser Calendar", "browser.example", "browser", "guide", "https://browser.example/setup", []map[string]any{
			fact("route", "https://browser.example/setup", map[string]any{"kind": "browser", "address": "https://browser.example/setup"}),
			fact("terms", "https://browser.example/terms", map[string]any{"route": "browser", "allows": true}),
		}},
		{blocked, "blocked.example", "guide", "guide", "", []map[string]any{
			fact("route", setupLink, map[string]any{"kind": "browser", "address": setupLink}),
			fact("terms", termsLink, map[string]any{"route": "browser", "allows": false}),
			fact("setup", setupLink, map[string]any{"step": setupStep}),
		}},
	}
	var records []map[string]any
	for _, tc := range tests {
		website := "https://" + tc.publisher + "/"
		evidence := []map[string]any{fact("publisher", website, tc.publisher), fact("topics", website, []string{"calendar"})}
		records = append(records, map[string]any{
			"name": tc.name, "url": website, "publisher": tc.publisher, "verified": today.Format(time.DateOnly),
			"expires": today.AddDate(0, 0, 30).Format(time.DateOnly), "evidence": append(evidence, tc.evidence...),
		})
	}
	starters, err := json.Marshal(map[string]any{"schema": "bashy-app-records-v1", "records": records})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appData, "starters.yaml"), starters, 0o600); err != nil {
		t.Fatal(err)
	}

	const script = "@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction app_step() {\n" +
		"  bashy apps suggest --json -- calendar && bashy apps add --json -- '" + blocked + "'\n}\napp_step"
	args, err := json.Marshal(map[string]string{"script": script})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var observed string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "missing fixture credential", http.StatusUnauthorized)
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
		delta, reason := map[string]any{"content": "APP_ROUTES_OBSERVED"}, "stop"
		for _, message := range body.Messages {
			if message.Role == "tool" {
				if err := json.Unmarshal(message.Content, &observed); err != nil {
					http.Error(w, "invalid tool observation", http.StatusBadRequest)
					return
				}
			}
		}
		if observed == "" {
			delta = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "fixture_routes", "type": "function",
				"function": map[string]string{"name": "bashy", "arguments": string(args)},
			}}}
			reason = "tool_calls"
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(model.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	env := append(scratch.env, "BASHY_HOME="+scratch.state, "BASHY_HINTS=off", "BASHY_ADVISOR=off",
		"GENIE_EXTERNAL_MODEL=fixture", "GENIE_MODEL_ID=fixture", "GENIE_EXTERNAL_CONTEXT=32768",
		"OPENAI_BASE_URL="+model.URL+"/v1", "OPENAI_API_KEY=fixture", "GENIE_TOOLCHAINS=none")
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
	run("commands", "add", "apps", "--set", "exec.0="+scratch.bin, "--set", "exec.1=--bashsharp",
		"--set", "exec.2="+apps, "--set", "effects.0=read", "--set", "effects.1=write",
		"--set", "effects.2=exec", "--set", "effects.3=net")
	run("apps", "list", "--json")
	result := run("genie", "--", "Suggest calendar apps and show what happens when I try to add the restricted fixture.")
	mu.Lock()
	output := observed
	mu.Unlock()
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 3 || lines[0] != "exit 0" || !strings.Contains(result, "APP_ROUTES_OBSERVED") {
		t.Fatalf("missing successful Genie route observations: %s\n%s", output, result)
	}

	type candidate struct {
		Name       string
		Route      string
		NextAction string `json:"next_action"`
		Routes     []string
		Artifact   *struct{ Address string }
	}
	var suggestions struct {
		Schema, Status string
		Candidates     []candidate
	}
	if err := json.Unmarshal([]byte(lines[1]), &suggestions); err != nil || suggestions.Schema != "bashy-app-action-v1" ||
		suggestions.Status != "ok" || len(suggestions.Candidates) != len(tests) {
		t.Fatalf("unexpected Genie app suggestions: %v\n%s", err, lines[1])
	}
	candidates := make(map[string]candidate, len(suggestions.Candidates))
	for _, app := range suggestions.Candidates {
		candidates[app.Name] = app
	}
	for _, tc := range tests {
		app := candidates[tc.name]
		if app.Route != tc.route || app.NextAction != tc.next {
			t.Errorf("%s: got %s/%s, want %s/%s", tc.name, app.Route, app.NextAction, tc.route, tc.next)
		}
		if tc.address == "" {
			if app.Artifact != nil || len(app.Routes) != 0 {
				t.Errorf("%s: restricted route exposes an artifact or allowed route: %+v", tc.name, app)
			}
		} else if app.Artifact == nil || app.Artifact.Address != tc.address {
			t.Errorf("%s: expected artifact at %s, got %+v", tc.name, tc.address, app.Artifact)
		}
	}
	if routes := candidates["Fixture Site Calendar"].Routes; !slices.Contains(routes, "cli") {
		t.Errorf("site did not take priority over the CLI alternative: allowed routes %v", routes)
	}
	var guide struct {
		Schema, Status, Name, Route string
		ApprovalID                  string `json:"approval_id"`
		Guide                       struct {
			Link        string
			Steps       []string
			TermsStatus string   `json:"terms_status"`
			TermsLinks  []string `json:"terms_links"`
		}
	}
	if err := json.Unmarshal([]byte(lines[2]), &guide); err != nil || guide.Schema != "bashy-app-action-v1" ||
		guide.Status != "guide" || guide.Name != blocked || guide.Route != "guide" || guide.ApprovalID != "" ||
		guide.Guide.Link != setupLink || len(guide.Guide.Steps) == 0 || guide.Guide.Steps[0] != setupStep ||
		guide.Guide.TermsStatus != "restricted" || len(guide.Guide.TermsLinks) != 1 || guide.Guide.TermsLinks[0] != termsLink {
		t.Fatalf("unexpected restricted browser guide: %v\n%s", err, lines[2])
	}
	if _, err := os.Stat(filepath.Join(scratch.state, "apps", "connected")); !os.IsNotExist(err) {
		t.Fatalf("route suggestions or guide attempted to persist a connection: %v", err)
	}
}
