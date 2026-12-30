package agentos

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/weave"
)

// gatewayShapeCaller is one fake vendor client behind the master: the
// outpost stamp of the member it signed in as (tier "" = identity only, no
// relationship), the master's task headers, and its OAuth client name.
type gatewayShapeCaller struct {
	tier, user, circle, groups string
	task, key, client          string
	oauth                      string
}

func (g gatewayShapeCaller) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	g.stamp(r)
	return http.DefaultTransport.RoundTrip(r)
}

func (g gatewayShapeCaller) stamp(r *http.Request) {
	prefix, ts := "/h/host/app/"+mcpGatewayApp, strconv.FormatInt(time.Now().Unix(), 10)
	r.Header.Set("X-Forwarded-Prefix", prefix)
	r.Header.Set("Remote-User", g.user)
	mac := hmac.New(sha256.New, []byte(mcpFixtureKey))
	mac.Write([]byte(g.user + "\n\n" + prefix + "\n" + ts))
	r.Header.Set("X-Outpost-Identity-Sig", hex.EncodeToString(mac.Sum(nil)))
	r.Header.Set("X-Outpost-Identity-Ts", ts)
	if g.tier != "" {
		r.Header.Set("X-Outpost-Relationship", g.tier)
		r.Header.Set("X-Outpost-Circle", g.circle)
		r.Header.Set("X-Outpost-Groups", g.groups)
		rmac := hmac.New(sha256.New, []byte(mcpFixtureKey))
		rmac.Write([]byte("v2\n" + g.tier + "\n" + g.circle + "\n" + g.groups + "\n\n" + g.user + "\n" + prefix + "\n" + ts))
		r.Header.Set("X-Outpost-Relationship-Sig", hex.EncodeToString(rmac.Sum(nil)))
	}
	for name, value := range map[string]string{mcpGatewayTaskHeader: g.task, mcpGatewayKeyHeader: g.key, mcpGatewayClientHeader: g.client, mcpGatewayOAuthClientHeader: g.oauth} {
		if value != "" {
			r.Header.Set(name, value)
		}
	}
}

// gatewayTypedServer serves typed tools behind the outpost authentication hook.
func gatewayTypedServer(t *testing.T) (context.Context, func(gatewayShapeCaller) *mcpsdk.ClientSession) {
	t.Helper()
	ringDir(t)
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	if err := os.MkdirAll(filepath.Join(config, "matrix"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "matrix", "agent.json"),
		[]byte(`{"cloudbox":{"owner_email":"owner@example.com"},"service_sso":{"`+mcpGatewayApp+`":"`+mcpFixtureKey+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_HOME", t.TempDir())
	opts := mcpVerbOptions(t, "", "all")
	configureMCPOutpost(&opts)
	srv, err := yokemcp.BuildServer("bashy", "test", opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	registerGatewayCommandTools(srv, opts.Policy)
	registerGatewayShapeTools(ctx, srv)
	registerGatewayContactTools(srv)
	registerGatewayChatTools(srv)
	registerGatewayRoomTools(srv)
	srv.AddReceivingMiddleware(mcpOutpostCallerGate())
	mcp := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return srv },
		&mcpsdk.StreamableHTTPOptions{Stateless: true})
	return ctx, func(g gatewayShapeCaller) *mcpsdk.ClientSession {
		transport := gatewayShapeTestTransport{caller: g, handler: mcp}
		cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "fake-vendor", Version: "1"}, nil).Connect(ctx,
			&mcpsdk.StreamableClientTransport{Endpoint: "http://localhost/mcp", HTTPClient: &http.Client{Transport: transport}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		return cs
	}
}

type gatewayShapeTestTransport struct {
	caller  gatewayShapeCaller
	handler http.Handler
}

func (tr gatewayShapeTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.RemoteAddr = "127.0.0.1:1234"
	tr.caller.stamp(r)
	w := httptest.NewRecorder()
	if mcpOutpostAuthenticate(r) {
		tr.handler.ServeHTTP(w, r)
	} else {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
	return w.Result(), nil
}

func gatewayShapeScopes(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shaped.json"), []byte(`{"scopes":{"shape":{"circles":["contractor"],"groups":["support"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func gatewayShapeArgs(tool atlas.TypedTool) map[string]any {
	args := map[string]any{"host": "home", "app": "notes"}
	switch tool.Operand {
	case "id":
		args["id"] = "c1"
	case "request":
		args["request"] = "Make the title bigger"
	case "level":
		args["level"] = "auto"
		args["for_user"] = "member@example.com"
	}
	return args
}

// The gateway lists exactly the typed tools of the atlas table, each with
// host and app arguments, and marks the inspection tools read-only.
func TestGatewayShapeToolsListed(t *testing.T) {
	stubSiteShape(t)
	ctx, connect := gatewayTypedServer(t)
	page, err := connect(gatewayShapeCaller{tier: "owner", user: "owner@example.com"}).ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]*mcpsdk.Tool{}
	for _, tool := range page.Tools {
		listed[tool.Name] = tool
	}
	for _, tool := range atlas.TypedTools() {
		def := listed[tool.Name]
		if def == nil {
			t.Fatalf("%s is not listed", tool.Name)
		}
		data, _ := json.Marshal(def.InputSchema)
		var schema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Properties["host"] == nil || schema.Properties["app"] == nil || !slices.Contains(schema.Required, "app") {
			t.Errorf("%s schema = %s, want host and a required app", tool.Name, data)
		}
		if tool.Operand != "" && tool.Operand != "level" && !slices.Contains(schema.Required, tool.Operand) {
			t.Errorf("%s does not require %s: %s", tool.Name, tool.Operand, data)
		}
		readOnly := def.Annotations != nil && def.Annotations.ReadOnlyHint
		if want := !slices.Contains(tool.Effects, atlas.EffWrite); readOnly != want {
			t.Errorf("%s readOnlyHint = %v, want %v", tool.Name, readOnly, want)
		}
	}
}

// One fake vendor client per tier drives every typed tool. An allowed
// inspection or wish executes on this route with no approval and with the
// stamped caller and the client name; activation and undo answer gated for
// the owner and leave the key free for the pull route; a caller the site
// rules refuse is refused by name before any gate, claim or execution.
func TestGatewayShapeTierAndGate(t *testing.T) {
	calls := stubSiteShape(t)
	oldLine := siteHostOwnerLine
	siteHostOwnerLine = func() string { return siteTestHostOwner }
	t.Cleanup(func() { siteHostOwnerLine = oldLine })
	dir := gatewayShapeScopes(t)
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "notes", SourceDir: dir}, nil }
	ctx, connect := gatewayTypedServer(t)
	owner := []string{"shape_list", "shape_show", "shape_diff", "shape_preview", "shape_verify", "shape_wish", "shape_autonomy"}
	for _, tc := range []struct {
		name   string
		caller gatewayShapeCaller
		runs   []string
	}{
		{"owner", gatewayShapeCaller{tier: "owner", user: "owner@example.com"}, owner},
		{"member with shape scope", gatewayShapeCaller{tier: "member", user: "member@example.com", circle: "contractor", groups: "support"},
			[]string{"shape_list", "shape_show", "shape_preview", "shape_verify", "shape_wish"}},
		// A wish outside the scope is filed on the owner's queue by the service.
		{"member without shape scope", gatewayShapeCaller{tier: "member", user: "member@example.com", circle: "contractor", groups: "other"}, []string{"shape_wish"}},
		{"account", gatewayShapeCaller{tier: "account", user: "someone@example.com", circle: "contractor", groups: "support"}, nil},
		{"no relationship stamp", gatewayShapeCaller{user: "owner@example.com"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, tool := range atlas.TypedTools() {
				caller := tc.caller
				caller.client = "Claude"
				caller.task, caller.key = "task-"+tool.Name, tc.name+"-key-"+strconv.Itoa(i)
				before := len(*calls)
				res, err := connect(caller).CallTool(ctx, &mcpsdk.CallToolParams{Name: tool.Name, Arguments: gatewayShapeArgs(tool)})
				if err != nil {
					t.Fatalf("%s: %v", tool.Name, err)
				}
				text := ""
				if len(res.Content) > 0 {
					text = res.Content[0].(*mcpsdk.TextContent).Text
				}
				_, claimErr := weave.GatewayTaskOnHost(caller.key)
				switch {
				case slices.Contains(tc.runs, tool.Name):
					if res.IsError || len(*calls) != before+1 {
						t.Fatalf("%s did not run: %s", tool.Name, text)
					}
					r := (*calls)[before]
					// The config's owner acts on the host owner line.
					line := caller.user
					if caller.tier == "owner" {
						line = siteTestHostOwner
					}
					if r.App != "notes" || r.Verb != tool.Sub || r.Client != "Claude" || r.Owner != siteTestHostOwner ||
						r.Caller == nil || r.Caller.Principal != line || r.Caller.Tier != caller.tier || r.Caller.Circle != caller.circle {
						t.Fatalf("%s dispatch = %+v caller = %+v", tool.Name, r, r.Caller)
					}
					if tool.Operand == "id" && r.ID != "c1" || tool.Operand == "request" && r.Request != "Make the title bigger" || tool.Operand == "level" && (r.Level != "auto" || r.ForUser != "member@example.com") {
						t.Fatalf("%s lost its operand: %+v", tool.Name, r)
					}
					if claimErr != nil {
						t.Fatalf("%s executed without claiming its key: %v", tool.Name, claimErr)
					}
				case tc.caller.tier == "owner":
					// Only activation and undo are left for the owner.
					gated := mcpGatedDecode(t, res)
					if gated.State != yokemcp.GatedState || !reflect.DeepEqual(gated.Effects, []string{atlas.EffDestroy}) {
						t.Fatalf("%s = %+v (%s), want gated on destroy", tool.Name, gated, text)
					}
					if len(*calls) != before || claimErr == nil {
						t.Fatalf("%s gated call executed (%d) or claimed its key (%v)", tool.Name, len(*calls)-before, claimErr)
					}
				default:
					if !res.IsError || !strings.HasPrefix(text, "refused: ") || !strings.Contains(text, tool.Name) {
						t.Fatalf("%s = %q, want a refusal naming the tool", tool.Name, text)
					}
					if tc.name == "member with shape scope" && tool.Name == "shape_approve" && (!strings.Contains(text, "approve scope required") || !strings.Contains(text, "bashy shape scope set approve")) {
						t.Fatalf("approve refusal lacks cause and fix: %s", text)
					}
					if len(*calls) != before || claimErr == nil {
						t.Fatalf("%s refused call executed (%d) or claimed its key (%v)", tool.Name, len(*calls)-before, claimErr)
					}
				}
			}
		})
	}
}

// A typed call obeys the route's own rules: no gateway headers, no
// execution; the same key never runs a wish twice; a bad app is refused.
func TestGatewayShapeRouteRules(t *testing.T) {
	calls := stubSiteShape(t)
	ctx, connect := gatewayTypedServer(t)
	owner := gatewayShapeCaller{tier: "owner", user: "owner@example.com", client: "ChatGPT"}
	call := func(g gatewayShapeCaller, name string, args map[string]any) *mcpsdk.CallToolResult {
		t.Helper()
		res, err := connect(g).CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	wish := map[string]any{"host": "home", "app": "notes", "request": "Make the title bigger"}
	if res := call(owner, "shape_wish", wish); !res.IsError || len(*calls) != 0 {
		t.Fatalf("a call without gateway headers ran: %+v", res)
	}
	owner.task, owner.key = "task-w", "key-w"
	first := call(owner, "shape_wish", wish)
	second := call(owner, "shape_wish", wish)
	if first.IsError || second.IsError || len(*calls) != 1 {
		t.Fatalf("wish ran %d times (errors %v, %v)", len(*calls), first.IsError, second.IsError)
	}
	a, _ := json.Marshal(first.StructuredContent)
	b, _ := json.Marshal(second.StructuredContent)
	if string(a) != string(b) {
		t.Fatalf("replay differs: %s vs %s", a, b)
	}
	owner.key = "key-bad"
	for _, app := range []string{"", "../notes", "a/b"} {
		res := call(owner, "shape_show", map[string]any{"app": app, "id": "c1"})
		if !res.IsError || len(*calls) != 1 {
			t.Fatalf("app %q was accepted", app)
		}
	}
}

// The real path, no stub: a member's wish from a vendor client reaches the
// shape service, and the ledger the owner reads names that client.
func TestGatewayShapeLedgerNamesClient(t *testing.T) {
	home, source := t.TempDir(), t.TempDir()
	oldLookup, oldOptions, oldRoot, oldActor := shapeAppLookup, shapeServiceOptions, shapeTrackingRoot, shapeAuthoredActor
	t.Cleanup(func() {
		shapeAppLookup, shapeServiceOptions, shapeTrackingRoot, shapeAuthoredActor = oldLookup, oldOptions, oldRoot, oldActor
	})
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "notes", SourceDir: source}, nil }
	shapeServiceOptions = func(string) shape.Options { return shape.Options{Home: home} }
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }
	shapeAuthoredActor = func(string) (string, error) { return "owner-agent", nil }
	stubShapingAgent(t)
	ctx, connect := gatewayTypedServer(t)
	t.Chdir(home)
	member := gatewayShapeCaller{tier: "member", user: "member@example.com", circle: "company", groups: "support",
		task: "task-1", key: "key-1", client: " Claude\tDesktop "}
	res, err := connect(member).CallTool(ctx, &mcpsdk.CallToolParams{Name: "shape_wish",
		Arguments: map[string]any{"host": "home", "app": "notes", "request": "Change the header"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("wish refused: %s", res.Content[0].(*mcpsdk.TextContent).Text)
	}
	svc := shape.Service{App: shape.App{Name: "notes", SourceDir: source, Owner: "owner@example.com"}, Options: shape.Options{Home: home}}
	ledger, err := svc.Ledger(shape.Caller{Principal: "owner@example.com"}, true, "", -1)
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Problems) != 1 || len(ledger.Problems[0].Attempts) != 1 {
		t.Fatalf("ledger = %+v", ledger)
	}
	attempt := ledger.Problems[0].Attempts[0]
	if !reflect.DeepEqual(attempt.Clients, []string{"Claude Desktop"}) || attempt.Request != "Change the header" {
		t.Fatalf("attempt = %+v, want the client attribution", attempt)
	}
	if text := ledger.Text(); !strings.Contains(text, "client    Claude Desktop") {
		t.Fatalf("ledger text has no client line:\n%s", text)
	}
}

func TestGatewayMemberShapeListView(t *testing.T) {
	stubSiteShape(t)
	dir := gatewayShapeScopes(t)
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "notes", SourceDir: dir}, nil }
	old := siteShapeExecute
	siteShapeExecute = func(_ context.Context, r shapeCLIRequest) (any, error) {
		// shape_list maps to the "status" verb (atlas typed tool Sub). This
		// runs on the server's goroutine: t.Fatalf here would Goexit it and
		// leave the client waiting for a reply that never comes, so a wrong
		// verb is returned as a tool error instead.
		if r.Verb != "status" {
			return nil, fmt.Errorf("test stub: verb = %q, want status", r.Verb)
		}
		return shape.Status{App: "notes", Principal: r.User, Host: &shape.HostStatus{}, Candidates: []shape.Candidate{
			{ID: "1111111111111111", App: "notes", Principal: r.User, Status: "ready", Workspace: "/private/host/work", ActivationPrincipal: "owner"},
		}}, nil
	}
	t.Cleanup(func() { siteShapeExecute = old })
	ctx, connect := gatewayTypedServer(t)
	for _, name := range []string{"duet", "dots", "minis"} {
		member := gatewayShapeCaller{tier: "member", user: "member@example.com", circle: "contractor", groups: "support", client: name, task: name + "-list", key: name + "-list-key"}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		res, err := connect(member).CallTool(callCtx, &mcpsdk.CallToolParams{Name: "shape_list", Arguments: map[string]any{"app": "notes"}})
		cancel()
		if err != nil || res.IsError {
			t.Fatalf("%s list: %v %+v", name, err, res)
		}
		data, _ := json.Marshal(res.StructuredContent)
		if !strings.Contains(string(data), "1111111111111111") || strings.Contains(string(data), "/private/host") || strings.Contains(string(data), "\"host\"") || strings.Contains(string(data), "activation_principal") {
			t.Fatalf("%s leaked list: %s", name, data)
		}
	}
}

func TestGatewayMemberApproveFilesOwnerRequest(t *testing.T) {
	home, source := t.TempDir(), t.TempDir()
	oldLine := siteHostOwnerLine
	siteHostOwnerLine = func() string { return siteTestHostOwner }
	t.Cleanup(func() { siteHostOwnerLine = oldLine })
	if err := os.WriteFile(filepath.Join(source, "shaped.json"), []byte(`{"scopes":{"approve":{"circles":["contractor"],"groups":["approvers"]},"shape":{"circles":["contractor"],"groups":["support"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	// The source is a real repository, as an app's source always is, so the
	// service can report the live version before and after.
	repo, err := gogit.PlainInit(source, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("shaped.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("base", &gogit.CommitOptions{Author: &object.Signature{Name: "Example", Email: "example@example.invalid", When: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	oldLookup, oldOptions, oldActor := shapeAppLookup, shapeServiceOptions, shapeAuthoredActor
	t.Cleanup(func() {
		shapeAppLookup, shapeServiceOptions, shapeAuthoredActor = oldLookup, oldOptions, oldActor
	})
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "notes", SourceDir: source}, nil }
	shapeServiceOptions = func(string) shape.Options { return shape.Options{Home: home} }
	shapeAuthoredActor = func(string) (string, error) { return "owner-agent", nil }
	owner := siteTestHostOwner
	svc := shape.Service{App: shape.App{Name: "notes", SourceDir: source, Owner: owner}, Options: shape.Options{Home: home}}
	id := "1111111111111111"
	dir, err := svc.CandidateDir(owner, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	want := shape.Candidate{ID: id, App: "notes", Principal: "member@example.com", ActivationPrincipal: owner, Status: shape.Ready, Request: "Change title"}
	if err := shape.SaveCandidate(dir, want); err != nil {
		t.Fatal(err)
	}
	before, err := svc.Status(context.Background(), shape.Caller{Principal: owner})
	if err != nil {
		t.Fatalf("live version before the requests: %v", err)
	}
	ctx, connect := gatewayTypedServer(t)
	for _, name := range []string{"duet", "dots", "minis"} {
		member := gatewayShapeCaller{tier: "member", user: "member@example.com", circle: "contractor", groups: "approvers", client: name, task: name + "-approve", key: name + "-approve-key"}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		res, err := connect(member).CallTool(callCtx, &mcpsdk.CallToolParams{Name: "shape_approve", Arguments: map[string]any{"app": "notes", "id": id}})
		cancel()
		if err != nil || res.IsError {
			if res != nil && len(res.Content) > 0 {
				t.Fatalf("%s approve request: %v: %s", name, err, res.Content[0].(*mcpsdk.TextContent).Text)
			}
			t.Fatalf("%s approve request: %v %+v", name, err, res)
		}
		data, _ := json.Marshal(res.StructuredContent)
		if !strings.Contains(string(data), "requested: the owner has been asked to approve candidate "+id) || !strings.Contains(string(data), "shape_list") {
			t.Fatalf("%s result: %s", name, data)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("owner queue has %d candidates, want original and three requests", len(entries))
	}
	for _, entry := range entries {
		c, err := svc.Show(ctx, shape.Caller{Principal: owner}, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if c.ID != id && (c.Kind != shape.KindRequest || c.Source.Ref != id || c.Status != shape.Requested) {
			t.Fatalf("owner queue item: %+v", c)
		}
	}
	original, err := svc.Show(ctx, shape.Caller{Principal: owner}, id)
	// Show fills defaults (actor, empty lists), so compare what approval
	// would have changed, not the whole record.
	if err != nil || original.ID != want.ID || original.Status != want.Status || original.Request != want.Request ||
		original.Principal != want.Principal || original.Rev != want.Rev || original.BaseRev != want.BaseRev || original.Verdict != nil {
		t.Fatalf("original candidate changed: %+v %v", original, err)
	}
	status, err := svc.Status(ctx, shape.Caller{Principal: owner})
	if err != nil || status.Active != before.Active {
		t.Fatalf("live version changed: before %q, after %+v %v", before.Active, status, err)
	}
}
