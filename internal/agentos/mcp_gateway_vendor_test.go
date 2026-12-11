package agentos

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/social"
)

// vendorGatewayProducts are the fake gateway clients named for each product
// in Sprint 813 S2. The OAuth client name is the product; the gateway seat
// is product@<profile-id>.
var vendorGatewayProducts = []string{"chatgpt", "dots", "claude", "duet", "minis"}

func vendorOAuth(product string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"name":%q,"id":"oauth-%s"}`, product, product)))
}

// TestGatewayVendorProductChatAndRoom runs the chat and room tools for one
// fake gateway client per product, on the assistant's own seat.
func TestGatewayVendorProductChatAndRoom(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("BASHY_SELF", "")
	ctx, connect := gatewayTypedServer(t)
	const owner = "owner@example.com"
	const local = "serving-outpost"
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/profile":
			json.NewEncoder(w).Encode(social.Profile{ID: "fixture-account"})
		case "/api/v1/peers":
			json.NewEncoder(w).Encode(map[string]any{"peers": []map[string]any{
				{"host": local, "owned": true, "online": true},
			}})
		case "/api/v1/hosts/self/grants":
			json.NewEncoder(w).Encode(map[string]any{
				"owner": owner,
				"apps":  map[string]any{"meet": []map[string]any{{}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer hub.Close()
	t.Setenv("BASHY_CLOUDBOX_URL", hub.URL)
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "outpost", "agent.json")
	if err := os.MkdirAll(filepath.Dir(cfg), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(fmt.Sprintf(`{"cloudbox":{"host":%q,"owner_email":%q,"portal_url":%q,"token":"fixture"}}`, local, owner, hub.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{"BASHY_MB_DIR", "BASHY_ROOM_DIR", "BASHY_MEET_DIR", "BASHY_FLEET_DIR"} {
		t.Setenv(env, t.TempDir())
	}
	t.Setenv("BASHY_GATEWAY_CHAT_TEST_CHILD", "1")
	st, err := meet.ShapeRoom("vendor-fixture", owner, owner)
	if err != nil {
		t.Fatal(err)
	}
	room := st.ID
	call := func(product, verb string, args map[string]any) (string, bool) {
		t.Helper()
		key := uuid.NewString()
		task := uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+owner+":"+key)).String()
		cs := connect(gatewayShapeCaller{user: owner, tier: "owner", key: key, task: task, oauth: vendorOAuth(product)})
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: verb, Arguments: args})
		if err != nil {
			t.Fatalf("%s %s: %v", product, verb, err)
		}
		raw, _ := json.Marshal(res)
		return string(raw), res.IsError
	}
	for _, product := range vendorGatewayProducts {
		t.Run(product, func(t *testing.T) {
			t.Setenv("BASHY_MB_DIR", t.TempDir())
			want := product + "@fixture-account"
			if raw, isErr := call(product, "chat_send", map[string]any{"name": "fixture-recipient", "text": "hello from " + product}); isErr {
				t.Fatalf("chat_send refused: %s", raw)
			}
			posts, err := bus.Posts()
			if err != nil || len(posts) != 1 || posts[0].From != want {
				t.Fatalf("posts = %+v, %v; want one from %s", posts, err, want)
			}
			if raw, isErr := call(product, "chat_read", map[string]any{"name": "fixture-recipient"}); isErr || !strings.Contains(raw, "hello from "+product) {
				t.Fatalf("chat_read = %s (err=%v)", raw, isErr)
			}
			if raw, isErr := call(product, "chat_list", map[string]any{}); isErr {
				t.Fatalf("chat_list refused: %s", raw)
			}
			if raw, isErr := call(product, "room_list", map[string]any{}); isErr || !strings.Contains(raw, room) {
				t.Fatalf("room_list = %s (err=%v), want room %s", raw, isErr, room)
			}
			if raw, isErr := call(product, "room_post", map[string]any{"ref": room, "text": "room hello from " + product}); isErr {
				t.Fatalf("room_post refused: %s", raw)
			}
			if raw, isErr := call(product, "room_read", map[string]any{"ref": room}); isErr || !strings.Contains(raw, "room hello from "+product) {
				t.Fatalf("room_read = %s (err=%v)", raw, isErr)
			}
		})
	}
}

// TestGatewayVendorProductRoomCardSeats runs the room card tools for one
// fake gateway client per product; the hub must see product@<profile-id>.
func TestGatewayVendorProductRoomCardSeats(t *testing.T) {
	for _, product := range vendorGatewayProducts {
		t.Run(product, func(t *testing.T) {
			const owner, key = "owner@example.invalid", "vendor-room-card"
			dir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", dir)
			t.Setenv("BASHY_MEET_DIR", dir)
			if err := os.Mkdir(filepath.Join(dir, "room"), 0700); err != nil {
				t.Fatal(err)
			}
			seat := product + "@fixture"
			state := `{"id":"room","shared":true,"owned_storage_circle":"circle","participants":["` + seat + `","agent@peer"]}`
			if err := os.WriteFile(filepath.Join(dir, "room", "state.json"), []byte(state), 0600); err != nil {
				t.Fatal(err)
			}
			var posts atomic.Int32
			hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/peers":
					w.Write([]byte(`{"peers":[{"host":"fixture-desk","owned":true}]}`))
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
					if r.Header.Get("Authorization") != "Bearer [REDACTED]" ||
						p.From != seat || p.Body != "hello" || strings.Join(p.To, ",") != "agent@peer" {
						t.Errorf("connector post = %+v, want from %s", p, seat)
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
				oauth: vendorOAuth(product),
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
			header.Set("Authorization", "Bearer [REDACTED]")
			req := &mcpsdk.CallToolRequest{Extra: &mcpsdk.RequestExtra{Header: header}}
			backend := roomCardForMode(true, false)
			in := roomCardInput{Circle: "circle", Room: "room", ID: "post", Text: "hello"}
			if _, err := backend.call(t.Context(), req, "room_post_as_person", in); err != nil {
				t.Fatalf("%s room card post: %v", product, err)
			}
			if got := posts.Load(); got != 1 {
				t.Fatalf("%s: got %d connector posts, want one", product, got)
			}
		})
	}
}

// TestGatewayOutpostToolsListedAndRunnable checks that a person with an
// outpost reaches every bashy tool through list_tools/run_tool, locally
// and through the gateway.
func TestGatewayOutpostToolsListedAndRunnable(t *testing.T) {
	ringDir(t)
	old := gatewayRegisteredRun
	t.Cleanup(func() { gatewayRegisteredRun = old })
	calls := 0
	gatewayRegisteredRun = func(_ context.Context, command yokemcp.RegisteredCommand, in yokemcp.RunToolInput) (string, string, int) {
		if command.Name != "vendor-fixture-cmd" {
			t.Fatalf("wrong command %s", command.Name)
		}
		calls++
		return "fixture ran", "", 0
	}
	// Through the gateway: the fixture command is in tools/list and in
	// list_tools, and run_tool runs it.
	ctx, connect := mcpOutpostGatewayServer(t, "")
	writeRecord(t, fleet.Command{Name: "vendor-fixture-cmd", Synopsis: "fixture", Exec: []string{"bashy", "--version"}, Effects: []string{"pure"}})
	cs := connect(mcpGatewayTransport{taskID: "vendor-task", key: "vendor-key"})
	var listed *mcpsdk.ListToolsResult
	deadline := time.Now().Add(3 * time.Second)
	for {
		var err error
		listed, err = cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(listed.Tools, func(tool *mcpsdk.Tool) bool { return tool.Name == "vendor-fixture-cmd" }) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("registered command did not enter the live gateway server")
		}
		time.Sleep(10 * time.Millisecond)
	}
	names := map[string]bool{}
	for _, tool := range listed.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"list_tools", "run_tool", "vendor-fixture-cmd"} {
		if !names[want] {
			t.Errorf("gateway tools/list missing %s", want)
		}
	}
	inv := mcpSessionCall(t, ctx, cs, "list_tools", map[string]any{})
	raw, _ := json.Marshal(inv.StructuredContent)
	if inv.IsError || !strings.Contains(string(raw), "vendor-fixture-cmd") {
		t.Fatalf("gateway list_tools = %s", raw)
	}
	res := mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": "vendor-fixture-cmd", "args": []string{"hi"}})
	if res.IsError || calls != 1 {
		t.Fatalf("gateway run_tool = %+v calls=%d", res, calls)
	}

	// Locally: the same server shape lists and runs it without the gateway.
	opts := mcpVerbOptions(t, "", "all")
	lctx, lcs, _ := mcpFrontClient(t, opts, func(_ context.Context, srv *mcpsdk.Server) {
		registerGatewayCommandTools(srv, opts.Policy)
	})
	llisted, err := lcs.ListTools(lctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	lnames := map[string]bool{}
	for _, tool := range llisted.Tools {
		lnames[tool.Name] = true
	}
	for _, want := range []string{"list_tools", "run_tool", "chat_send", "chat_read"} {
		if !lnames[want] {
			t.Errorf("local tools/list missing %s", want)
		}
	}
	linv := mcpSessionCall(t, lctx, lcs, "list_tools", map[string]any{})
	lraw, _ := json.Marshal(linv.StructuredContent)
	if linv.IsError || !strings.Contains(string(lraw), "vendor-fixture-cmd") {
		t.Fatalf("local list_tools = %s", lraw)
	}
	lres := mcpSessionCall(t, lctx, lcs, "run_tool", map[string]any{"name": "vendor-fixture-cmd", "args": []string{"hi"}})
	if lres.IsError || calls != 2 {
		t.Fatalf("local run_tool = %+v calls=%d", lres, calls)
	}
}

// TestGatewayNoOutpostRefusalNamesCauseAndFix checks that an account with
// no outpost is refused with the cause and the fix (pair an outpost).
func TestGatewayNoOutpostRefusalNamesCauseAndFix(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("BASHY_SELF", "")
	ctx, connect := gatewayTypedServer(t)
	const owner = "owner@example.com"
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/profile":
			json.NewEncoder(w).Encode(social.Profile{ID: "fixture-account"})
		case "/api/v1/peers":
			json.NewEncoder(w).Encode(map[string]any{"peers": []map[string]any{}})
		case "/api/v1/hosts/self/grants":
			json.NewEncoder(w).Encode(map[string]any{"owner": owner, "apps": map[string]any{"meet": []map[string]any{{}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer hub.Close()
	t.Setenv("BASHY_CLOUDBOX_URL", hub.URL)
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "outpost", "agent.json")
	if err := os.MkdirAll(filepath.Dir(cfg), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(fmt.Sprintf(`{"cloudbox":{"host":"serving-outpost","owner_email":%q,"portal_url":%q,"token":"fixture"}}`, owner, hub.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{"BASHY_MB_DIR", "BASHY_ROOM_DIR", "BASHY_MEET_DIR", "BASHY_FLEET_DIR"} {
		t.Setenv(env, t.TempDir())
	}
	t.Setenv("BASHY_GATEWAY_CHAT_TEST_CHILD", "1")
	for _, product := range vendorGatewayProducts {
		t.Run(product, func(t *testing.T) {
			for _, verb := range []string{"chat_list", "chat_send", "room_list"} {
				key := uuid.NewString()
				task := uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+owner+":"+key)).String()
				cs := connect(gatewayShapeCaller{user: owner, tier: "owner", key: key, task: task, oauth: vendorOAuth(product)})
				args := map[string]any{}
				if verb == "chat_send" {
					args = map[string]any{"name": "fixture-recipient", "text": "hi"}
				}
				if verb == "room_list" {
					args = map[string]any{}
				}
				res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: verb, Arguments: args})
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(res)
				if !res.IsError || !strings.Contains(string(raw), "no owned outpost") || !strings.Contains(string(raw), "pair an outpost") {
					t.Fatalf("%s %s = %s, want cause (no owned outpost) and fix (pair an outpost)", product, verb, raw)
				}
			}
		})
	}
}

// TestGatewayCatalogDuetReusesClaude asserts the catalog correction: Duet
// is raised from L0, reuses the Claude connector, and Duet access is
// approved; Muse's remote gateway note matches the fake-gateway test.
func TestGatewayCatalogDuetReusesClaude(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	duet, ok := recipes["duet"]
	if !ok {
		t.Fatal("duet missing from the catalog")
	}
	if duet.Level == "L0" || duet.Reuse != "claude" {
		t.Errorf("duet = level %q reuse %q, want raised from L0 reusing claude", duet.Level, duet.Reuse)
	}
	if !strings.Contains(duet.LevelNote, "approved") || !strings.Contains(duet.LevelNote, "Claude connector") {
		t.Errorf("duet level_note = %q, want approved access reusing the Claude connector", duet.LevelNote)
	}
	muse, ok := recipes["muse"]
	if !ok {
		t.Fatal("muse missing from the catalog")
	}
	if strings.Contains(muse.LevelNote, "remote gateway unverified") {
		t.Errorf("muse level_note still says remote gateway unverified: %q", muse.LevelNote)
	}
	if !strings.Contains(muse.LevelNote, "fake") {
		t.Errorf("muse level_note = %q, want the fake-gateway sign-in evidence", muse.LevelNote)
	}
}

// TestMCPChatToolsAdvertised mirrors tests/circle-chat-e2e matrixMCP: a
// serve with --tools chat_send,chat_read advertises both tools, so the
// e2e needs no expected-failure guard for a missing tool.
func TestMCPChatToolsAdvertised(t *testing.T) {
	ringDir(t)
	ctx, cs, _ := mcpFrontClient(t, mcpVerbOptions(t, "priv", "chat_send,chat_read"))
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"chat_send", "chat_read"} {
		if !names[want] {
			t.Errorf("tools/list missing %s", want)
		}
	}
}
