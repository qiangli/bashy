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
	const local = "home-outpost"
	var peers atomic.Value
	peers.Store([]string{local})
	var card atomic.Value
	seedHome := func(home string) {
		agents := []social.AgentEntry{{Name: "agent:another@other-outpost"}}
		if home != "" {
			agents = append(agents, social.AgentEntry{Name: "agent:fixture@" + home})
		}
		card.Store(social.Card{Agents: agents})
	}
	seedHome("")
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/secrets/home-owner":
			json.NewEncoder(w).Encode(map[string]string{"name": "home-owner", "value": "fixture-owner"})
			return
		case "/api/v1/profile":
			if r.Method == http.MethodPut {
				if r.Header.Get("Authorization") != "Bearer fixture-owner" {
					http.Error(w, "wrong writer", http.StatusForbidden)
					return
				}
				var update social.Profile
				if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
					t.Error(err)
					return
				}
				card.Store(update.Cards["owner"])
			}
			w.Header().Set("ETag", `"fixture"`)
			json.NewEncoder(w).Encode(map[string]any{"visibility": "members", "cards": map[string]any{"owner": card.Load()}})
			return
		}
		if r.URL.Path != "/api/v1/peers" {
			http.NotFound(w, r)
			return
		}
		var rows []map[string]any
		for _, host := range peers.Load().([]string) {
			rows = append(rows, map[string]any{"host": host, "owned": true})
		}
		json.NewEncoder(w).Encode(map[string]any{"peers": rows})
	}))
	defer hub.Close()
	t.Setenv("BASHY_CLOUDBOX_URL", hub.URL)
	t.Setenv("BASHY_SECRETS_TOKEN", "fixture-vault")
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
	call := func(t *testing.T, tier, id, verb string, args map[string]any, want string) string {
		t.Helper()
		key := uuid.NewString()
		task := uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+owner+":"+key)).String()
		oauth := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"name":"Fixture","id":%q}`, id)))
		res, err := connect(gatewayShapeCaller{user: owner, tier: tier, key: key, task: task, oauth: oauth}).CallTool(ctx, &mcpsdk.CallToolParams{Name: verb, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res)
		if res.IsError != (want != "") || !strings.Contains(string(raw), want) {
			t.Fatalf("%s = %s", verb, raw)
		}
		return string(raw)
	}
	t.Run("owner sends and reads", func(t *testing.T) {
		call(t, "owner", "first", "chat_send", map[string]any{"name": "fixture-recipient", "text": "first message"}, "")
		posts, err := bus.Posts()
		if err != nil || len(posts) != 1 || posts[0].From != "fixture@home-outpost" || posts[0].Body != "first message" {
			t.Fatalf("posted = %+v, %v", posts, err)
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
			if post.From != "fixture@home-outpost" {
				t.Fatalf("sender = %q", post.From)
			}
		}
	})
	t.Run("member refused", func(t *testing.T) { call(t, "member", "first", "chat_read", map[string]any{}, "owner") })
	t.Run("wrong outpost names home", func(t *testing.T) {
		peers.Store([]string{"other-outpost"})
		call(t, "owner", "first", "chat_read", map[string]any{}, "other-outpost")
	})
	t.Run("several outposts need home", func(t *testing.T) {
		peers.Store([]string{local, "other-outpost"})
		call(t, "owner", "first", "chat_list", map[string]any{}, `assistant_home_set({\"product\":\"fixture\",\"outpost\":\"home-outpost\",\"owner_secret\":\"NAME\"})`)
	})
	t.Run("configured home seat", func(t *testing.T) {
		peers.Store([]string{"other-outpost", local})
		seedHome(local)
		t.Setenv("BASHY_MB_DIR", t.TempDir())
		call(t, "owner", "first", "chat_send", map[string]any{"name": "fixture-recipient", "text": "configured seat"}, "")
		posts, err := bus.Posts()
		if err != nil || len(posts) != 1 || posts[0].From != "fixture@home-outpost" {
			t.Fatalf("posts=%v err=%v", posts, err)
		}
	})
	t.Run("configured home at another outpost", func(t *testing.T) {
		peers.Store([]string{local, "other-outpost"})
		seedHome("other-outpost")
		call(t, "owner", "first", "chat_list", map[string]any{}, `call hosts() and retry with host \"other-outpost\"`)
	})
	t.Run("unowned home lists owned outposts", func(t *testing.T) {
		peers.Store([]string{local, "other-outpost"})
		seedHome("unowned")
		raw := call(t, "owner", "first", "chat_list", map[string]any{}, "unowned")
		for _, part := range []string{local, "other-outpost", "assistant_home_set"} {
			if !strings.Contains(raw, part) {
				t.Fatal(raw)
			}
		}
	})
	t.Run("show lists product homes", func(t *testing.T) {
		seedHome(local)
		raw := call(t, "owner", "first", "assistant_home_show", map[string]any{}, "")
		for _, part := range []string{`"fixture":"home-outpost"`, `"another":"other-outpost"`} {
			if !strings.Contains(raw, part) {
				t.Fatal(raw)
			}
		}
	})
	t.Run("set replaces previous home", func(t *testing.T) {
		seedHome("other-outpost")
		call(t, "owner", "first", "assistant_home_set", map[string]any{"product": "Fixture", "outpost": local, "owner_secret": "home-owner"}, "")
		homes, err := social.HomeOutposts(social.Profile{Cards: map[string]social.Card{"owner": card.Load().(social.Card)}})
		if err != nil || homes["fixture"] != local || homes["another"] != "other-outpost" {
			t.Fatalf("homes=%v err=%v", homes, err)
		}
	})
	t.Run("home tools require owner", func(t *testing.T) {
		call(t, "member", "first", "assistant_home_show", map[string]any{}, "owner")
		call(t, "member", "first", "assistant_home_set", map[string]any{"product": "fixture", "outpost": local, "owner_secret": "home-owner"}, "owner")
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

func TestAssistantHomeLocalTools(t *testing.T) {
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
		if !names[name] {
			t.Errorf("missing %s", name)
		}
	}
}
