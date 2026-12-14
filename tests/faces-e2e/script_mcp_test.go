//go:build e2e

package facese2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A vendor asks for sprint stories and shaping in a single ui invocation.
// Only its app receives the document. The model sees a short receipt.
func TestScriptMCPAndHub(t *testing.T) {
	home, command, run := scriptSandbox(t)
	ctx := t.Context()
	run("git", "init", "-q")
	var sprint struct {
		Result struct {
			Number int `json:"sprint"`
		}
	}
	if err := json.Unmarshal([]byte(run("sprint", "add", "Vendor fixture", "--json")), &sprint); err != nil {
		t.Fatal(err)
	}
	const story = "Only the reader sees this story"
	run("todo", "add", story, "--sprint", strconv.Itoa(sprint.Result.Number))
	const script = "sprint board --json; shape status --all --json"
	cmd := command("mcp", "serve", "--tools", "ui")
	var log bytes.Buffer
	cmd.Stderr = &log
	client := mcp.NewClient(&mcp.Implementation{Name: "fake-vendor", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect: %v %s", err, &log)
	}
	defer session.Close()
	app, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "ui://bashy/view"})
	if err != nil || len(app.Contents) != 1 || !strings.Contains(app.Contents[0].Text, "bashy/ui-refresh") {
		t.Fatalf("generic view unavailable: %v", err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "ui", Arguments: map[string]any{"args": []string{"-c", script, "--json"}}})
	if err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("ui: %v %+v", err, result)
	}
	receipt := result.Content[0].(*mcp.TextContent).Text
	structured, _ := json.Marshal(result.StructuredContent)
	if len(receipt) > 512 || !strings.Contains(receipt, "sprint board") || !strings.Contains(receipt, "shape status") || strings.Contains(receipt, "<") || strings.Contains(receipt, story) || bytes.Contains(structured, []byte(story)) {
		t.Fatalf("model saw %q / %s", receipt, structured)
	}
	doc, _ := json.Marshal(result.Meta[viewSchema])
	assertSchema(t, "script", string(doc))
	if !bytes.Contains(doc, []byte(story)) || result.Meta["bashy/ui-refresh"] == nil {
		t.Fatalf("inline page or refresh missing: %.600s", doc)
	}

	// A fake hub serves exactly the last PUT to every browser refresh.
	var mu sync.Mutex
	pages := map[string]string{}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/profile" {
			io.WriteString(w, `{"id":"faces-person"}`)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/view/") {
			io.WriteString(w, pages[strings.TrimPrefix(r.URL.Path, "/view/")])
			return
		}
		if r.Method != http.MethodPut || !strings.HasPrefix(r.URL.Path, "/api/v1/content/view/") || r.Header.Get("Authorization") != "Bearer faces-token" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.Error(w, "bad request", 400)
			return
		}
		var payload struct{ Body string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		pages[strings.TrimPrefix(r.URL.Path, "/api/v1/content/view/")] = payload.Body
	}))
	defer hub.Close()
	writeFixture(t, filepath.Join(home, "config", "outpost", "agent.json"), fmt.Sprintf(`{"cloudbox":{"portal_url":%q,"token":"faces-token"}}`, hub.URL))
	const counted = "echo run >> counter; " + script
	run("ui", "save", "saved-review", "-c", counted)
	for i, args := range [][]string{{"ui", "push", "-c", counted, "--key", "review"}, {"ui", "push", "saved-review"}} {
		lines := strings.Split(run(args...), "\n")
		if len(lines) < 2 || !strings.HasPrefix(lines[0], hub.URL+"/view/") {
			t.Fatalf("bad hub receipt: %q", lines)
		}
		for range 2 {
			response, err := hub.Client().Get(lines[0])
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			page := string(body)
			if err != nil || !strings.Contains(page, story) || strings.Contains(page, "counter") || strings.Contains(page, "<script") || strings.Contains(page, "tools/call") {
				t.Fatalf("invalid snapshot: %v %.200s", err, page)
			}
		}
		data, err := os.ReadFile(filepath.Join(home, "counter"))
		if err != nil || string(data) != strings.Repeat("run\n", i+1) {
			t.Fatalf("unexpected script executions: %q, %v", data, err)
		}
	}
}
