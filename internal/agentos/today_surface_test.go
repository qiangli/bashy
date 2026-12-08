package agentos

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTodaySurfaceCatalog(t *testing.T) {
	cases := []struct {
		client, surface  string
		machine, outpost bool
		want             string
	}{
		{"chatgpt", "desktop-chat", true, false, "inline"},
		{"claude", "web", false, true, "inline"},
		{"dots", "desktop-chat", true, false, "window"},
		{"duet", "desktop-chat", true, false, "window"},
		{"", "terminal", true, false, "text"},
		{"dots", "web", false, true, "link"},
		{"duet", "web", true, true, "link"},
		{"chatgpt", "mobile", true, true, "link"},
		{"claude", "mobile", false, false, "link"},
		{"gemini", "web", false, false, "link"},
	}
	for _, c := range cases {
		if got := todaySurface(c.client, c.surface, c.machine, c.outpost); got != c.want {
			t.Errorf("%s/%s: %s, want %s", c.client, c.surface, got, c.want)
		}
	}
}

func TestTodayCardFixtureOrder(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "today", "testdata", "today.json"))
	if err != nil {
		t.Fatal(err)
	}
	old := todayRead
	todayRead = func(context.Context) ([]byte, error) { return raw, nil }
	t.Cleanup(func() { todayRead = old })
	var doc todayDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := []string{}
	for _, section := range doc.Sections {
		for _, item := range section.Items {
			want = append(want, item.ID)
		}
	}
	for _, c := range []struct {
		name, surface string
		machine       bool
	}{{"chatgpt", "desktop-chat", true}, {"claude", "desktop-chat", true}, {"dots", "desktop-chat", true}, {"duet", "desktop-chat", true}, {"", "terminal", true}} {
		t.Run(c.name, func(t *testing.T) {
			srv := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
			registerTodayCard(srv, c.machine, false)
			ctx := context.Background()
			st, ct := mcp.NewInMemoryTransports()
			ss, err := srv.Connect(ctx, st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			cs, err := mcp.NewClient(&mcp.Implementation{Name: c.name, Version: "1"}, nil).Connect(ctx, ct, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			resources, err := cs.ListResources(ctx, nil)
			if err != nil || len(resources.Resources) != 1 || resources.Resources[0].URI != todayCardURI {
				t.Fatalf("resource: %v %+v", err, resources)
			}
			card, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: todayCardURI})
			if err != nil || !strings.Contains(card.Contents[0].Text, "ui/initialize") {
				t.Fatalf("card: %v", err)
			}
			result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "today", Arguments: map[string]any{"surface": c.surface}})
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(result.StructuredContent)
			var got todayDocument
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			ids := []string{}
			for _, section := range got.Sections {
				for _, item := range section.Items {
					ids = append(ids, item.ID)
				}
			}
			if !reflect.DeepEqual(ids, want) {
				t.Fatalf("ids %v want %v", ids, want)
			}
			text := result.Content[0].(*mcp.TextContent).Text
			for _, id := range want {
				if !strings.Contains(text, id) {
					t.Fatalf("text omits %s", id)
				}
			}
		})
	}
}
