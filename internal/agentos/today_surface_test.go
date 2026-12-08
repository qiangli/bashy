package agentos

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTodaySurfaceCatalog(t *testing.T) {
	cases := []struct {
		client, surface string
		want            string
	}{
		{"chatgpt", "desktop-chat", "inline"},
		{"claude", "web", "inline"},
		{"dots", "desktop-chat", "text"},
		{"duet", "desktop-chat", "text"},
		{"", "terminal", "text"},
		{"dots", "web", "text"},
		{"duet", "web", "text"},
		{"chatgpt", "mobile", "inline"},
		{"claude", "mobile", "inline"},
		{"gemini", "web", "text"},
	}
	for _, c := range cases {
		init := &mcp.InitializeParams{ClientInfo: &mcp.Implementation{Name: c.client}}
		if got, _ := todaySurface(init, c.surface); got != c.want {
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
	ui := &mcp.ClientCapabilities{Extensions: map[string]any{
		"io.modelcontextprotocol/ui": map[string]any{"mimeTypes": []string{roomCardMIME}},
	}}
	for _, c := range []struct {
		test, name, surface, mode, id, catalogSurface string
		caps                                          *mcp.ClientCapabilities
	}{
		{"chatgpt_fallback", "ChatGPT", "", "inline", "chatgpt", "desktop-chat", nil},
		{"claude_fallback", "claude", "desktop-chat", "inline", "claude", "desktop-chat", nil},
		{"dots_fallback", "dots", "desktop-chat", "text", "dots", "desktop-chat", nil},
		{"duet_fallback", "duet", "desktop-chat", "text", "duet", "desktop-chat", nil},
		{"terminal_fallback", "", "terminal", "text", "", "", nil},
		{"unknown_fallback", "fixture-client", "web", "text", "", "", nil},
		{"no_ui_keeps_catalog", "chatgpt", "web", "inline", "chatgpt", "web", &mcp.ClientCapabilities{}},
		{"no_ui_keeps_catalog_text", "dots", "web", "text", "dots", "web", &mcp.ClientCapabilities{}},
		{"ui_overrides_catalog", "duet", "desktop-chat", "inline", "duet", "desktop-chat", ui},
		{"unknown_with_ui", "fixture-client", "web", "inline", "", "", ui},
	} {
		t.Run(c.test, func(t *testing.T) {
			srv := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
			registerTodayCard(srv)
			ctx := context.Background()
			st, ct := mcp.NewInMemoryTransports()
			ss, err := srv.Connect(ctx, st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			client := mcp.NewClient(&mcp.Implementation{Name: c.name, Version: "1"}, &mcp.ClientOptions{Capabilities: c.caps})
			var transport mcp.Transport = ct
			if c.caps == nil {
				transport = todayLegacyTransport{ct}
			}
			cs, err := client.Connect(ctx, transport, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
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
			data, ok := result.StructuredContent.(map[string]any)
			if result.IsError || !ok {
				t.Fatalf("today did not return a structured document: %+v", result)
			}
			if data["surface"] != c.mode {
				t.Errorf("surface = %v, want %s", data["surface"], c.mode)
			}
			clientData := map[string]any{}
			if c.id != "" {
				clientData["id"] = c.id
				clientData["surface"] = c.catalogSurface
			}
			if !reflect.DeepEqual(data["client"], clientData) {
				t.Errorf("client = %v, want %v", data["client"], clientData)
			}
			b, _ := json.Marshal(data)
			var got todayDocument
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, doc) {
				t.Fatal("structured today document differs from fixture")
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

// The SDK always sends capabilities. Simulate a client that omits the field on the wire.
type todayLegacyTransport struct{ mcp.Transport }

func (t todayLegacyTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return todayLegacyConnection{conn}, nil
}

type todayLegacyConnection struct{ mcp.Connection }

func (c todayLegacyConnection) Write(ctx context.Context, msg jsonrpc.Message) error {
	if req, ok := msg.(*jsonrpc.Request); ok && req.Method == "initialize" {
		var params map[string]json.RawMessage
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return err
		}
		delete(params, "capabilities")
		wire, err := json.Marshal(params)
		if err != nil {
			return err
		}
		legacy := *req
		legacy.Params = wire
		msg = &legacy
	}
	return c.Connection.Write(ctx, msg)
}
