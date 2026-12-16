package agentos

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/contacts/book"
	"github.com/qiangli/yoke/pkg/social"
)

func TestGatewayAssistantChat(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("BASHY_SELF", "")
	ctx, connect := gatewayTypedServer(t)
	const owner = "owner@example.com"
	const local = "serving-outpost"
	var peers atomic.Value
	peers.Store([]string{"offline-outpost", local})
	// grantCopy overrides the self/grants answer: a JSON body, or "" for
	// the registered-host default; status 500 when it is "fail".
	var grantCopy atomic.Value
	grantCopy.Store("")
	var profileReads atomic.Int32
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/profile" {
			profileReads.Add(1)
			json.NewEncoder(w).Encode(social.Profile{ID: "fixture-account"})
			return
		}
		// A master serves no peer list: the paired outpost proves itself
		// with its own grant copy, and an unregistered outpost is 404.
		if r.URL.Path != "/api/v1/hosts/self/grants" {
			http.NotFound(w, r)
			return
		}
		switch body := grantCopy.Load().(string); body {
		case "":
		case "fail":
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		case "bare404":
			http.NotFound(w, r) // a hub without the route
			return
		default:
			w.Write([]byte(body))
			return
		}
		for _, host := range peers.Load().([]string) {
			if host == local {
				json.NewEncoder(w).Encode(map[string]any{"host": local, "owner": owner})
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"code": "not_found", "error": "host not registered: " + local})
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
	user := owner
	call := func(t *testing.T, tier, id, verb string, args map[string]any, want string) string {
		t.Helper()
		key := uuid.NewString()
		task := uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+user+":"+key)).String()
		oauth := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"name":"Fixture","id":%q}`, id)))
		res, err := connect(gatewayShapeCaller{user: user, tier: tier, key: key, task: task, oauth: oauth}).CallTool(ctx, &mcpsdk.CallToolParams{Name: verb, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res)
		if res.IsError != (want != "") || !strings.Contains(string(raw), want) {
			t.Fatalf("%s = %s", verb, raw)
		}
		return string(raw)
	}
	t.Run("two outposts one offline posts and reads", func(t *testing.T) {
		call(t, "owner", "first", "chat_send", map[string]any{"name": "fixture-recipient", "text": "first message"}, "")
		posts, err := bus.Posts()
		if err != nil || len(posts) != 1 || posts[0].From != "fixture@fixture-account" || posts[0].Body != "first message" {
			t.Fatalf("posted = %+v, %v", posts, err)
		}
		if raw := call(t, "owner", "first", "chat_read", map[string]any{"name": "fixture-recipient"}, ""); !strings.Contains(raw, "first message") {
			t.Fatal(raw)
		}
		seedGatewayChatTranscript(t)
		if raw := call(t, "owner", "first", "chat_read", map[string]any{}, ""); !strings.Contains(raw, "reply from peer") {
			t.Fatal(raw)
		}
		if raw := call(t, "owner", "first", "chat_list", map[string]any{}, ""); !strings.Contains(raw, "fixture-chat") {
			t.Fatal(raw)
		}
	})
	t.Run("two registrations one seat", func(t *testing.T) {
		t.Setenv("BASHY_MB_DIR", t.TempDir())
		call(t, "owner", "first", "chat_send", map[string]any{"name": "fixture-recipient", "text": "from first registration"}, "")
		call(t, "owner", "second", "chat_send", map[string]any{"name": "fixture-recipient", "text": "second message"}, "")
		posts, err := bus.Posts()
		if err != nil || len(posts) != 2 {
			t.Fatalf("posts=%v err=%v", posts, err)
		}
		for _, post := range posts {
			if post.From != "fixture@fixture-account" {
				t.Fatalf("sender = %q", post.From)
			}
		}
	})
	t.Run("member refused", func(t *testing.T) {
		for _, verb := range []string{"chat_read", "room_list"} {
			raw := call(t, "member", "first", verb, map[string]any{}, "owner")
			if !strings.Contains(raw, "hosts()") {
				t.Fatal(raw)
			}
		}
	})
	t.Run("missing exchange identity names repair", func(t *testing.T) {
		call(t, "owner", "", "chat_list", map[string]any{}, "OAuth")
	})
	t.Run("another signed-in account refused", func(t *testing.T) {
		user = "other@example.test"
		defer func() { user = owner }()
		call(t, "owner", "first", "chat_read", map[string]any{}, "reconnect as its owner and call hosts()")
	})
	t.Run("account destination never relayed", func(t *testing.T) {
		t.Setenv("BASHY_MB_DIR", t.TempDir())
		for _, name := range []string{"peer@fixture-account", "@peer@fixture-account"} {
			call(t, "owner", "first", "chat_send", map[string]any{"name": name, "text": "for this account"}, "has no available storage address")
		}
		posts, err := bus.Posts()
		if err != nil || len(posts) != 0 {
			t.Fatalf("unexpected post %v, %v", posts, err)
		}
	})
	t.Run("paired outpost ownership is verified, never assumed", func(t *testing.T) {
		defer grantCopy.Store("")
		for _, tc := range []struct{ body, want string }{
			{`{"host":"` + local + `","owner":"someone-else@example.com"}`, "paired outpost belongs to another account"},
			{`{"host":"` + local + `"}`, "paired outpost grant copy names no owner"},
			{`{"owner":"` + owner + `"}`, "paired outpost grant copy names no host"},
			{`{"host":"","owner":"` + owner + `"}`, "paired outpost grant copy names no host"},
			{`{"host":"another-outpost","owner":"` + owner + `"}`, "paired outpost credential names a different host"},
			{`not json`, "account outpost list unavailable"},
			{"fail", "account outpost list unavailable"},
			{"bare404", "account outpost list unavailable"},
		} {
			grantCopy.Store(tc.body)
			before := profileReads.Load()
			raw := call(t, "owner", "first", "chat_list", map[string]any{}, tc.want)
			if strings.Contains(raw, "delivery buffer") {
				t.Fatalf("%s: refused into the delivery buffer: %s", tc.want, raw)
			}
			if profileReads.Load() != before {
				t.Fatalf("%s: profile read before the ownership check refused", tc.want)
			}
		}
	})
	t.Run("no outpost delivery buffer", func(t *testing.T) {
		peers.Store([]string{})
		raw := call(t, "owner", "first", "chat_list", map[string]any{}, "delivery buffer is not available yet")
		if !strings.Contains(raw, "outpost register") {
			t.Fatal(raw)
		}
	})
}

func gatewayChatFixtureCLI() int {
	bus.FleetNames = func() []string { return []string{"fixture-recipient"} }
	return runChatCmd(os.Args[2:], os.Stdout, os.Stderr)
}

func seedGatewayChatTranscript(t *testing.T) {
	t.Helper()
	cache, _, _, err := book.Connection("", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cache.Update(func(b *book.Book) error {
		b.Members = map[string]string{"fixture-peer": "team"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(os.Getenv("BASHY_MEET_DIR"), "fixture-chat")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string]string{
		"state.json":       `{"id":"fixture-chat","contact_chat":{"peer":"fixture-peer","circle":"team"}}`,
		"transcript.jsonl": `{"kind":"message","speaker":"fixture-peer","text":"reply from peer"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGatewayHomeToolsRemoved(t *testing.T) {
	ringDir(t)
	defs, err := mcpToolDefinitions(mcpTestOptions(t))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, def := range defs {
		names[def.Name] = true
	}
	for _, name := range []string{"assistant_home_set", "assistant_home_show"} {
		if names[name] {
			t.Errorf("still registered %s", name)
		}
	}
}
