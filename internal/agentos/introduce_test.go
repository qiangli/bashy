package agentos

import (
	"strings"
	"testing"
)

// Three fake agents: B introduces C to A. No real tool, network or outpost.

type fakeLookup map[string]Reference

func (f fakeLookup) Published(name string) (Reference, error) {
	r, ok := f[name]
	if !ok {
		return Reference{}, &Refused{Name: name, Cause: name + " does not resolve", Fix: "bashy whois " + name}
	}
	return r, nil
}

type fakeRights struct {
	owner   string
	circles map[string]bool
}

func (f fakeRights) SelfOwner() string          { return f.owner }
func (f fakeRights) InCircle(owner string) bool { return f.circles[owner] }

func fakeIntroducer(t *testing.T, identity string, board *fakeBoard, lookup fakeLookup, rights fakeRights) *Introducer {
	t.Helper()
	book, err := OpenIntroBook("")
	if err != nil {
		t.Fatal(err)
	}
	return &Introducer{Identity: identity, Book: book, Transport: board.transport(), Lookup: lookup, Rights: rights}
}

func TestIntroduceSameOwnerAcceptRecordsUsableReference(t *testing.T) {
	board := newFakeBoard()
	lookup := fakeLookup{"agy": {Name: "agy", Owner: "owner@example.com",
		Reach: []ReachEntry{{Method: "chat", Address: "bashy chat send agy"}, {Method: "ssh", Address: "ssh outpost-2"}}}}
	codex := fakeIntroducer(t, "codex", board, lookup, fakeRights{owner: "owner@example.com"})
	claude := fakeIntroducer(t, "claude", board, lookup, fakeRights{owner: "owner@example.com"})

	env, err := codex.Introduce("claude", "agy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	// A reference, not credentials: the body carries name, owner, route only.
	body, _ := env.Marshal()
	for _, secret := range []string{"token", "secret", "password", "credential", "api_key", "apikey"} {
		if strings.Contains(strings.ToLower(body), secret) {
			t.Fatalf("introduction carries %q: %s", secret, body)
		}
	}
	if len(board.inbox["claude"]) != 1 {
		t.Fatalf("inbox = %v", board.inbox)
	}
	ack, handled, err := claude.Accept(board.inbox["claude"][0])
	if err != nil || !handled || ack == nil || ack.Kind != "introduction-accept" {
		t.Fatalf("accept: handled=%v err=%v ack=%+v", handled, err, ack)
	}
	routes, tier, ok := claude.ReachVia("agy")
	if !ok || tier != "same-owner" || len(routes) != 2 {
		t.Fatalf("reach via agy: routes=%v tier=%q ok=%v", routes, tier, ok)
	}
	// The acceptance went back to the introducer and records nothing there.
	if len(board.inbox["codex"]) != 1 {
		t.Fatalf("introducer inbox = %v", board.inbox)
	}
	if _, _, ok := codex.ReachVia("agy"); ok {
		t.Fatal("introducer must not gain a reference from its own introduction")
	}
	// A second introduction refreshes, never duplicates.
	if _, err := codex.Introduce("claude", "agy", "chat"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := claude.Accept(board.inbox["claude"][1]); err != nil {
		t.Fatal(err)
	}
	if names := claude.Book.Names(); len(names) != 1 || names[0] != "agy" {
		t.Fatalf("names = %v", names)
	}
	// Prose passes through untouched.
	if _, handled, err := claude.Accept("just prose"); handled || err != nil {
		t.Fatalf("prose: handled=%v err=%v", handled, err)
	}
}

func TestIntroduceCrossOwnerCircleGetsOnlyCircleRoutes(t *testing.T) {
	board := newFakeBoard()
	lookup := fakeLookup{"muse": {Name: "muse", Owner: "other@example.com",
		Reach: []ReachEntry{{Method: "ssh", Address: "ssh phone-host"}, {Method: "chat", Address: "bashy chat send muse"}}}}
	b := fakeIntroducer(t, "codex", board, lookup, fakeRights{owner: "owner@example.com"})
	a := fakeIntroducer(t, "claude", board, lookup, fakeRights{owner: "owner@example.com", circles: map[string]bool{"other@example.com": true}})

	if _, err := b.Introduce("claude", "muse", "chat"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Accept(board.inbox["claude"][0]); err != nil {
		t.Fatal(err)
	}
	routes, tier, ok := a.ReachVia("muse")
	if !ok || tier != "circle" || len(routes) != 1 || routes[0].Method != "chat" {
		t.Fatalf("circle reach: routes=%v tier=%q ok=%v, want only the hosted-plane route", routes, tier, ok)
	}
}

func TestIntroduceCrossOwnerNoCircleRefusedWithCauseAndFix(t *testing.T) {
	board := newFakeBoard()
	lookup := fakeLookup{"muse": {Name: "muse", Owner: "other@example.com",
		Reach: []ReachEntry{{Method: "chat", Address: "bashy chat send muse"}}}}
	b := fakeIntroducer(t, "codex", board, lookup, fakeRights{owner: "owner@example.com"})
	a := fakeIntroducer(t, "claude", board, lookup, fakeRights{owner: "owner@example.com"})

	if _, err := b.Introduce("claude", "muse", "peer"); err != nil {
		t.Fatal(err)
	}
	_, _, err := a.Accept(board.inbox["claude"][0])
	var r *Refused
	if !asRefused(err, &r) {
		t.Fatalf("err = %v, want Refused", err)
	}
	if !strings.Contains(r.Cause, "other@example.com") || !strings.Contains(r.Cause, "not in a circle") {
		t.Fatalf("cause = %q", r.Cause)
	}
	if !strings.Contains(r.Fix, "circle") || !strings.Contains(r.Fix, "grants nothing") {
		t.Fatalf("fix = %q", r.Fix)
	}
	// No grant was issued: nothing recorded, no acceptance sent back.
	if names := a.Book.Names(); len(names) != 0 {
		t.Fatalf("refused acceptance recorded %v", names)
	}
	if len(board.inbox["codex"]) != 0 {
		t.Fatalf("refusal must not send an acceptance: %v", board.inbox)
	}
}

func TestIntroduceNoPublishedRouteRefused(t *testing.T) {
	routes, _, err := ResolveReference("me@example.com", nil,
		Reference{Name: "ghost", Owner: "me@example.com"})
	var r *Refused
	if !asRefused(err, &r) || routes != nil {
		t.Fatalf("routes=%v err=%v, want Refused", routes, err)
	}
	if !strings.Contains(r.Fix, "whois") {
		t.Fatalf("fix = %q", r.Fix)
	}
}

func TestIntroduceSituationChannelFollowsStory7Table(t *testing.T) {
	if got := viaForSituation(classifySituation(nil, nil)); got != "board" {
		t.Fatalf("no outpost via = %q, want board", got)
	}
	peer := classifySituation([]outpostCheckRow{{Item: "installed", Status: "ok"}, {Item: "daemon", Status: "ok"}, {Item: "pairing", Status: "action"}}, nil)
	if got := viaForSituation(peer); got != "board" {
		t.Fatalf("unpaired via = %q, want board (an unpaired outpost cannot send)", got)
	}
	paired := classifySituation([]outpostCheckRow{{Item: "installed", Status: "ok"}, {Item: "daemon", Status: "ok"}, {Item: "pairing", Status: "ok"}}, nil)
	if got := viaForSituation(paired); got != "chat" {
		t.Fatalf("paired via = %q, want chat (situation c)", got)
	}
}

func TestIntroductionEnvelopeRejectsBadData(t *testing.T) {
	good := Introduction{SchemaVersion: IntroduceSchema, Kind: "introduction", From: "codex", To: "claude",
		About: Reference{Name: "agy", Reach: []ReachEntry{{Method: "chat", Address: "bashy chat send agy"}}}}
	body, err := good.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := ParseIntroduction(body)
	if err != nil || !ok || got.About.Name != "agy" {
		t.Fatalf("round trip: %+v ok=%v err=%v", got, ok, err)
	}
	if _, err := (Introduction{SchemaVersion: "nope", Kind: "introduction", From: "a", To: "b", About: Reference{Name: "c"}}).Marshal(); err == nil {
		t.Fatal("unknown schema must be refused")
	}
	if _, _, err := ParseIntroduction(`{"schema_version":"bashy-introduction-v1","kind":"introduction","from":"a","to":"b","about":{}}`); err == nil {
		t.Fatal("empty reference must be refused")
	}
}
