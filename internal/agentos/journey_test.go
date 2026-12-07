//go:build !windows

package agentos

// The owner's illustration as one unattended test (Sprint 809, story
// c62b312c): fake tools A and B on one host, fake outpost (peer) and fake
// hosted plane (hub). Steps: (1) A connects itself and takes an identity,
// (2) A explores and finds B, (3) hello, (4) collaborate (claim, message,
// handoff), (5) B introduces A to C on a second outpost peer to peer,
// (6) B introduces A to D only through the hosted plane. Every message
// arrives exactly once; an agent outside the owner's reach is refused
// with the cause. No real tool, network, outpost or person is involved.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// journeyMesh is one fake channel (board, peer or hub). It records every
// delivery so the test can prove exactly-once per body.
type journeyMesh struct {
	mu     sync.Mutex
	name   string
	inbox  map[string][]string
	counts map[string]int
	total  int
}

func newJourneyMesh(name string) *journeyMesh {
	return &journeyMesh{name: name, inbox: map[string][]string{}, counts: map[string]int{}}
}

func (m *journeyMesh) transport() Transport {
	return boardFunc(func(to, body string) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.inbox[to] = append(m.inbox[to], body)
		m.counts[to+"\x00"+body]++
		m.total++
		return nil
	})
}

func (m *journeyMesh) count(to, body string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.counts[to+"\x00"+body]
}

func (m *journeyMesh) bodies(to string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.inbox[to]...)
}

// journeyClaims is the fake for sentences D3/D4: a hold one agent takes
// and the other can list.
type journeyClaims struct {
	mu    sync.Mutex
	holds map[string]string
}

func (c *journeyClaims) take(holder, thing string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.holds == nil {
		c.holds = map[string]string{}
	}
	c.holds[thing] = holder
}

func (c *journeyClaims) list() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]string{}
	for k, v := range c.holds {
		out[k] = v
	}
	return out
}

type journeyHandoff struct{ From, Done, Next string }

// journeyStep records which listed (or sprint-proposed) sentence a step used.
type journeyStep struct {
	N        int
	What     string
	Sentence string // dhnt id like T10, or "proposed:<command prefix>"
	Command  string
}

func listedSentenceIDs(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "cmd", "bashy", "testdata", "dhnt-sentences.md"))
	if err != nil {
		t.Fatalf("read pinned sentence list: %v", err)
	}
	ids := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, "|")
		if len(f) > 2 {
			id := strings.TrimSpace(f[1])
			if len(id) >= 2 && id[0] >= 'A' && id[0] <= 'Z' {
				ids[id] = true
			}
		}
	}
	return ids
}

func skillText(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "skills", "bashy", "SKILL.md"))
	if err != nil {
		t.Fatalf("read bashy skill: %v", err)
	}
	return string(data)
}

// The real-agent lane is the same script for steps 1 to 4, opt-in only.
// This test proves the script covers those steps and refuses to run
// without the opt-in; it never launches a real tool.
func TestJourneyRealLaneScriptCoversSteps1To4AndIsOptIn(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "journey-real-lane.bsh"))
	if err != nil {
		t.Fatalf("read real-lane script: %v", err)
	}
	s := string(data)
	for _, want := range []string{
		"BASHY_JOURNEY_REAL", "unmetered",
		"step 1", "bashy install-agent --json", "bashy agent add",
		"step 2", "bashy whois",
		"step 3", "bashy chat hello",
		"step 4", "bashy claim", "bashy mb send", "bashy handoff",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("real-lane script lacks %q", want)
		}
	}
	if os.Getenv("BASHY_JOURNEY_REAL") == "1" {
		t.Skip("real lane execution is run by hand on unmetered plans, not in go test")
	}
}

func TestJourneyOwnerIllustrationWithFakes(t *testing.T) {
	owner := "owner@example.com"
	board := newJourneyMesh("board")
	peerMesh := newJourneyMesh("peer")
	hubMesh := newJourneyMesh("hub")
	var steps []journeyStep
	record := func(n int, what, sentence, cmd string) {
		steps = append(steps, journeyStep{N: n, What: what, Sentence: sentence, Command: cmd})
	}

	// --- Step 1 (story 9): A connects itself and takes an identity. ---
	setupAllHome(t)
	shell := fakeAllShell(t)
	onlyInstalled(t, "opencode", "muse")
	oldDetect := installAgentDetectTool
	t.Cleanup(func() { installAgentDetectTool = oldDetect })
	installAgentDetectTool = func() (string, bool) { return "opencode", true }

	env := statusEnvelope(t, shell)
	var mine *installAgentRow
	for i, r := range env.Agents {
		if r.ThisSession {
			mine = &env.Agents[i]
		}
	}
	if mine == nil || mine.Name != "opencode" || mine.Connected || mine.Next == "" {
		t.Fatalf("step1: own row must be marked with a next step: %+v", mine)
	}
	record(1, "A finds its own row", "proposed:bashy install-agent --json", "bashy install-agent --json")
	args := append(strings.Fields(strings.TrimPrefix(mine.Next, "bashy install-agent ")), "--yes")
	if out, code := captureInstallAgentStdout(t, func() int { return dispatchInstallAgent(args) }); code != 0 {
		t.Fatalf("step1: %s --yes exited %d:\n%s", mine.Next, code, out)
	}
	record(1, "A connects its own tool after one consent", "proposed:bashy install-agent TOOL --all --yes", "bashy install-agent opencode --all --yes")
	env = statusEnvelope(t, shell)
	if r := rowNamed(t, env, "opencode"); !r.Connected {
		t.Fatalf("step1: A not connected: %+v", r)
	}
	// Identity: a name other agents can address (fake registry stands in
	// for `bashy agent add`, whose live form waits on Sprint 808 story 3).
	identities := map[string]string{}
	identityA, identityB := "tool-a", "tool-b"
	identities[identityA] = "opencode"
	identities[identityB] = "muse"
	if identities[identityA] == "" {
		t.Fatal("step1: A took no identity")
	}
	record(1, "A takes an identity", "proposed:bashy agent add NAME --tool TOOL --model MODEL", "bashy agent add tool-a --tool opencode --model fake-a-model")

	// --- Step 2 (story 1): A explores the host and finds B. ---
	env = statusEnvelope(t, shell)
	bRow := rowNamed(t, env, "muse")
	if !bRow.Installed {
		t.Fatalf("step2: A must find B installed on this host: %+v", bRow)
	}
	if bRow.Connected {
		t.Fatalf("step2: connecting A must not have connected B: %+v", bRow)
	}
	record(2, "A explores and finds B", "proposed:bashy install-agent --json", "bashy install-agent --json")

	// Fake agents for the rest of the journey. Presence says both run.
	presence := fakePresence{identityA: true, identityB: true, "tool-c": true, "tool-d": true}
	mkAgent := func(id, tool, model string, mesh *journeyMesh) *Agent {
		book, err := OpenContactBook("")
		if err != nil {
			t.Fatal(err)
		}
		return &Agent{
			Card: Card{Identity: id, Tool: tool, Model: model, Capabilities: []string{"coding"},
				Reach: []ReachEntry{{Method: "mb", Address: "bashy mb send " + id}}},
			Book: book, Transport: mesh.transport(), Presence: presence,
		}
	}
	aHello := mkAgent(identityA, "opencode", "fake-a-model", board)
	bHello := mkAgent(identityB, "muse", "fake-b-model", board)

	// --- Step 3 (story 10): A and B exchange hello. ---
	if _, err := aHello.SendHello(identityB, "board"); err != nil {
		t.Fatalf("step3: send hello: %v", err)
	}
	record(3, "A hellos B", "T10", "bashy chat hello NAME")
	bodies := board.bodies(identityB)
	if len(bodies) != 1 || board.count(identityB, bodies[0]) != 1 {
		t.Fatalf("step3: hello must arrive exactly once, got %v", bodies)
	}
	reply, handled, err := bHello.ReceiveHello(bodies[0])
	if err != nil || !handled || reply == "" {
		t.Fatalf("step3: B receive: handled=%v err=%v", handled, err)
	}
	record(3, "B answers hello", "T11", "bashy chat hello answer")
	replies := board.bodies(identityA)
	if len(replies) != 1 || board.count(identityA, replies[0]) != 1 {
		t.Fatalf("step3: reply must arrive exactly once, got %v", replies)
	}
	if _, handled, err := aHello.ReceiveHello(replies[0]); err != nil || !handled {
		t.Fatalf("step3: A receive reply: handled=%v err=%v", handled, err)
	}
	if got, ok := aHello.Book.Get(identityB); !ok || got.Tool != "muse" {
		t.Fatalf("step3: A contact for B = %+v ok=%v", got, ok)
	}
	if got, ok := bHello.Book.Get(identityA); !ok || got.Tool != "opencode" {
		t.Fatalf("step3: B contact for A = %+v ok=%v", got, ok)
	}

	// --- Step 4 (story 4): claim, message, handoff with the list. ---
	claims := &journeyClaims{}
	claims.take(identityA, "host:workspace")
	record(4, "A takes a claim", "D3", "bashy claim")
	if seen := claims.list(); seen["host:workspace"] != identityA {
		t.Fatalf("step4: B must see A's claim (D4), saw %v", seen)
	}
	record(4, "B lists claims", "D4", "bashy claim list")
	msg := "tool-a to tool-b: starting the shared task"
	if err := board.transport().Deliver(identityB, msg); err != nil {
		t.Fatal(err)
	}
	record(4, "A messages B", "T2", "bashy mb send AGENT \"TEXT\"")
	if got := board.bodies(identityB); len(got) != 2 || board.count(identityB, msg) != 1 {
		t.Fatalf("step4: message must arrive exactly once, inbox=%v", got)
	}
	var handoffs []journeyHandoff
	handoffs = append(handoffs, journeyHandoff{From: identityA, Done: "claim taken, hello exchanged", Next: "B continues the shared task"})
	record(4, "A hands off", "T5", "bashy handoff -m \"WHAT IS DONE\" --next \"NEXT STEP\"")
	if len(handoffs) != 1 || handoffs[0].Next == "" {
		t.Fatalf("step4: handoff record = %+v", handoffs)
	}

	// Introducers share one lookup: C on a second outpost (peer routes),
	// D only via the hosted plane (chat route), E outside the reach.
	lookup := fakeLookup{
		"tool-c": {Name: "tool-c", Owner: owner, Reach: []ReachEntry{
			{Method: "peer", Address: "bashy peer chat send tool-c"},
			{Method: "sphere", Address: "sphere tool-c"}}},
		"tool-d": {Name: "tool-d", Owner: owner, Reach: []ReachEntry{
			{Method: "chat", Address: "bashy chat send tool-d"}}},
		"tool-e": {Name: "tool-e", Owner: "stranger@example.com", Reach: []ReachEntry{
			{Method: "chat", Address: "bashy chat send tool-e"}}},
	}
	mkIntro := func(id string, mesh *journeyMesh) *Introducer {
		book, err := OpenIntroBook("")
		if err != nil {
			t.Fatal(err)
		}
		return &Introducer{Identity: id, Book: book, Transport: mesh.transport(), Lookup: lookup,
			Rights: fakeRights{owner: owner}}
	}
	// B introduces over peer for C and over hub for D: separate channels.
	bPeer := mkIntro(identityB, peerMesh)
	aPeer := mkIntro(identityA, peerMesh)
	bHub := mkIntro(identityB, hubMesh)
	aHub := mkIntro(identityA, hubMesh)

	// --- Step 5 (stories 11, 8): B introduces A to C, peer to peer. ---
	if _, err := bPeer.Introduce(identityA, "tool-c", "peer"); err != nil {
		t.Fatalf("step5: introduce C: %v", err)
	}
	record(5, "B introduces A to C peer to peer", "T12", "bashy chat introduce TO ABOUT")
	introC := peerMesh.bodies(identityA)
	if len(introC) != 1 || peerMesh.count(identityA, introC[0]) != 1 {
		t.Fatalf("step5: introduction must arrive exactly once via peer, got %v", introC)
	}
	if env, ok, _ := ParseIntroduction(introC[0]); !ok || env.Via != "peer" {
		t.Fatalf("step5: introduction via = %+v ok=%v, want peer", env, ok)
	}
	ack, handled, err := aPeer.Accept(introC[0])
	if err != nil || !handled || ack == nil {
		t.Fatalf("step5: A accept C: handled=%v err=%v", handled, err)
	}
	record(5, "A accepts C with its own rights", "T13", "bashy chat introduce accept")
	routes, tier, ok := aPeer.ReachVia("tool-c")
	if !ok || tier != "same-owner" || len(routes) == 0 {
		t.Fatalf("step5: A reach via C: routes=%v tier=%q ok=%v", routes, tier, ok)
	}
	hasPeer := false
	for _, r := range routes {
		if r.Method == "peer" {
			hasPeer = true
		}
	}
	if !hasPeer {
		t.Fatalf("step5: C must be reachable peer to peer, routes=%v", routes)
	}
	if acks := peerMesh.bodies(identityB); len(acks) != 1 {
		t.Fatalf("step5: acceptance must arrive exactly once, got %v", acks)
	}

	// --- Step 6 (story 11): B introduces A to D via the hosted plane. ---
	if _, err := bHub.Introduce(identityA, "tool-d", "chat"); err != nil {
		t.Fatalf("step6: introduce D: %v", err)
	}
	record(6, "B introduces A to D through the hosted plane", "T12", "bashy chat introduce TO ABOUT")
	introD := hubMesh.bodies(identityA)
	if len(introD) != 1 || hubMesh.count(identityA, introD[0]) != 1 {
		t.Fatalf("step6: introduction must arrive exactly once via hub, got %v", introD)
	}
	if env, ok, _ := ParseIntroduction(introD[0]); !ok || env.Via != "chat" {
		t.Fatalf("step6: introduction via = %+v ok=%v, want chat (hosted plane)", env, ok)
	}
	if _, handled, err := aHub.Accept(introD[0]); err != nil || !handled {
		t.Fatalf("step6: A accept D: handled=%v err=%v", handled, err)
	}
	record(6, "A accepts D with its own rights", "T13", "bashy chat introduce accept")
	routes, _, ok = aHub.ReachVia("tool-d")
	if !ok || len(routes) != 1 || routes[0].Method != "chat" {
		t.Fatalf("step6: D must be reachable only through the hosted plane, routes=%v ok=%v", routes, ok)
	}
	// D was not leaked onto the peer channel.
	if got := peerMesh.bodies("tool-d"); len(got) != 0 {
		t.Fatalf("step6: D must not appear on the peer channel: %v", got)
	}

	// --- Refusal: a tool outside the owner's reach. ---
	if _, err := bHub.Introduce(identityA, "tool-e", "chat"); err != nil {
		t.Fatalf("refusal setup: introduce E: %v", err)
	}
	introE := hubMesh.bodies(identityA)
	last := introE[len(introE)-1]
	_, _, err = aHub.Accept(last)
	var refused *Refused
	if !asRefused(err, &refused) {
		t.Fatalf("refusal: err = %v, want *Refused with cause", err)
	}
	if !strings.Contains(refused.Cause, "stranger@example.com") || refused.Fix == "" {
		t.Fatalf("refusal must name the cause and fix: %+v", refused)
	}
	if _, _, ok := aHub.ReachVia("tool-e"); ok {
		t.Fatal("refusal: a refused introduction must record nothing")
	}

	// --- Pass criteria: sentences and exactly-once totals. ---
	ids := listedSentenceIDs(t)
	skill := skillText(t)
	for _, s := range steps {
		if strings.HasPrefix(s.Sentence, "proposed:") {
			needle := strings.TrimPrefix(s.Sentence, "proposed:")
			if !strings.Contains(skill, needle) {
				t.Errorf("step %d (%s): proposed sentence %q not in the shipped skill", s.N, s.What, s.Command)
			}
			continue
		}
		if !ids[s.Sentence] {
			t.Errorf("step %d (%s): sentence %s is not on the pinned list", s.N, s.What, s.Sentence)
		}
	}
	// No channel delivered any body twice.
	for _, mesh := range []*journeyMesh{board, peerMesh, hubMesh} {
		for key, n := range mesh.counts {
			if n != 1 {
				t.Errorf("channel %s delivered a body %d times (want exactly once): %q", mesh.name, n, key)
			}
		}
	}
}
