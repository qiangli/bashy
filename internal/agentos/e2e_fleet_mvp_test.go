package agentos

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/meet"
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

	// Share-docs leg: run the real share-docs flow (Drive-sourced file, approval
	// bound to files and members, mail to circle across vendor clients) from
	// this leg; a failing flow fails the scenario.
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("BLOCKED: go not on PATH, cannot run share-docs flow: %v", err)
	}
	sd := exec.Command(gobin, "-C", "../../examples/share-docs", "test", "-count=1",
		"-run", "TestSources|TestE2EMailToCircleAcrossVendorClients|TestApprovalIsBoundToFilesAndCurrentMembers")
	sd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := sd.CombinedOutput(); err != nil {
		t.Fatalf("share-docs flow failed: %v\n%s", err, out)
	}

	// muse (contractor member) wishes; ledger records principal.
	if out, refusal := callSite(t, clients["muse"], "shape_wish", map[string]any{"request": "add team photo", "page": "/about"}); refusal != "" || out["principal"] != "muse@example.com" {
		t.Fatalf("muse shape_wish = %v %s", out, refusal)
	}
	candidateID := "c1" // stubbed candidate id from stubSiteShape

	// Visitor wish leg: the site MCP profile admits shape_wish for owner and
	// member tiers only, so a signed-in visitor (account tier) is refused here
	// and nothing reaches the ledger. The visitor-wish -> owner-approve path is
	// the hosted gateway/R5a owner-request flow, not this surface: BLOCKED until
	// the gateway leg lands (never faked as a pass).
	visitor := connect(func(h http.Header) { stampAudience(h, siteTestKey, "account", "", "v123", "", "") })
	if _, refusal := callSite(t, visitor, "shape_wish", map[string]any{"request": "add a map", "page": "/contact"}); !strings.HasPrefix(refusal, "refused:") {
		t.Fatalf("visitor shape_wish on the site profile should be refused, got %q", refusal)
	}
	t.Log("BLOCKED: visitor wish -> owner approve needs the gateway/R5a leg (hosted fleet scenario); site profile refusal asserted")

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
