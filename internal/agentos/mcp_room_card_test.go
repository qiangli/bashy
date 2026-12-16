package agentos

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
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
				json.NewEncoder(w).Encode(map[string]any{"posts": []any{map[string]any{"room": "room", "id": "old", "body": "hello"}, p, p}, "cursor": "next"})
			case <-time.After(30 * time.Millisecond):
				w.Write([]byte(`{"posts":[],"cursor":"next"}`))
			}
			return
		}
		if strings.HasSuffix(r.URL.Path, "/rooms") {
			w.Write([]byte(`{"rooms":[{"room":"room","roster":["peer@fixture","quiet@fixture"]}]}`))
			return
		}
		w.Write([]byte(`{"posts":[{"room_id":"room","id":"old","from":"peer@fixture","body":"hello"}],"next":""}`))
	}))
	defer hub.Close()
	backend := roomCardBackend{identity: func(context.Context, *mcpsdk.CallToolRequest) (roomCardAccount, error) {
		return roomCardAccount{base: hub.URL, token: "fixture", profile: "profile-fixture", seat: "human@profile-fixture"}, nil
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
				return roomCardAccount{base: hub.URL, token: "fixture", profile: "fixture", seat: "human@fixture"}, nil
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
		return roomCardAccount{base: "https://hub.example", profile: "fixture", seat: "human@fixture", token: "browser-fixture"}, nil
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

func TestRoomCardOutpostHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BASHY_MEET_DIR", dir)
	for _, room := range []string{"room", "empty", "foreign"} {
		circle := "circle"
		if room == "foreign" {
			circle = "other"
		}
		d := filepath.Join(dir, room)
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
		state := `{"id":"` + room + `","shared":true,"owned_storage_circle":"` + circle + `","participants":["peer@fixture","quiet@fixture"]}`
		if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(state), 0600); err != nil {
			t.Fatal(err)
		}
	}
	transcript := `{"speaker":"peer@fixture","text":"first","ts":"2026-01-01T00:00:00Z","origin":{"source":"session:old"}}
{"speaker":"peer@fixture","text":"second","ts":"2026-01-02T00:00:00Z","origin":{"source":"session:new"}}
`
	if err := os.WriteFile(filepath.Join(dir, "room", "transcript.jsonl"), []byte(transcript), 0600); err != nil {
		t.Fatal(err)
	}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/profile" {
			w.Write([]byte(`{"id":"fixture"}`))
			return
		}
		if r.Method != "POST" {
			t.Errorf("outpost read called hub: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		var p struct {
			From, Body string
			To         []string
		}
		json.NewDecoder(r.Body).Decode(&p)
		if r.Header.Get("Authorization") != "Bearer fixture" || p.From != "agent@fixture-desk" || p.Body != "hello" {
			t.Errorf("local post has from %q and body %q", p.From, p.Body)
		}
		if strings.Join(p.To, ",") != "peer@fixture,quiet@fixture" {
			t.Errorf("outpost roster recipients: %v", p.To)
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"id":"post"}`))
	}))
	defer hub.Close()
	for _, fixture := range []struct{ id, state string }{
		{"contact", `{"id":"contact","shared":true,"contact_chat":{"self":"fixture","peer":"peer","circle":"fixture/circle"}}`},
		{"outpost-chat", `{"id":"outpost-chat","shared":true,"owned_storage_circle":"owner","participants":["peer@fixture"]}`},
	} {
		d := filepath.Join(dir, fixture.id)
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(fixture.state), 0600); err != nil {
			t.Fatal(err)
		}
	}
	b := roomCardForMode(false, false)
	if !roomCardForMode(true, false).local {
		t.Fatal("connector must use outpost rooms")
	}
	configureMCPSocialFixture(t, dir, hub.URL, "owner@example.invalid", "fixture")
	record := `{"cloudbox":{"host":"fixture-desk","portal_url":"` + hub.URL + `","owner_email":"owner@example.invalid","token":"fixture"}}`
	if err := os.WriteFile(filepath.Join(dir, "outpost", "agent.json"), []byte(record), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := b.call(t.Context(), nil, "room_card_list", roomCardInput{Circle: "circle"})
	raw, _ := json.Marshal(list)
	if err != nil || !strings.Contains(string(raw), `"room":"empty"`) || !strings.Contains(string(raw), `"room":"contact"`) || strings.Contains(string(raw), "foreign") || strings.Contains(string(raw), "outpost-chat") {
		t.Fatalf("list %s: %v", raw, err)
	}
	ownerRooms, ownerErr := b.call(t.Context(), nil, "room_card_list", roomCardInput{Circle: "owner"})
	ownerRaw, _ := json.Marshal(ownerRooms)
	if ownerErr != nil || !strings.Contains(string(ownerRaw), "outpost-chat") || strings.Contains(string(ownerRaw), "contact") {
		t.Fatalf("owner rooms: %s %v", ownerRaw, ownerErr)
	}
	_, err = b.call(t.Context(), nil, "room_post_as_person", roomCardInput{Circle: "circle", Room: "room", ID: "post", Text: "hello", To: []string{"untrusted@fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	var in roomCardInput
	json.Unmarshal([]byte(`{"circle":"circle","room":"room","limit":1}`), &in)
	r, err := b.call(t.Context(), nil, "room_card_read", in)
	raw, _ = json.Marshal(r)
	if err != nil || !strings.Contains(string(raw), `"id":"new"`) || strings.Contains(string(raw), `"id":"old"`) || r["next"] != "new" {
		t.Fatalf("page %s: %v", raw, err)
	}
	json.Unmarshal([]byte(`{"circle":"circle","room":"room","limit":1,"before":"new"}`), &in)
	r, err = b.call(t.Context(), nil, "room_card_read", in)
	raw, _ = json.Marshal(r)
	if err != nil || !strings.Contains(string(raw), `"id":"old"`) || r["next"] != "" {
		t.Fatalf("older %s: %v", raw, err)
	}
}

func TestRoomCardConnectorPostUsesOAuthSeatAndCredential(t *testing.T) {
	const owner, key = "owner@example.invalid", "room-card-fixture"
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("BASHY_MEET_DIR", dir)
	if err := os.Mkdir(filepath.Join(dir, "room"), 0700); err != nil {
		t.Fatal(err)
	}
	state := `{"id":"room","shared":true,"owned_storage_circle":"circle","participants":["dots@fixture","agent@peer"]}`
	if err := os.WriteFile(filepath.Join(dir, "room", "state.json"), []byte(state), 0600); err != nil {
		t.Fatal(err)
	}
	var posts atomic.Int32
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/hosts/self/grants":
			w.Write([]byte(`{"host":"fixture-desk","owner":"` + owner + `"}`))
		case "/api/v1/profile":
			w.Write([]byte(`{"id":"fixture"}`))
		case "/api/v1/chat/circles/circle/posts":
			posts.Add(1)
			var p struct {
				From, Body string
				To         []string
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Error(err)
			}
			if r.Header.Get("Authorization") != "Bearer connector-fixture" ||
				p.From != "dots@fixture" || p.Body != "hello" || strings.Join(p.To, ",") != "agent@peer" {
				t.Errorf("incorrect connector post: %+v", p)
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"post"}`))
		default:
			t.Errorf("unexpected route: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer hub.Close()
	config := filepath.Join(dir, "matrix")
	if err := os.Mkdir(config, 0700); err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal(map[string]any{
		"cloudbox":    map[string]string{"host": "fixture-desk", "owner_email": owner, "portal_url": hub.URL, "token": "pairing-fixture"},
		"service_sso": map[string]string{mcpGatewayApp: mcpFixtureKey},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "agent.json"), record, 0600); err != nil {
		t.Fatal(err)
	}
	stamp := make(chan http.Header, 1)
	outpost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stamp <- r.Header
		w.WriteHeader(http.StatusNoContent)
	}))
	defer outpost.Close()
	caller := gatewayShapeCaller{
		user: owner, tier: siteTierOwner, key: key,
		task:  uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+owner+":"+key)).String(),
		oauth: base64.RawURLEncoding.EncodeToString([]byte(`{"id":"vendor-fixture","name":"dots"}`)),
	}
	httpReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, outpost.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := caller.RoundTrip(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	header := <-stamp
	req := &mcpsdk.CallToolRequest{Extra: &mcpsdk.RequestExtra{Header: header}}
	in := roomCardInput{Circle: "circle", Room: "room", ID: "post", Text: "hello"}
	backend := roomCardForMode(true, false)
	if _, err := backend.call(t.Context(), req, "room_post_as_person", in); err == nil {
		t.Fatal("connector post accepted without its credential")
	}
	header.Set("Authorization", "Bearer connector-fixture")
	if _, err := backend.call(t.Context(), req, "room_post_as_person", in); err != nil {
		t.Fatal(err)
	}
	if got := posts.Load(); got != 1 {
		t.Fatalf("got %d connector posts, want one", got)
	}
}

func TestRoomCardHostedHistoryRoutesAndRoster(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/chat/circles/circle/rooms":
			if r.URL.Query().Get("seat") != "human@fixture" {
				t.Error("seat")
			}
			w.Write([]byte(`{"rooms":[{"room":"room","roster":["quiet@fixture","human@fixture"]}]}`))
		case "/api/v1/chat/circles/circle/rooms/room/history":
			if r.URL.Query().Get("before") != "boundary" || r.URL.Query().Get("limit") != "2" {
				t.Error("pagination")
			}
			w.Write([]byte(`{"posts":[{"room_id":"room","id":"new","body":"second"},{"room_id":"room","id":"old","body":"first"}],"next":"old"}`))
		case "/api/v1/chat/circles/circle/posts":
			var p struct{ To []string }
			json.NewDecoder(r.Body).Decode(&p)
			if strings.Join(p.To, ",") != "quiet@fixture" {
				t.Errorf("recipients: %v", p.To)
			}
			w.WriteHeader(201)
			w.Write([]byte(`{"id":"post"}`))
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer hub.Close()
	b := roomCardForMode(false, true)
	b.identity = func(context.Context, *mcpsdk.CallToolRequest) (roomCardAccount, error) {
		return roomCardAccount{base: hub.URL, profile: "fixture", seat: "human@fixture", token: "browser-fixture"}, nil
	}
	if _, err := b.call(t.Context(), nil, "room_card_list", roomCardInput{Circle: "circle"}); err != nil {
		t.Fatal(err)
	}
	var in roomCardInput
	json.Unmarshal([]byte(`{"circle":"circle","room":"room","before":"boundary","limit":2}`), &in)
	r, err := b.call(t.Context(), nil, "room_card_read", in)
	raw, _ := json.Marshal(r)
	if err != nil || strings.Index(string(raw), `"id":"old"`) > strings.Index(string(raw), `"id":"new"`) {
		t.Fatalf("history %s: %v", raw, err)
	}
	_, err = b.call(t.Context(), nil, "room_post_as_person", roomCardInput{Circle: "circle", Room: "room", ID: "post", Text: "hello", To: []string{"untrusted@fixture"}})
	if err != nil {
		t.Fatal(err)
	}
}

// Exercise the embedded script with a tiny DOM and host bridge; no browser or hub.
func TestRoomCardTranscriptWaitDedupAndPaging(t *testing.T) {
	node, err := exec.LookPath("node")
	if errors.Is(err, exec.ErrNotFound) {
		t.Skip("node is missing from PATH; the room-card script test requires Node.js")
	}
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Split(strings.Split(roomCardHTML, "<script>")[1], "</script>")[0]
	harness := `
const assert=require('node:assert/strict');
const elements=new Map();
function element(){return {children:[],hidden:false,disabled:false,value:'',append(...rows){this.children.push(...rows)},prepend(...rows){this.children.unshift(...rows)},replaceChildren(...rows){this.children=rows}}}
global.document={getElementById(id){if(!elements.has(id))elements.set(id,element());return elements.get(id)},createElement:element,documentElement:{style:{}}};
global.parent={postMessage(){}};global.window={addEventListener(){}};
`
	checks := `
circle='circle';current='room';
append({posts:[{id:'old',room:'room',from:'speaker',body:'history'}],roster:['silent@fixture']});
append({posts:[{id:'old',room:'room',from:'speaker',body:'history'},{id:'new',room:'room',from:'speaker',body:'live'},{id:'new',room:'room',body:'live'}]});
assert.equal($('transcript').children.length,2);
assert.deepEqual([...recipients],['silent@fixture']);
append({posts:[{id:'earlier',room:'room',body:'earlier'}]},true);
assert.equal($('transcript').children[0].children[1].textContent,'earlier');
assert.equal($('transcript').children[2].children[1].textContent,'live');
seen=new Set();$('transcript').replaceChildren();
append({posts:[{id:'recent',room:'room',body:'recent',at:'2026-01-02T00:00:00Z'}]});
append({posts:[{id:'late',room:'room',body:'late',at:'2026-01-01T00:00:00Z'}]});
assert.equal($('transcript').children[0].children[1].textContent,'late');
`
	cmd := exec.Command(node, "-e", harness+script+checks)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("card script: %v\n%s", err, out)
	}
}
