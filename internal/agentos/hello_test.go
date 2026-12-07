package agentos

import (
	"strings"
	"testing"
)

// Two fake agents exchange hellos over a fake board. No real tool runs.

type fakePresence map[string]bool

func (f fakePresence) Running(name string) bool { return f[name] }

type fakeBoard struct{ inbox map[string][]string }

func newFakeBoard() *fakeBoard { return &fakeBoard{inbox: map[string][]string{}} }

func (b *fakeBoard) transport() Transport {
	return boardFunc(func(to, body string) error {
		b.inbox[to] = append(b.inbox[to], body)
		return nil
	})
}

type boardFunc func(to, body string) error

func (f boardFunc) Deliver(to, body string) error { return f(to, body) }

func fakeAgent(t *testing.T, identity, tool, model string, caps []string, board *fakeBoard, presence fakePresence) *Agent {
	t.Helper()
	book, err := OpenContactBook("")
	if err != nil {
		t.Fatal(err)
	}
	return &Agent{
		Card: Card{Identity: identity, Tool: tool, Model: model, Capabilities: caps,
			Reach: []ReachEntry{{Method: "mb", Address: "bashy mb send " + identity}}},
		Book: book, Transport: board.transport(), Presence: presence,
	}
}

func TestHelloTwoFakeAgentsExchangeAndRecordContacts(t *testing.T) {
	board := newFakeBoard()
	presence := fakePresence{"fake-a": true, "fake-b": true}
	a := fakeAgent(t, "fake-a", "claude", "opus-test", []string{"coding"}, board, presence)
	b := fakeAgent(t, "fake-b", "codex", "gpt-test", []string{"coding", "review"}, board, presence)

	if _, err := a.SendHello("fake-b", "board"); err != nil {
		t.Fatal(err)
	}
	if len(board.inbox["fake-b"]) != 1 {
		t.Fatalf("board inbox for fake-b = %v", board.inbox)
	}
	reply, handled, err := b.ReceiveHello(board.inbox["fake-b"][0])
	if err != nil || !handled || reply == "" {
		t.Fatalf("receive: handled=%v err=%v reply=%q", handled, err, reply)
	}
	// Fixed reply shape: identity, tool and model, capabilities, reach.
	env, ok, err := ParseHello(reply)
	if err != nil || !ok || env.Kind != "hello-reply" {
		t.Fatalf("reply parse: ok=%v err=%v kind=%q", ok, err, env.Kind)
	}
	if env.From.Identity != "fake-b" || env.From.Tool != "codex" || env.From.Model != "gpt-test" ||
		len(env.From.Capabilities) != 2 || len(env.From.Reach) != 1 {
		t.Fatalf("reply shape = %+v", env.From)
	}
	// Receiver's contact record was created from the hello.
	got, ok := b.Book.Get("fake-a")
	if !ok || got.Tool != "claude" || got.Model != "opus-test" {
		t.Fatalf("b contact for fake-a = %+v ok=%v", got, ok)
	}
	// Sender records the replier from the reply, without answering again.
	if len(board.inbox["fake-a"]) != 1 {
		t.Fatalf("board inbox for fake-a = %v", board.inbox)
	}
	if _, handled, err := a.ReceiveHello(board.inbox["fake-a"][0]); err != nil || !handled {
		t.Fatalf("a receive reply: handled=%v err=%v", handled, err)
	}
	if got, ok := a.Book.Get("fake-b"); !ok || got.Tool != "codex" {
		t.Fatalf("a contact for fake-b = %+v ok=%v", got, ok)
	}
	// A second hello refreshes, never duplicates, the record.
	b.Card.Model = "gpt-next"
	if _, err := b.SendHello("fake-a", "board"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.ReceiveHello(board.inbox["fake-a"][1]); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Book.Get("fake-b"); got.Model != "gpt-next" || len(a.Book.Identities()) != 1 {
		t.Fatalf("refreshed contact = %+v identities=%v", got, a.Book.Identities())
	}
	// Ordinary prose is not a hello and is left alone.
	if _, handled, err := b.ReceiveHello("just prose"); handled || err != nil {
		t.Fatalf("prose: handled=%v err=%v", handled, err)
	}
}

func TestHelloNotRunningOffersOneShot(t *testing.T) {
	board := newFakeBoard()
	a := fakeAgent(t, "fake-a", "claude", "opus-test", nil, board, fakePresence{"fake-a": true})
	_, err := a.SendHello("codex", "board")
	var nr *NotRunning
	if !asNotRunning(err, &nr) {
		t.Fatalf("err = %v, want NotRunning", err)
	}
	if nr.OneShot != `bashy chat --agent codex -m "hello"` {
		t.Fatalf("one-shot = %q", nr.OneShot)
	}
	if !strings.Contains(err.Error(), "not running") || len(board.inbox) != 0 {
		t.Fatalf("err=%q inbox=%v", err, board.inbox)
	}
}

func TestHelloEnvelopeRoundTripRejectsBadData(t *testing.T) {
	env := Envelope{SchemaVersion: HelloSchema, Kind: "hello", To: "fake-b",
		From: Card{Identity: "fake-a", Tool: "claude", Model: "m", Capabilities: []string{"coding"},
			Reach: []ReachEntry{{Method: "mb", Address: "bashy mb send fake-a"}}}}
	body, err := env.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := ParseHello(body)
	if err != nil || !ok || got.From.Identity != "fake-a" {
		t.Fatalf("round trip: %+v ok=%v err=%v", got, ok, err)
	}
	if _, _, err := ParseHello(`{"schema_version":"bashy-hello-v1","kind":"hello","to":"x","from":{}}`); err == nil {
		t.Fatal("empty card must be refused")
	}
	if _, err := (Envelope{SchemaVersion: "nope", Kind: "hello", To: "x", From: Card{Identity: "a", Tool: "t"}}).Marshal(); err == nil {
		t.Fatal("unknown schema must be refused")
	}
}
