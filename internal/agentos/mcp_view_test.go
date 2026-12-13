package agentos

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/bashy/internal/mcpcard"
	yokemcp "github.com/qiangli/yoke/mcp"
)

func TestMCPCommandViewMeta(t *testing.T) {
	for _, raw := range []string{"plain text", "", "{bad", "{} trailing"} {
		if got := mcpCommandViewMeta("sample", nil, raw); got != nil {
			t.Fatalf("%q: %v", raw, got)
		}
	}
	got := mcpCommandViewMeta("sample", []string{"--json"}, "{\"count\":2}\n")
	view, ok := got[mcpcard.ViewSchema].(mcpcard.View)
	if !ok || view.Title != "sample --json" || len(view.Blocks) == 0 {
		t.Fatalf("%+v", got)
	}
}

func TestMCPRegisteredViewPreservesOutputAndOwnUI(t *testing.T) {
	const raw = "{\"count\":2}\n"
	commands := []yokemcp.RegisteredCommand{
		{Name: "sample", Synopsis: "sample", Effects: []string{"pure"}, Run: func(context.Context, []string, string, string) (string, string, int) { return raw, "", 0 }},
		{Name: "custom", Synopsis: "custom", Effects: []string{"pure"}, UI: &yokemcp.CommandUI{HTML: "<main>custom</main>"}, Run: func(context.Context, []string, string, string) (string, string, int) { return raw, "", 0 }},
	}
	run := func(enabled bool) (*mcpsdk.CallToolResult, *mcpsdk.ListToolsResult) {
		opts, err := mcpOptionsWithRegistry("", "all", func() ([]yokemcp.RegisteredCommand, error) { return commands, nil })
		if err != nil {
			t.Fatal(err)
		}
		if !enabled {
			yokemcp.SetDefaultCommandUI(nil)
			yokemcp.SetCommandResultMeta(nil)
		}
		opts.Policy.Audit = func(yokemcp.Record) {}
		ctx, client, _ := mcpFrontClient(t, opts)
		list, err := client.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if enabled {
			for uri, want := range map[string]string{"ui://bashy/view": mcpcard.AppHTML(), "ui://bashy/custom": "<main>custom</main>"} {
				resource, err := client.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: uri})
				if err != nil || len(resource.Contents) != 1 || resource.Contents[0].Text != want {
					t.Fatalf("resource %s: %+v %v", uri, resource, err)
				}
			}
		}
		result, err := client.CallTool(ctx, &mcpsdk.CallToolParams{Name: "sample"})
		if err != nil || result.IsError {
			t.Fatalf("%v %+v", err, result)
		}
		return result, list
	}
	baseline, _ := run(false)
	result, list := run(true)
	if !reflect.DeepEqual(baseline.Content, result.Content) || !reflect.DeepEqual(baseline.StructuredContent, result.StructuredContent) {
		t.Fatal("view changed output")
	}
	if result.Meta[mcpcard.ViewSchema] == nil {
		t.Fatal("missing view")
	}
	found := map[string]string{}
	for _, tool := range list.Tools {
		if ui, ok := tool.Meta["ui"].(map[string]any); ok {
			found[tool.Name], _ = ui["resourceUri"].(string)
		}
	}
	if found["sample"] != "ui://bashy/view" || found["custom"] != "ui://bashy/custom" {
		b, _ := json.Marshal(found)
		t.Fatalf("%s", b)
	}
}
