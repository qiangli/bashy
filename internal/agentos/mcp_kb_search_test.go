package agentos

import (
	"encoding/json"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/kb"
)

func TestKBSearchMountedAndCallable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_KB_DEFAULTS_DIR", t.TempDir())
	dir := t.TempDir()
	if err := kb.Open(dir).Write(&kb.Page{
		Slug: "fixture-page", Type: kb.TypeFact,
		Title: "Amber kite fixture", Description: "An amber kite used for the search fixture.",
		Body: "The amber kite is visible from the field.",
	}, "add"); err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"default", "all", "kb_search"} {
		opts, err := mcpOptions("", profile)
		if err != nil {
			t.Fatal(err)
		}
		opts.Policy.Audit = func(yokemcp.Record) {}
		ctx, client, _ := mcpFrontClient(t, opts)
		listed, err := client.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, command := range listed.Tools {
			if command.Name == "kb_search" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("profile %s: kb_search listed %d times", profile, count)
		}
		if profile != "default" {
			continue
		}
		res, err := client.CallTool(ctx, &mcpsdk.CallToolParams{
			Name: "kb_search", Arguments: map[string]any{"query": "amber kite", "mode": "lexical", "dir": dir},
		})
		if err != nil || res.IsError {
			t.Fatalf("kb_search call: %v %+v", err, res)
		}
		data, _ := json.Marshal(res.StructuredContent)
		var out yokemcp.RunToolOutput
		if err := json.Unmarshal(data, &out); err != nil || out.ExitCode != 0 {
			t.Fatalf("kb_search output: %v %+v", err, out)
		}
		if !json.Valid([]byte(out.Stdout)) {
			t.Fatalf("kb_search returned invalid JSON: %q", out.Stdout)
		}
		if !strings.Contains(out.Stdout, "fixture-page") {
			t.Fatalf("kb_search missed the fixture: %q", out.Stdout)
		}
	}
	if !mcpBoundedTool("kb_search", true) || mcpBoundedTool("kb_search", false) {
		t.Fatal("kb_search caller gate classification changed")
	}
}
