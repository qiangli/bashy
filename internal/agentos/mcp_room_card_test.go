package agentos

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func roomCardSession(t *testing.T, backend roomCardBackend) (context.Context, *mcpsdk.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	srv := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture", Version: "1"}, nil)
	for _, name := range []string{"chat_read", "room_read", "meet"} {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: name}, func(context.Context, *mcpsdk.CallToolRequest, struct{}) (*mcpsdk.CallToolResult, any, error) {
			return &mcpsdk.CallToolResult{StructuredContent: map[string]any{"circle": "circle", "room": "room"}}, nil, nil
		})
	}
	registerRoomCard(srv, backend)
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "fixture", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close(); ss.Close(); cancel() })
	return ctx, cs
}

func TestRoomCardResourceAndVisibility(t *testing.T) {
	ctx, cs := roomCardSession(t, roomCardBackend{})
	listed, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Resources) != 1 || listed.Resources[0].URI != "ui://bashy/room-card" {
		t.Fatalf("resources: %+v", listed)
	}
	r, err := cs.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: roomCardURI})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Contents) != 1 || r.Contents[0].MIMEType != "text/html;profile=mcp-app" || !strings.Contains(r.Contents[0].Text, "ui/initialize") {
		t.Fatalf("resource: %+v", r)
	}
	for _, forbidden := range []string{"setInterval(", "setTimeout(", "fetch(", "<script src=", "ui/message"} {
		if strings.Contains(r.Contents[0].Text, forbidden) {
			t.Fatal(forbidden)
		}
	}
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, tool := range list.Tools {
		if tool.Name == "chat_read" || tool.Name == "room_read" || tool.Name == "meet" || tool.Name == "room_post_as_person" {
			b, _ := json.Marshal(tool.Meta)
			if !strings.Contains(string(b), roomCardURI) {
				t.Fatalf("missing UI metadata: %s", b)
			}
			if tool.Name == "room_post_as_person" && (!strings.Contains(string(b), `"visibility":["app"]`) || strings.Contains(string(b), `"model"`)) {
				t.Fatalf("model-visible: %s", b)
			}
			found[tool.Name] = true
		}
	}
	if len(found) != 4 {
		t.Fatal(found)
	}
}

func TestRoomCardBufferAndPersonSeat(t *testing.T) {
	posted := make(chan map[string]any, 1)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing credential")
		}
		if r.Method == "POST" {
			var p map[string]any
			json.NewDecoder(r.Body).Decode(&p)
			posted <- p
			w.WriteHeader(201)
			w.Write([]byte(`{"id":"one"}`))
			return
		}
		if r.URL.Query().Get("seat") != "human@profile-fixture" {
			t.Error("wrong seat")
		}
		if strings.HasSuffix(r.URL.Path, "/wait") {
			if r.URL.Query().Get("timeout") != "25" {
				t.Error("timeout")
			}
			select {
			case p := <-posted:
				json.NewEncoder(w).Encode(map[string]any{"posts": []any{p}, "cursor": "next"})
			case <-time.After(30 * time.Millisecond):
				w.Write([]byte(`{"posts":[],"cursor":"next"}`))
			}
			return
		}
		w.Write([]byte(`{"posts":[{"room":"room","id":"old","from":"peer@fixture","to":["human@profile-fixture"],"body":"hello"}],"cursor":"start"}`))
	}))
	defer hub.Close()
	backend := roomCardBackend{identity: func(context.Context, *mcpsdk.CallToolRequest) (roomCardAccount, error) {
		return roomCardAccount{base: hub.URL, token: "fixture", profile: "profile-fixture"}, nil
	}}
	ctx, cs := roomCardSession(t, backend)
	args := map[string]any{"circle": "circle", "room": "room"}
	read := mcpSessionCall(t, ctx, cs, "room_card_read", args)
	raw, _ := json.Marshal(read)
	if read.IsError || !strings.Contains(string(raw), hub.URL+"/rooms/circle/room") {
		t.Fatalf("read: %s", raw)
	}
	wait := make(chan *mcpsdk.CallToolResult, 1)
	go func() {
		r, e := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "room_card_wait", Arguments: map[string]any{"circle": "circle", "room": "room", "after": "start"}})
		if e != nil {
			t.Error(e)
		}
		wait <- r
	}()
	post := mcpSessionCall(t, ctx, cs, "room_post_as_person", map[string]any{"circle": "circle", "room": "room", "id": "one", "to": []string{"peer@fixture"}, "text": "hello"})
	if post.IsError {
		t.Fatal(post)
	}
	result := <-wait
	raw, _ = json.Marshal(result)
	if result == nil || result.IsError || !strings.Contains(string(raw), "human@profile-fixture") {
		t.Fatalf("wait: %s", raw)
	}
	empty := mcpSessionCall(t, ctx, cs, "room_card_wait", map[string]any{"circle": "circle", "room": "room", "after": "next"})
	raw, _ = json.Marshal(empty)
	if empty.IsError || !strings.Contains(string(raw), `"posts":[]`) {
		t.Fatalf("empty: %s", raw)
	}
}

func TestRoomCardModelCallRefused(t *testing.T) {
	req := &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{Name: "room_post_as_person"}, Extra: &mcpsdk.RequestExtra{Header: http.Header{mcpGatewayTaskHeader: []string{"model-task"}}}}
	if err := roomCardPersonAllowed(req); err == nil || !strings.Contains(err.Error(), "chat_send") {
		t.Fatalf("model call: %v", err)
	}
}

func TestRoomCardRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"nonmember", `{"code":"forbidden","error":"not a circle member","fix":"bashy contacts sync"}`, "bashy contacts sync", 403},
		{"missing cursor", `{"posts":[]}`, "cursor", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); w.Write([]byte(tc.body)) }))
			defer hub.Close()
			backend := roomCardBackend{identity: func(context.Context, *mcpsdk.CallToolRequest) (roomCardAccount, error) {
				return roomCardAccount{base: hub.URL, token: "fixture", profile: "fixture"}, nil
			}}
			ctx, cs := roomCardSession(t, backend)
			result := mcpSessionCall(t, ctx, cs, "room_card_wait", map[string]any{"circle": "circle", "room": "room"})
			raw, _ := json.Marshal(result)
			if !result.IsError || !strings.Contains(string(raw), tc.want) {
				t.Fatalf("refusal: %s", raw)
			}
		})
	}
}

func TestRoomCardHostedIdentityFailsClosed(t *testing.T) {
	_, err := roomCardForMode(false, true).identity(context.Background(), &mcpsdk.CallToolRequest{})
	if err == nil || !strings.Contains(err.Error(), "profile-bound") || !strings.Contains(err.Error(), "hosts()") {
		t.Fatal(err)
	}
}

func TestRoomCardReadToolFallback(t *testing.T) {
	backend := roomCardBackend{identity: func(context.Context, *mcpsdk.CallToolRequest) (roomCardAccount, error) {
		return roomCardAccount{base: "https://hub.example", profile: "fixture"}, nil
	}}
	ctx, cs := roomCardSession(t, backend)
	for _, name := range []string{"chat_read", "room_read", "meet"} {
		result := mcpSessionCall(t, ctx, cs, name, struct{}{})
		raw, _ := json.Marshal(result.Content)
		if !strings.Contains(string(raw), "https://hub.example/rooms/circle/room") {
			t.Fatalf("%s fallback: %s", name, raw)
		}
	}
}
