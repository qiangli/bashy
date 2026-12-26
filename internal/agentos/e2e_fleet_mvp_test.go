package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	ygit "github.com/qiangli/yoke/git"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
)

// TestE2EFleetMVP is Sprint 767 V8 (#3397) MVP leg: three fake vendor clients
// — "duet" (owner, web-only), "dots" (admin), "muse" (contractor) — room
// brainstorm via the meet backend (room_post/room_read wrappers), share-docs
// Drive leg verified by examples/share-docs (V17 cherry-picked 4993ce3f), and
// shape wish -> preview (text) -> owner approve -> undo via typed shape_*
// tools, with attribution and outsider refusal. MCP room_* tools (V6) have
// no branch on any remote, so that MCP surface stays BLOCKED; the room leg
// runs on the real meet backend the V6 tools will wrap, never faked.
func TestE2EFleetMVP(t *testing.T) {
	site := fakeSite(t)
	writeSiteOutpostConfig(t, site.URL, true)
	calls := stubSiteShape(t)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))

	clients := map[string]*mcpsdk.ClientSession{
		"duet": connect(func(h http.Header) {
			stampAudience(h, siteTestKey, "owner", "owner@example.com", "", "circle-a", "shape")
		}),
		"dots": connect(func(h http.Header) {
			stampAudience(h, siteTestKey, "member", "dots@example.com", "", "circle-a", "shape")
		}),
		"muse": connect(func(h http.Header) {
			stampAudience(h, siteTestKey, "member", "muse@example.com", "", "circle-a", "shape")
		}),
	}
	// ListTools: shape tools present; room/share tools BLOCKED (V6/V17 not merged).
	tools, err := clients["duet"].ListTools(context.Background(), &mcpsdk.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"shape_wish", "shape_preview", "shape_approve", "shape_undo"} {
		if !names[want] {
			t.Fatalf("BLOCKED: %s missing from site profile", want)
		}
	}
	for _, blocked := range []string{"room_post", "room_read"} {
		if !names[blocked] {
			t.Logf("BLOCKED: MCP %s tool not on any landed branch (V6 unmerged) — room leg below uses the meet backend it will wrap", blocked)
		}
	}

	// Room brainstorm (room_post/room_read over meet): all three post with
	// @mentions; transcript reads back in order with author attribution.
	func() {
		isolateUnifiedInbox(t)
		fleetDir := os.Getenv("BASHY_FLEET_DIR")
		for _, n := range []string{"duet", "dots", "muse"} {
			registerTestInboxAgent(t, fleetDir, n)
		}
		st, err := meet.Create(meet.CreateOptions{Topic: "brainstorm", Board: true, Participants: []string{"duet", "dots", "muse"}, Human: "operator"})
		if err != nil {
			t.Fatalf("room create: %v", err)
		}
		roomPost := func(author, text string) error {
			t.Setenv("BASHY_AGENT", author)
			_, e := meet.PostAs(st.ID, author, "", text)
			return e
		}
		roomRead := func(reader string) string {
			directed, other, _, err := meet.HistoryRecords(st.ID, reader, 20)
			if err != nil {
				t.Fatalf("room_read %s: %v", reader, err)
			}
			var b strings.Builder
			for _, r := range append(directed, other...) {
				b.WriteString(r.Event.Speaker + ": " + r.Event.Text + "\n")
			}
			return b.String()
		}
		if err := roomPost("duet", "@dots @muse brainstorm: launch page ideas"); err != nil {
			t.Fatalf("room_post duet: %v", err)
		}
		if err := roomPost("dots", "@duet agreed, adding admin notes"); err != nil {
			t.Fatalf("room_post dots: %v", err)
		}
		if err := roomPost("muse", "@duet contractor can build it"); err != nil {
			t.Fatalf("room_post muse: %v", err)
		}
		transcript := roomRead("operator") // neutral reader: HistoryRecords excludes a reader's own posts by design
		for _, want := range []string{"duet", "launch page ideas", "dots", "admin notes", "muse", "contractor can build it"} {
			if !strings.Contains(transcript, want) {
				t.Fatalf("room transcript missing %q:\n%s", want, transcript)
			}
		}
		if err := roomPost("stranger", "intrusion"); err == nil {
			t.Fatal("outsider room_post should be refused (not invited)")
		}
	}()

	// Share-docs leg: Drive-sourced approval flow is covered by share-docs
	// tests in dhnt/examples, run by e2e_fleet.sh when examples/ is filled.

	// muse (contractor member) wishes; ledger records principal.
	if out, refusal := callSite(t, clients["muse"], "shape_wish", map[string]any{"request": "add team photo", "page": "/about"}); refusal != "" || out["principal"] != "muse@example.com" {
		t.Fatalf("muse shape_wish = %v %s", out, refusal)
	}
	candidateID := "c1" // stubbed candidate id from stubSiteShape

	// duet (owner) previews (text fallback = structured content) and approves; undo restores.
	if out, refusal := callSite(t, clients["duet"], "shape_preview", map[string]any{"id": candidateID}); refusal != "" || out["principal"] != "owner@example.com" {
		t.Fatalf("duet shape_preview = %v %s", out, refusal)
	}
	if _, refusal := callSite(t, clients["duet"], "shape_approve", map[string]any{"id": candidateID}); refusal != "" {
		t.Fatalf("duet shape_approve: %s", refusal)
	}
	if _, refusal := callSite(t, clients["duet"], "shape_undo", nil); refusal != "" {
		t.Fatalf("duet shape_undo: %s", refusal)
	}

	// Ledger order + attribution.
	wantVerbs := []string{"wish", "preview", "approve", "undo"}
	if len(*calls) != len(wantVerbs) {
		t.Fatalf("ledger calls = %+v", *calls)
	}
	for i, verb := range wantVerbs {
		if (*calls)[i].Verb != verb {
			t.Fatalf("ledger[%d] verb=%q want %q (%+v)", i, (*calls)[i].Verb, verb, *calls)
		}
	}
	if (*calls)[0].User != "muse@example.com" {
		t.Fatalf("wish attribution = %+v", (*calls)[0])
	}

	// Member cannot approve/undo (owner-only); outsider (other circle / anonymous) refused everywhere.
	if _, refusal := callSite(t, clients["dots"], "shape_approve", map[string]any{"id": candidateID}); !strings.HasPrefix(refusal, "refused:") {
		t.Fatalf("dots shape_approve should be refused, got %q", refusal)
	}
	outsider := connect(func(h http.Header) {
		stampAudience(h, siteTestKey, "account", "stranger@example.com", "", "circle-b", "")
	})
	for tool, args := range map[string]map[string]any{"shape_wish": {"request": "x"}, "shape_approve": {"id": candidateID}, "shape_undo": nil} {
		if _, refusal := callSite(t, outsider, tool, args); !strings.HasPrefix(refusal, "refused:") {
			t.Fatalf("outsider %s should be refused, got %q", tool, refusal)
		}
	}
}

func todayReplay(agent string) shape.Delegator {
	return stubShapingDelegate{agent: agent, view: "cmd/server/index.html"}
}

func TestShapingMVPE2E(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv(state.ClientEnv, "")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	f := newTodaySandbox(t, ctx)
	a := f.newOwner("owner-a", "")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Use the shipped Today source with a cheap offline smoke check in its sandbox copy.
	source := t.TempDir()
	if err := os.CopyFS(source, os.DirFS(filepath.Join(f.root, "bundled", "today"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(source, "app.mod"), filepath.Join(source, "go.mod")); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(source, "checks", "go.bsh"), []byte("test -s cmd/server/index.html\n"))
	a.run("app", "add", "today", "--type", "shaped", "--source", source)
	a.run("agent", "add", "fixture-agent", "--tool", "codex", "--model", "gpt5.6-sol")

	// shape-feed files into the invoking repository's todo store.
	work := t.TempDir()
	if _, err := gogit.PlainInit(work, false); err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, args ...string) []byte {
		t.Helper()
		cmd := a.command(args...)
		cmd.Dir = work
		if args[0] == "shape" && args[1] == "wish" {
			cmd.Path = exe
		}
		cmd.Env = append(cmd.Env, "BASHY_AGENT=fixture-agent", "BASHY_TEST_SHAPING_CLI=1", "SHAPE_FEED_BASHY_BIN="+exe, state.ClientEnv+"="+os.Getenv(state.ClientEnv))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, &stderr)
		}
		if args[0] == "shape-feed" {
			out = append(out, stderr.Bytes()...)
		}
		return out
	}
	status := func(t *testing.T, principal string) shape.Status {
		t.Helper()
		return todayAcceptanceJSON[shape.Status](t, run(t, "shape", "status", "today", "--user", principal, "--json"))
	}
	const owner = "owner-a"
	upstream := status(t, owner).Active
	if upstream == "" {
		t.Fatal("Today has no upstream revision")
	}

	cycle := func(t *testing.T, frontEnd string, call func(string, string) []byte) {
		t.Helper()
		c := todayAcceptanceJSON[shape.Candidate](t, call("wish", "Give Today a greeting from "+frontEnd))
		if c.App != "today" || c.ID == "" || c.Status != shape.Ready || c.Rev == "" || c.BaseRev != upstream || c.Rev == upstream {
			t.Fatalf("wish: %+v", c)
		}
		ledger := todayAcceptanceJSON[shape.Ledger](t, run(t, "shape", "ledger", "today", "--json", "--max-bytes=-1"))
		attributed := false
		for _, problem := range ledger.Problems {
			for _, attempt := range problem.Attempts {
				if attempt.Candidate == c.ID && slices.Contains(attempt.Clients, frontEnd) {
					attributed = true
				}
			}
		}
		if !attributed {
			t.Fatalf("wish %s missing client %s in ledger: %+v", c.ID, frontEnd, ledger)
		}
		p := todayAcceptanceJSON[struct{ Candidate shape.Candidate }](t, call("preview", c.ID))
		if p.Candidate.Rev != c.Rev {
			t.Fatalf("preview: %+v", p)
		}
		v := todayAcceptanceJSON[shape.Candidate](t, call("verify", c.ID))
		if v.Status != shape.Verified || v.Verdict == nil || !v.Verdict.Pass {
			t.Fatalf("verify: %+v", v)
		}
		call("approve", c.ID)
		if got := status(t, owner).Active; got != c.Rev {
			t.Fatalf("approved revision %q, want %q", got, c.Rev)
		}
		if frontEnd == "codex-cli" {
			t.Run("per_user", func(t *testing.T) {
				if got := status(t, "owner-b").Active; got != upstream {
					t.Fatalf("second principal during activation: %q, want %q", got, upstream)
				}
			})
		}
		call("undo", "")
		if got := status(t, owner).Active; got != upstream {
			t.Fatalf("undo restored %q, want %q", got, upstream)
		}
	}
	cli := func(t *testing.T, verb, operand string) []byte {
		t.Helper()
		args := []string{"shape", verb, "today", "--json"}
		if operand != "" {
			args = append(args, operand)
		}
		return run(t, args...)
	}
	for _, name := range []string{"codex-cli", "claude-cli"} {
		t.Run("cli/front_end="+name+"/today", func(t *testing.T) {
			t.Setenv(state.ClientEnv, name)
			cycle(t, name, func(verb, operand string) []byte { return cli(t, verb, operand) })
		})
	}
	const target = "src/yoke"
	t.Run("cli/yoke_src", func(t *testing.T) {
		t.Setenv(state.ClientEnv, "codex-cli")
		dir, base := seedShapeYoke(t, a.bashyHome)
		call := func(verb string, args ...string) []byte {
			t.Helper()
			return run(t, append([]string{"shape", verb, target, "--json"}, args...)...)
		}
		pr := todayAcceptanceJSON[src.PR](t, call("wish", "Add a greeting"))
		if pr.ID == "" || pr.State != src.PRStateOpen || pr.TestResult != "pass" || !strings.Contains(pr.TestOutput, "fixture-gate-ran") {
			t.Fatalf("wish = %+v", pr)
		}
		if open := todayAcceptanceJSON[[]src.PR](t, call("status")); len(open) != 1 || open[0].ID != pr.ID {
			t.Fatalf("open proposals = %+v", open)
		}
		if proof := todayAcceptanceJSON[struct{ Verdict string }](t, call("verify", pr.ID)); proof.Verdict != "pass" {
			t.Fatalf("verify = %+v", proof)
		}
		merged := todayAcceptanceJSON[src.PR](t, call("approve", pr.ID))
		if head, err := ygit.ResolveCommit(dir, "local"); err != nil || head == base || head != pr.HeadSHA || merged.State != src.PRStateMerged || merged.MergedSHA != head {
			t.Fatalf("approve = %+v, local = %s (%v)", merged, head, err)
		}
		fresh := todayAcceptanceJSON[src.PR](t, call("wish", "Extend the greeting"))
		closed := todayAcceptanceJSON[src.PR](t, call("undo"))
		if fresh.ID == pr.ID || fresh.State != src.PRStateOpen || closed.ID != fresh.ID || closed.State != src.PRStateClosed {
			t.Fatalf("undo = %+v for fresh proposal %+v", closed, fresh)
		}
		if open := todayAcceptanceJSON[[]src.PR](t, call("status")); len(open) != 0 {
			t.Fatalf("open after undo = %+v", open)
		}
	})
	for _, name := range []string{"duet", "dots"} {
		t.Run("vendor/"+name+"/today", func(t *testing.T) {
			ctx, connect := gatewayTypedServer(t)
			t.Setenv("BASHY_HOME", a.bashyHome)
			t.Setenv("BASHY_OFFLINE", "1")
			t.Setenv("BASHY_SELF", f.bin)
			t.Setenv("PATH", filepath.Dir(f.bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Chdir(work)
			t.Setenv("BASHY_CLOUDBOX_URL", f.hub.URL())
			t.Setenv("BASHY_FLEET_DIR", filepath.Join(a.home, "fleet"))
			t.Setenv("BASHY_APPS_DIR", filepath.Join(a.home, "fleet", "apps"))
			oldActor, oldLine := shapeAuthoredActor, siteHostOwnerLine
			shapeAuthoredActor = func(string) (string, error) { return "fixture-agent", nil }
			siteHostOwnerLine = func() string { return owner }
			t.Cleanup(func() { shapeAuthoredActor, siteHostOwnerLine = oldActor, oldLine })
			stubShapingAgent(t)
			newShapingDelegate = todayReplay
			cycle(t, name, func(verb, operand string) []byte {
				t.Helper()
				key := name + "-" + verb
				client := connect(gatewayShapeCaller{tier: "owner", user: "owner@example.com", client: name, task: key, key: key})
				args := map[string]any{"app": "today"}
				if verb == "wish" {
					args["request"] = operand
				} else if operand != "" {
					args["id"] = operand
				}
				res, err := client.CallTool(ctx, &mcpsdk.CallToolParams{Name: "shape_" + verb, Arguments: args})
				if err != nil {
					t.Fatal(err)
				}
				if verb == "approve" || verb == "undo" {
					if gate := mcpGatedDecode(t, res); gate.State != "gated" || !slices.Equal(gate.Effects, []string{"destroy"}) {
						t.Fatalf("%s gate = %+v", verb, gate)
					}
					// The fake owner settles the gated operation on the host.
					return cli(t, verb, operand)
				}
				if res.IsError {
					t.Fatalf("%s: %s", verb, res.Content[0].(*mcpsdk.TextContent).Text)
				}
				raw, err := json.Marshal(res.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				return todayAcceptanceJSON[struct{ Result json.RawMessage }](t, raw).Result
			})
		})
	}
	t.Run("vendor/yoke_src_including_member_refusal", func(t *testing.T) {
		ctx, connect := gatewayTypedServer(t)
		seedShapeYoke(t, src.Home())
		t.Setenv("BASHY_GATE", "")
		t.Setenv("BASHY_PRINCIPAL", "") // no env principal: the CLI-resolved user binds verify and approve (742a032c)
		oldActor := shapeAuthoredActor
		shapeAuthoredActor = func(string) (string, error) { return "fixture-agent", nil }
		t.Cleanup(func() { shapeAuthoredActor = oldActor })
		stubShapingAgent(t)
		call := func(name, tier, tool string, args map[string]any) *mcpsdk.CallToolResult {
			t.Helper()
			key := name + "-" + tier + "-" + tool
			client := connect(gatewayShapeCaller{tier: tier, user: tier + "@example.com", client: name, task: key, key: key})
			res, err := client.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		wish := map[string]any{"app": target, "request": "Add a greeting"}
		for _, name := range []string{"Duet", "Dots"} {
			var pr, preview src.PR
			decodeSourceResult(t, call(name, "owner", "shape_wish", wish), &pr)
			decodeSourceResult(t, call(name, "owner", "shape_preview", map[string]any{"app": target, "id": pr.ID}), &preview)
			if pr.ID == "" || pr.State != src.PRStateOpen || preview.ID != pr.ID || preview.HeadSHA != pr.HeadSHA || preview.TestResult != "pass" {
				t.Fatalf("%s wish = %+v, preview = %+v", name, pr, preview)
			}
		}
		res := call("Dots", "member", "shape_wish", wish)
		if msg := res.Content[0].(*mcpsdk.TextContent).Text; !res.IsError || !strings.Contains(msg, "require the host owner tier") || !strings.Contains(msg, "Ask the host owner") {
			t.Fatalf("member wish = %s", msg)
		}
	})
	t.Run("intake/feedback", func(t *testing.T) {
		const title = "Sort Today's requests"
		file := func() string {
			return strings.TrimSpace(string(run(t, "feedback", "request", title, "--app", "today")))
		}
		id := file()
		if repeat := file(); id == "" || repeat != id {
			t.Fatalf("feedback IDs %q and %q", id, repeat)
		}
		// Recurrences are tallied under the filing process’s home.
		t.Setenv("BASHY_HOME", a.bashyHome)
		store := todo.AppStore(a.bashyHome, "today")
		items, err := store.List()
		if err != nil || len(items) != 1 || items[0].ID != id || issue.Seen(store, items[0]) != 2 {
			t.Fatalf("feedback items: %+v (%v)", items, err)
		}
		cards := todayAcceptanceJSON[struct{ Approvals []struct{ Need *ask.Need } }](t, run(t, "approve", "list", "--reports", "--json"))
		for _, card := range cards.Approvals {
			if n := card.Need; n != nil && n.Kind == ask.NeedTriage && n.App == "today" && slices.Contains(n.Refs, "todo:"+id) {
				return
			}
		}
		t.Fatalf("missing Today triage card for %s", id)
	})
	t.Run("intake/shape_feed", func(t *testing.T) {
		path := filepath.Join(a.home, "feed.json")
		f.write(path, []byte(`[{"number":17,"title":"Give the feed a greeting","author":"fixture"}]`))
		run(t, "shape", "auto", "on")
		shapeFeed, err := fs.ReadFile(adapterembed.FS, "examples/shape-feed/shape-feed.bsh")
		if err != nil {
			t.Fatal(err)
		}
		shapeFeedPath := filepath.Join(a.home, "shape-feed.bsh")
		f.write(shapeFeedPath, shapeFeed)
		run(t, "commands", "add", "shape-feed", "--set", "exec.0="+f.bin, "--set", "exec.1=--bashsharp", "--set", "exec.2="+shapeFeedPath, "--set", "effects.0=read", "--set", "effects.1=write", "--set", "effects.2=exec", "--set", "effects.3=net")
		out := run(t, "shape-feed", "today", "--source", "file:"+path, "--apply")
		// Approval archives the candidate. Its feed todo retains the ID and revision.
		items, err := todo.RepoStore(work).List()
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.Origin != "feed" || item.Title != "Give the feed a greeting" {
				continue
			}
			if len(item.Shape) != 1 {
				t.Fatalf("feed todo %s has changes %+v: %s", item.ID, item.Shape, out)
			}
			change := item.Shape[0]
			if change.App != "today" || change.Candidate == "" || change.Version == upstream || change.Version != status(t, owner).Active {
				t.Fatalf("feed todo %s linked to %+v: %s", item.ID, change, out)
			}
			return
		}
		t.Fatalf("missing todo for feed issue 17: %s", out)
	})
	t.Run("intake/watch", func(t *testing.T) {
		data := filepath.Join(a.home, "watch.json")
		rules := filepath.Join(a.home, "rules.json")
		f.write(data, []byte(`[{"id":"a","body":"Watch morning"},{"id":"b","body":"Watch evening"}]`))
		command, err := json.Marshal([]string{f.bin, "cat", data})
		if err != nil {
			t.Fatal(err)
		}
		f.write(rules, []byte(fmt.Sprintf(`{"sources":[{"type":"poll","command":%s}],"rules":[{"type":"match"}],"sinks":[{"type":"intake","source":"watch-fixture","kind":"feature","signature":"{{.id}}","text":"{{.body}}","app":"today"}]}`, command)))
		for pass := 1; pass <= 2; pass++ {
			run(t, "watch", "-x", "--rules", rules, "--apply", "--until", "--timeout", "5s")
			items, err := todo.AppStore(a.bashyHome, "today").List()
			if err != nil {
				t.Fatal(err)
			}
			var titles []string
			for _, i := range items {
				if i.Origin == "feedback:watch-fixture" {
					titles = append(titles, i.Title)
					if !strings.HasPrefix(i.Body, "seen 1 times,") {
						t.Fatalf("pass %d: %s", pass, i.Body)
					}
				}
			}
			slices.Sort(titles)
			if !slices.Equal(titles, []string{"Watch evening", "Watch morning"}) {
				t.Fatalf("pass %d watch items: %v", pass, titles)
			}
		}
	})
}
