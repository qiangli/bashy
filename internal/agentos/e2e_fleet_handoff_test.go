package agentos

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/meet"
)

// handoffCaller is one fake vendor client behind the gateway: the signed
// outpost stamp of the member it signed in as, the OAuth client the gateway
// attributed, and a fresh caller-bound task per request, as the gateway
// issues them.
type handoffCaller struct{ member, client string }

var handoffSeq atomic.Int64

func (c handoffCaller) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	prefix, ts := "/h/host/app/"+mcpGatewayApp, strconv.FormatInt(time.Now().Unix(), 10)
	r.Header.Set("X-Forwarded-Prefix", prefix)
	r.Header.Set("Remote-User", c.member)
	mac := hmac.New(sha256.New, []byte(mcpFixtureKey))
	mac.Write([]byte(c.member + "\n\n" + prefix + "\n" + ts))
	r.Header.Set("X-Outpost-Identity-Sig", hex.EncodeToString(mac.Sum(nil)))
	r.Header.Set("X-Outpost-Identity-Ts", ts)
	key := "handoff-" + strconv.FormatInt(handoffSeq.Add(1), 10)
	r.Header.Set(mcpGatewayKeyHeader, key)
	r.Header.Set(mcpGatewayTaskHeader, uuid.NewSHA1(uuid.NameSpaceURL, []byte("cloudbox:mcp:task:"+c.member+":"+key)).String())
	r.Header.Set(mcpGatewayClientHeader, c.client)
	r.Header.Set(mcpGatewayOAuthClientHeader, base64.RawURLEncoding.EncodeToString(
		[]byte(`{"id":"oauth-`+c.client+`","name":"`+c.client+`"}`)))
	return http.DefaultTransport.RoundTrip(r)
}

// TestE2EFleetShapeHandoff is the Sprint 767 V14 (#3407) leg of the V8
// one-world e2e, sealed, on fakes: a request made from the Shape button is
// handed to the agent the person picked, through the page's shape room. The
// fake vendor clients reach the host exactly as the gateway forwards them:
// the outpost MCP entry point, the signed member stamp, the OAuth client
// attribution, a caller-bound task. Three kinds of agent take one path:
//
//	"dots"    the person's own assistant
//	"worker"  an agent of the outpost fleet
//	"duet"    the site owner's assistant, and "worker" as the owner published it
//
// A second claimer is refused while the lease is live, an unclaimed request
// expires where the person sees it, and a member of another circle is
// refused everywhere.
func TestE2EFleetShapeHandoff(t *testing.T) {
	const (
		owner    = "owner@example.com"
		admin    = "admin@example.com"
		stranger = "stranger@example.com"
	)
	isolateUnifiedInbox(t)
	t.Setenv("BASHY_COORD_DIR", t.TempDir())

	// A fake agent CLI on PATH makes the fleet agent "worker" active here.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	registerTestInboxAgent(t, os.Getenv("BASHY_FLEET_DIR"), "worker")

	// A fake issuer answers the host's app-audience question: one circle with
	// the owner and the admin; the stranger belongs to another.
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/hosts/self/grants" || r.Header.Get("Authorization") != "Bearer host-token" {
			http.Error(w, "refused", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"owner":"` + owner + `","members":[{"email":"` + admin + `","circle":"circle-a"}],"apps":{"meet":[{"circles":["circle-a"]}]}}`))
	}))
	t.Cleanup(issuer.Close)
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	if err := os.MkdirAll(filepath.Join(config, "matrix"), 0o700); err != nil {
		t.Fatal(err)
	}
	agent := `{"oauth2_email":"` + owner + `","service_sso":{"` + mcpGatewayApp + `":"` + mcpFixtureKey + `"},` +
		`"attachments":[{"satellite_id":"s1","endpoint":"` + issuer.URL + `","token":"host-token"}]}`
	if err := os.WriteFile(filepath.Join(config, "matrix", "agent.json"), []byte(agent), 0o600); err != nil {
		t.Fatal(err)
	}

	// What `bashy mcp serve --outpost` serves, room and hand-off tools included.
	opts := mcpVerbOptions(t, "", "all")
	opts.Policy.Execute = mcpGatewayExecute
	opts.Policy.Typed = mcpGatewayShapeEffects()
	for name, effects := range gatewayRoomEffects {
		opts.Policy.Typed[name] = effects
	}
	srv, err := yokemcp.BuildServer("bashy", "test", opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	registerGatewayRoomTools(srv)
	addr, stop, err := yokemcp.ServeHTTPServerWithAuth(ctx, srv, "127.0.0.1:0", mcpOutpostAuthenticate)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	connect := func(member, client string) *mcpsdk.ClientSession {
		cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "fake-" + client, Version: "1"}, nil).Connect(ctx,
			&mcpsdk.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp",
				HTTPClient: &http.Client{Transport: handoffCaller{member: member, client: client}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		return cs
	}
	// call returns the tool's JSON answer, or its refusal text.
	call := func(cs *mcpsdk.ClientSession, tool string, args map[string]any, out any) string {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		text := res.Content[0].(*mcpsdk.TextContent).Text
		if res.IsError {
			return text
		}
		if out != nil {
			if err := json.Unmarshal([]byte(text), out); err != nil {
				t.Fatalf("%s answered %q: %v", tool, text, err)
			}
		}
		return ""
	}
	type brief struct {
		ForYou  []meet.ShapeRequest `json:"for_you"`
		Yours   []meet.ShapeRequest `json:"yours"`
		Choices []meet.ShapeChoice  `json:"choices"`
	}
	handoff := func(cs *mcpsdk.ClientSession, room string, in map[string]any) (meet.ShapeRequest, string) {
		t.Helper()
		in["ref"] = room
		var r meet.ShapeRequest
		refusal := call(cs, "shape_handoff", in, &r)
		return r, refusal
	}
	must := func(r meet.ShapeRequest, refusal string) meet.ShapeRequest {
		t.Helper()
		if refusal != "" {
			t.Fatalf("refused: %s", refusal)
		}
		return r
	}

	// The page's shape room: the Shape button's server side opens it for the
	// app, owned by the host's person, and seats the signed-in member.
	st, err := meet.ShapeRoom("notepad", owner, admin)
	if err != nil {
		t.Fatal(err)
	}
	room := st.ID

	dots, spark := connect(admin, "dots"), connect(admin, "spark")
	duet := connect(owner, "duet")
	var listed struct{ Tools []string }
	tools, err := dots.ListTools(ctx, &mcpsdk.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		listed.Tools = append(listed.Tools, tool.Name)
	}
	for _, want := range []string{"room_brief", "shape_handoff"} {
		if !strings.Contains(" "+strings.Join(listed.Tools, " ")+" ", " "+want+" ") {
			t.Fatalf("%s is not served: %v", want, listed.Tools)
		}
	}

	// Each assistant polls room_brief; that attribution is what the picker
	// offers its own person. Nothing is waiting yet.
	var b brief
	for _, cs := range []*mcpsdk.ClientSession{dots, spark, duet} {
		if refusal := call(cs, "room_brief", map[string]any{"ref": room}, &b); refusal != "" || len(b.ForYou) != 0 {
			t.Fatalf("first room_brief: %q %+v", refusal, b)
		}
	}
	choices, err := meet.ShapeChoices(room, admin)
	if err != nil {
		t.Fatal(err)
	}
	picker := map[string]string{}
	for _, c := range choices {
		picker[c.ID] = c.Group + " " + c.Address
	}
	if picker["assistant:dots"] != "assistant @"+admin+".dots" || picker["assistant:spark"] == "" || picker["fleet:worker"] != "" || picker["owner:worker"] != "" {
		t.Fatalf("the admin's picker before the owner publishes: %v", picker)
	}

	// 1. My own assistant. The person presses Shape and picks "dots".
	req, err := meet.ShapeRequestCreate(room, admin, "assistant:dots", "https://notepad.example/app", "Notepad", "put the save button on the right")
	if err != nil {
		t.Fatal(err)
	}
	if refusal := call(dots, "room_brief", map[string]any{"ref": room}, &b); refusal != "" || len(b.ForYou) != 1 || b.ForYou[0].ID != req.ID || b.ForYou[0].State != meet.ShapeOpen {
		t.Fatalf("dots pulls the request: %q %+v", refusal, b)
	}
	if _, refusal := handoff(spark, room, map[string]any{"action": "claim", "id": req.ID}); !strings.Contains(refusal, "no such shape request") {
		t.Fatalf("a client the request is not addressed to: %q", refusal)
	}
	claimed := must(handoff(dots, room, map[string]any{"action": "claim", "id": req.ID}))
	if claimed.State != meet.ShapeClaimed || claimed.Claimant == nil || claimed.Claimant.Client != "dots" || claimed.Claimant.ClientID != "oauth-dots" {
		t.Fatalf("claim: %+v", claimed)
	}
	if got := must(handoff(dots, room, map[string]any{"action": "candidate", "id": req.ID, "candidate": "c1", "summary": "save moved right"})); got.State != meet.ShapeCandidate {
		t.Fatalf("candidate: %+v", got)
	}
	// The person sees the candidate and approves it; the assistant cannot
	// approve its own work for an owner's request, nor can another member.
	if _, refusal := handoff(duet, room, map[string]any{"action": "approve", "id": req.ID}); !strings.Contains(refusal, "who asked") {
		t.Fatalf("the owner approved a member's request: %q", refusal)
	}
	approved, err := meet.ShapeRequestDecide(room, req.ID, admin, true)
	if err != nil || approved.State != meet.ShapeApproved || approved.Candidate != "c1" {
		t.Fatalf("the person's approval: %+v, %v", approved, err)
	}

	// 2. A second claimer is refused while the lease is live. Addressed to
	// the member alone, whichever assistant calls first holds it.
	anyOf, err := meet.ShapeRequestCreate(room, admin, "assistant:*", "https://notepad.example/app", "Notepad", "darker header")
	if err != nil {
		t.Fatal(err)
	}
	must(handoff(spark, room, map[string]any{"action": "claim", "id": anyOf.ID}))
	if _, refusal := handoff(dots, room, map[string]any{"action": "claim", "id": anyOf.ID}); !strings.Contains(refusal, "already claimed by @"+admin+".spark") || !strings.Contains(refusal, "lease is live until") {
		t.Fatalf("second claimer: %q", refusal)
	}
	if _, refusal := handoff(dots, room, map[string]any{"action": "candidate", "id": anyOf.ID, "candidate": "stolen"}); !strings.Contains(refusal, "claim it before") {
		t.Fatalf("a candidate from a client that does not hold the claim: %q", refusal)
	}
	must(handoff(spark, room, map[string]any{"action": "candidate", "id": anyOf.ID, "candidate": "c2"}))
	// The person turns this one down from their own assistant.
	if got := must(handoff(dots, room, map[string]any{"action": "deny", "id": anyOf.ID})); got.State != meet.ShapeDenied {
		t.Fatalf("deny: %+v", got)
	}

	// 3. An outpost agent takes the same path, from the CLI. The host's fleet
	// is offered to the person whose host it is.
	fleetReq, err := meet.ShapeRequestCreate(room, owner, "fleet:worker", "https://notepad.example/app", "Notepad", "tidy the footer")
	if err != nil {
		t.Fatal(err)
	}
	// The first authored command claims the seat for its parent process.
	exposeSessionTree(t, 1)
	t.Setenv("BASHY_AGENT", "worker")
	meetShape := func(args ...string) string {
		t.Helper()
		cmd := meet.NewMeetCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append([]string{"shape"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatalf("bashy meet shape %s: %v\n%s", strings.Join(args, " "), err, out.String())
		}
		return out.String()
	}
	if out := meetShape("list", "--as", "worker"); !strings.Contains(out, fleetReq.ID) || !strings.Contains(out, "open") {
		t.Fatalf("the agent's list: %s", out)
	}
	if out := meetShape("claim", room, fleetReq.ID, "--as", "worker"); !strings.Contains(out, "claimed") {
		t.Fatalf("the agent's claim: %s", out)
	}
	if out := meetShape("candidate", room, fleetReq.ID, "c3", "--summary", "footer tidied", "--as", "worker"); !strings.Contains(out, "candidate c3") {
		t.Fatalf("the agent's candidate: %s", out)
	}
	if got := must(handoff(duet, room, map[string]any{"action": "approve", "id": fleetReq.ID})); got.State != meet.ShapeApproved {
		t.Fatalf("the owner approves the fleet agent's candidate: %+v", got)
	}

	// 4. The site owner's agents, once published: the owner's assistant and
	// the owner's fleet agent, asked by a member.
	if _, err := meet.ShapeRequestCreate(room, admin, "owner:duet", "", "", "x"); err == nil {
		t.Fatal("a member asked an agent the owner had not published")
	}
	meetShape("publish", "duet")
	meetShape("publish", "worker")
	if out := meetShape("agents"); !strings.Contains(out, "assistant  duet") || !strings.Contains(out, "agent      worker") {
		t.Fatalf("published: %s", out)
	}
	ownerAssistant, err := meet.ShapeRequestCreate(room, admin, "owner:duet", "https://notepad.example/app", "Notepad", "add an export button")
	if err != nil {
		t.Fatal(err)
	}
	ownerAgent, err := meet.ShapeRequestCreate(room, admin, "owner:worker", "https://notepad.example/app", "Notepad", "fix the tab order")
	if err != nil {
		t.Fatal(err)
	}
	if refusal := call(duet, "room_brief", map[string]any{"ref": room}, &b); refusal != "" || len(b.ForYou) != 1 || b.ForYou[0].ID != ownerAssistant.ID {
		t.Fatalf("the owner's assistant pulls the member's request: %q %+v", refusal, b)
	}
	must(handoff(duet, room, map[string]any{"action": "claim", "id": ownerAssistant.ID}))
	must(handoff(duet, room, map[string]any{"action": "candidate", "id": ownerAssistant.ID, "candidate": "c4"}))
	meetShape("claim", room, ownerAgent.ID, "--as", "worker")
	meetShape("candidate", room, ownerAgent.ID, "c5", "--as", "worker")
	for _, id := range []string{ownerAssistant.ID, ownerAgent.ID} {
		if got := must(handoff(dots, room, map[string]any{"action": "approve", "id": id})); got.State != meet.ShapeApproved {
			t.Fatalf("the member approves the owner's agent's candidate: %+v", got)
		}
	}

	// 5. An unclaimed request times out where the person sees it.
	window := meet.ShapeClaimWindow
	meet.ShapeClaimWindow = 300 * time.Millisecond
	t.Cleanup(func() { meet.ShapeClaimWindow = window })
	lost, err := meet.ShapeRequestCreate(room, admin, "assistant:spark", "https://notepad.example/app", "Notepad", "nobody will take this")
	if err != nil {
		t.Fatal(err)
	}
	meet.ShapeClaimWindow = window
	time.Sleep(500 * time.Millisecond)
	if refusal := call(dots, "room_brief", map[string]any{"ref": room}, &b); refusal != "" {
		t.Fatal(refusal)
	}
	var expired bool
	for _, r := range b.Yours {
		expired = expired || (r.ID == lost.ID && r.State == meet.ShapeExpired && r.ExpiredAt != nil)
	}
	if !expired {
		t.Fatalf("the person's brief does not show the expiry: %+v", b.Yours)
	}
	if _, refusal := handoff(spark, room, map[string]any{"action": "claim", "id": lost.ID}); !strings.Contains(refusal, "expired") {
		t.Fatalf("a claim after expiry: %q", refusal)
	}

	// The member's view of the room shows each step in order with the
	// OAuth client that acted. Read it through Meet because the gateway
	// room_read tool serves the paired owner's view.
	var page struct {
		Events []struct {
			Event meet.Event `json:"event"`
		} `json:"events"`
		Next int  `json:"next"`
		More bool `json:"more"`
	}
	var transcript strings.Builder
	for after := 0; ; after = page.Next {
		raw, err := meet.GatewayRoom(admin, "dots", "oauth-dots", "room_read", room, "", after)
		if err != nil {
			t.Fatalf("read the member transcript: %v; rerun TestE2EFleetShapeHandoff", err)
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatalf("decode the member transcript: %v; rerun TestE2EFleetShapeHandoff", err)
		}
		for _, e := range page.Events {
			transcript.WriteString(e.Event.Speaker + ": " + e.Event.Text + "\n")
		}
		if !page.More {
			break
		}
	}
	text, at := transcript.String(), 0
	for _, want := range []string{
		"@" + admin + ".dots please shape this page",
		"request " + req.ID + "] claimed by @" + admin + ".dots",
		`candidate "c1"`,
		admin + " approved",
		"request " + anyOf.ID + "] claimed by @" + admin + ".spark",
		admin + " denied",
		"request " + lost.ID + "] expired: @" + admin + ".spark did not claim it in time",
	} {
		i := strings.Index(text[at:], want)
		if i < 0 {
			t.Fatalf("the room does not show %q after the steps before it:\n%s", want, text)
		}
		at += i
	}
	if strings.Count(text, "request "+lost.ID+"] expired") != 1 {
		t.Fatalf("the expiry is told more than once:\n%s", text)
	}

	// A member of another circle is refused everywhere; so is a member of
	// the circle on a room they have no seat in.
	outsider := connect(stranger, "dots")
	for tool, args := range map[string]map[string]any{
		"room_brief":    {"ref": room},
		"shape_handoff": {"ref": room, "action": "claim", "id": req.ID},
	} {
		if refusal := call(outsider, tool, args, nil); !strings.Contains(refusal, "lacks access to Meet") {
			t.Fatalf("outsider %s: %q", tool, refusal)
		}
	}
	other, err := meet.ShapeRoom("private", owner, "")
	if err != nil {
		t.Fatal(err)
	}
	if refusal := call(dots, "room_brief", map[string]any{"ref": other.ID}, nil); !strings.Contains(refusal, "unavailable to this member") {
		t.Fatalf("a room the member has no seat in: %q", refusal)
	}
}
