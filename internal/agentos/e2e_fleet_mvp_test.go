package agentos

import (
	"context"
	"net/http"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestE2EFleetMVP is Sprint 767 V8 (#3397) MVP leg: three fake vendor clients
// on one fleet-mirror site MCP — "duet" (owner, web-only), "dots" (admin
// member), "muse" (contractor member) — shape wish -> preview (text) ->
// owner approve -> undo via typed shape_* tools, with attribution and an
// outsider refusal. Room (room_post/room_read, V6) and share-docs (V17)
// legs are BLOCKED until those tools land on this profile; never faked.
func TestE2EFleetMVP(t *testing.T) {
	site := fakeSite(t)
	writeSiteOutpostConfig(t, site.URL, true)
	calls := stubSiteShape(t)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))

	clients := map[string]*mcpsdk.ClientSession{
		"duet": connect(func(h http.Header) { stampAudience(h, siteTestKey, "owner", "owner@example.com", "", "circle-a", "shape") }),
		"dots": connect(func(h http.Header) { stampAudience(h, siteTestKey, "member", "dots@example.com", "", "circle-a", "shape") }),
		"muse": connect(func(h http.Header) { stampAudience(h, siteTestKey, "member", "muse@example.com", "", "circle-a", "shape") }),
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
	for _, blocked := range []string{"room_post", "room_read", "share_docs"} {
		if !names[blocked] {
			t.Logf("BLOCKED: %s not on site profile yet (V6/V17 branch not merged) — leg skipped, not faked", blocked)
		}
	}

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
	outsider := connect(func(h http.Header) { stampAudience(h, siteTestKey, "account", "stranger@example.com", "", "circle-b", "") })
	for tool, args := range map[string]map[string]any{"shape_wish": {"request": "x"}, "shape_approve": {"id": candidateID}, "shape_undo": nil} {
		if _, refusal := callSite(t, outsider, tool, args); !strings.HasPrefix(refusal, "refused:") {
			t.Fatalf("outsider %s should be refused, got %q", tool, refusal)
		}
	}
}
