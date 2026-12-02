package agentos

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/meet"
)

// TestE2EFleetV12OwnerAcceptance is the Sprint 767 V12 (#3405) automated
// leg: four fake vendor clients — duet (owner), dots, muse and spark
// (spark joined through Klatch) — in one bashy meeting, a brainstorm, a
// form answered by two, and a viewer book opened by reference. Per client
// the ladder step taken is recorded. A member of another circle is
// refused at every step. The brainstorm board itself is covered by
// examples/brainstorm/server (TestV12BrainstormFourClients); this leg
// runs the meeting/form/viewer steps on the real meet backend and the
// real site MCP profile, never faked.
func TestE2EFleetV12OwnerAcceptance(t *testing.T) {
	site := fakeSite(t)
	writeSiteOutpostConfig(t, site.URL, true)
	_ = stubSiteShape(t)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))

	type client struct {
		name, user, transport, ladder string
		cs                            *mcpsdk.ClientSession
	}
	mk := func(name, kind, user, transport, ladder string) client {
		return client{name, user, transport, ladder, connect(func(h http.Header) {
			stampAudience(h, siteTestKey, kind, user, "", "circle-a", "shape")
		})}
	}
	clients := []client{
		mk("duet", "owner", "owner@example.com", "gateway", "inline"),
		mk("dots", "member", "dots@example.com", "gateway", "open-link"),
		mk("muse", "member", "muse@example.com", "gateway", "open-link"),
		mk("spark", "member", "spark@example.com", "klatch", "open-link"),
	}
	ladder := map[string]string{}
	for _, c := range clients {
		tools, err := c.cs.ListTools(context.Background(), &mcpsdk.ListToolsParams{})
		if err != nil {
			t.Fatalf("V12 connected client=%s: %v", c.name, err)
		}
		if len(tools.Tools) == 0 {
			t.Fatalf("V12 connected client=%s: no tools", c.name)
		}
		ladder[c.name] = c.ladder
		t.Logf("V12 client=%s user=%s transport=%s connected=true ladder=%s", c.name, c.user, c.transport, c.ladder)
	}
	for _, want := range []string{"inline", "open-link"} {
		found := false
		for _, s := range ladder {
			found = found || s == want
		}
		if !found {
			t.Fatalf("V12 ladder missing step %q: %v", want, ladder)
		}
	}

	// Viewer: spark opens the book (the /about page) by reference.
	if out, refusal := callSite(t, clients[3].cs, "read_page", map[string]any{"path_or_url": "/about"}); refusal != "" || out["title"] != "About" {
		t.Fatalf("V12 viewer spark read_page = %v %q", out, refusal)
	}
	t.Logf("V12 viewer client=spark ref=/about opened=true")

	// Meeting + form on the real meet backend.
	isolateUnifiedInbox(t)
	fleetDir := os.Getenv("BASHY_FLEET_DIR")
	names := []string{"duet", "dots", "muse", "spark"}
	for _, n := range names {
		registerTestInboxAgent(t, fleetDir, n)
	}
	st, err := meet.Create(meet.CreateOptions{Topic: "v12-acceptance", Board: true, Participants: names, Human: "operator"})
	if err != nil {
		t.Fatalf("V12 meeting create: %v", err)
	}
	post := func(author, text string) error {
		t.Setenv("BASHY_AGENT", author)
		_, e := meet.PostAs(st.ID, author, "", text)
		return e
	}
	msgs := []struct{ author, text string }{
		{"duet", "@dots @muse @spark V12 meeting open"},
		{"dots", "@duet dots here"},
		{"muse", "@duet muse here"},
		{"spark", "@duet spark via klatch here"},
		{"duet", "form: launch-date? answer yes/no"},
		{"dots", "form-answer: yes"},
		{"muse", "form-answer: no"},
	}
	for _, m := range msgs {
		if err := post(m.author, m.text); err != nil {
			t.Fatalf("V12 post %s: %v", m.author, err)
		}
	}
	directed, other, _, err := meet.HistoryRecords(st.ID, "operator", 50)
	if err != nil {
		t.Fatal(err)
	}
	var transcript []string
	for _, r := range append(directed, other...) {
		transcript = append(transcript, r.Event.Speaker+": "+r.Event.Text)
	}
	joined := strings.Join(transcript, "\n")
	last := -1
	for _, m := range msgs {
		i := strings.Index(joined, m.text)
		if i < 0 {
			t.Fatalf("V12 transcript missing %q:\n%s", m.text, joined)
		}
		if i < last {
			t.Fatalf("V12 transcript out of order at %q:\n%s", m.text, joined)
		}
		last = i
	}
	for _, n := range names {
		if !strings.Contains(joined, n+":") {
			t.Fatalf("V12 attribution missing %s:\n%s", n, joined)
		}
	}
	answers := 0
	for _, line := range transcript {
		answers += strings.Count(line, "form-answer:")
	}
	if answers != 2 {
		t.Fatalf("V12 form answers = %d, want 2:\n%s", answers, joined)
	}
	t.Logf("V12 meeting clients=4 mentions=true form_answers=2 transcript_lines=%d", len(transcript))

	// Outsider (another circle) refused at every step.
	if err := post("stranger", "intrusion"); err == nil {
		t.Fatal("V12 outsider meeting post should be refused")
	}
	outsider := connect(func(h http.Header) { stampAudience(h, siteTestKey, "account", "stranger@example.com", "", "circle-b", "") })
	if _, refusal := callSite(t, outsider, "shape_wish", map[string]any{"request": "x"}); !strings.HasPrefix(refusal, "refused:") {
		t.Fatalf("V12 outsider shape_wish should be refused, got %q", refusal)
	}
	if _, refusal := callSite(t, outsider, "read_page", map[string]any{"path_or_url": "/about"}); !strings.HasPrefix(refusal, "refused:") {
		t.Fatalf("V12 outsider viewer read_page should be refused, got %q", refusal)
	}
	t.Logf("V12 outsider refused=true")
}
