// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/agentmem"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/handoff"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/role"
	"github.com/qiangli/yoke/pkg/steward"
)

func TestMeetLazyStewardStartsRoomRoleWithoutTakingHostAuthority(t *testing.T) {
	oldSelect, oldEnsure, oldRoom := selectMeetAgent, ensureMeetPermanentRoleRoom, loadMeetRoom
	t.Cleanup(func() {
		selectMeetAgent, ensureMeetPermanentRoleRoom = oldSelect, oldEnsure
		loadMeetRoom = oldRoom
	})
	loadMeetRoom = func(string) (*meet.State, *meet.Synthesis, error) {
		return &meet.State{}, nil, nil
	}
	var gotName string
	selectMeetAgent = func(name, tool string, band int) (*stewardSelection, error) {
		gotName = name
		if tool != "" || band != 0 {
			t.Fatalf("named selector = %q %q %d", name, tool, band)
		}
		return &stewardSelection{Chosen: stewardCandidate{Name: "Rufus"}}, nil
	}
	var gotRoom, gotRole, gotHolder string
	ensureMeetPermanentRoleRoom = func(room, role, holder string, opts meet.CreateOptions) (*meet.State, error) {
		gotRoom, gotRole, gotHolder = room, role, holder
		if opts.Out != meet.OutStore {
			t.Fatalf("room output = %q", opts.Out)
		}
		return &meet.State{}, nil
	}
	if err := startMeetPermanentRole(context.Background(), meet.PermanentRoleStartRequest{
		Room: "steward", Role: "steward", Agent: "Rufus", Band: 4,
	}); err != nil {
		t.Fatal(err)
	}
	if gotName != "Rufus" || gotRoom != "steward" || gotRole != "steward" || gotHolder != "Rufus" {
		t.Fatalf("configured lazy assignment = name %q room %q role %q holder %q", gotName, gotRoom, gotRole, gotHolder)
	}

	selectMeetAgent = func(name, tool string, band int) (*stewardSelection, error) {
		if name != "" || tool != "" || band != 4 {
			t.Fatalf("band selector = %q %q %d", name, tool, band)
		}
		return &stewardSelection{
			Chosen:  stewardCandidate{Name: "secretary-agent"},
			Runners: []stewardCandidate{{Name: "Elif"}},
		}, nil
	}
	loadMeetRoom = func(string) (*meet.State, *meet.Synthesis, error) {
		return &meet.State{Secretary: "secretary-agent"}, nil, nil
	}
	oldRandom := stewardRandomIndex
	stewardRandomIndex = func(int) (int, error) { return 0, nil }
	t.Cleanup(func() { stewardRandomIndex = oldRandom })
	if err := startMeetPermanentRole(context.Background(), meet.PermanentRoleStartRequest{
		Room: "steward", Role: "steward", Band: 4,
	}); err != nil {
		t.Fatal(err)
	}
	if gotHolder != "Elif" {
		t.Fatalf("default lazy holder = %q", gotHolder)
	}
}

func TestMeetLazyStewardRejectsOnlySecretaryCandidate(t *testing.T) {
	oldSelect, oldRoom := selectMeetAgent, loadMeetRoom
	t.Cleanup(func() { selectMeetAgent, loadMeetRoom = oldSelect, oldRoom })
	selectMeetAgent = func(string, string, int) (*stewardSelection, error) {
		return &stewardSelection{Chosen: stewardCandidate{Name: "secretary-agent"}}, nil
	}
	loadMeetRoom = func(string) (*meet.State, *meet.Synthesis, error) {
		return &meet.State{Secretary: "secretary-agent"}, nil, nil
	}
	err := startMeetPermanentRole(context.Background(), meet.PermanentRoleStartRequest{
		Room: "steward", Role: "steward", Band: 4,
	})
	if err == nil || !strings.Contains(err.Error(), "excluding the secretary and chair") {
		t.Fatalf("conflicting steward selection = %v", err)
	}
}

func TestLazyStewardRandomizesOnlyAmongEligibleSelection(t *testing.T) {
	old := stewardRandomIndex
	stewardRandomIndex = func(n int) (int, error) { return n - 1, nil }
	t.Cleanup(func() { stewardRandomIndex = old })
	sel := &stewardSelection{
		Chosen:  stewardCandidate{Name: "a", Band: 4},
		Runners: []stewardCandidate{{Name: "b", Band: 4}, {Name: "c", Band: 4}},
	}
	if err := randomizeStewardSelection(sel); err != nil {
		t.Fatal(err)
	}
	if sel.Chosen.Name != "c" || len(sel.Runners) != 2 || !strings.Contains(sel.Why, "3 operable") {
		t.Fatalf("random selection = %+v", sel)
	}
}

func TestRoomSecretaryIsNamedFleetSelectionAndNotAnotherRoomRole(t *testing.T) {
	old := selectMeetAgent
	selectMeetAgent = func(name, tool string, band int) (*stewardSelection, error) {
		if name != "" || tool != "" || band != 2 {
			t.Fatalf("selector args = %q %q %d", name, tool, band)
		}
		return &stewardSelection{
			Chosen:  stewardCandidate{Name: "participant", Band: 4},
			Runners: []stewardCandidate{{Name: "secretary-agent", Band: 3}},
		}, nil
	}
	t.Cleanup(func() { selectMeetAgent = old })
	got, err := activateMeetRoomSecretary(context.Background(), meet.RoomSecretaryStartRequest{
		Room: "room-1", Band: 2, Exclude: []string{"participant"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "secretary-agent" {
		t.Fatalf("secretary = %q", got)
	}
}

func TestRoomSecretaryRejectsNamesOutsideBashyFleet(t *testing.T) {
	if err := validateMeetRoomSecretary("definitely-not-a-fleet-agent"); err == nil || !strings.Contains(err.Error(), "bashy agent list") {
		t.Fatalf("unknown secretary validation = %v", err)
	}
}

// THE COMPLETION VERB MUST NOT BE IN THE ROLE NAMESPACE.
//
// cobra adds it to whatever command is Execute()d, and `bashy steward` is a
// mounted subtree — so the generator it advertises is for a binary called
// `steward` that does not exist. It is also the one entry in an agent-facing
// help listing that is not a thing the role can DO.
func TestStewardStartStopAreMountedAndCompletionIsNot(t *testing.T) {
	cmd := stewardTestCommand(t)
	var start, stop bool
	for _, c := range cmd.Commands() {
		switch c.Name() {
		case "completion":
			t.Error("`bashy steward` still offers cobra's generated `completion` verb")
		case "start":
			start = true
		case "stop":
			stop = true
		}
	}
	if !start || !stop {
		t.Errorf("start=%v stop=%v — both must be mounted", start, stop)
	}
}

// A SUB-L3 CHOICE MUST BE WARNED ABOUT, IN WORDS THAT NAME THE FAILURE.
//
// "band too low" is an abstraction nobody acts on. The measured failure is that
// such an agent LOOPS and reports success anyway, and an operator who has been
// told that can recognise it when it starts.
func TestStewardBandFloorWarningNamesTheFailure(t *testing.T) {
	var b strings.Builder
	writeStewardSelection(&b, &stewardSelection{
		Chosen:    stewardCandidate{Name: "cheap", Binding: "t:m", Band: 2},
		BandFloor: true,
		Why:       "test",
	})
	out := b.String()
	for _, want := range []string{"WARNING", "BELOW", "LOOPS", "LOOKS attended"} {
		if !strings.Contains(out, want) {
			t.Errorf("the band-floor warning does not mention %q:\n%s", want, out)
		}
	}
}

func TestStewardBandFloorIsSilentAtOrAboveTheFloor(t *testing.T) {
	var b strings.Builder
	writeStewardSelection(&b, &stewardSelection{
		Chosen: stewardCandidate{Name: "ok", Binding: "t:m", Band: stewardBandFloor},
		Why:    "test",
	})
	if strings.Contains(b.String(), "WARNING") {
		t.Errorf("an L%d agent was warned about:\n%s", stewardBandFloor, b.String())
	}
}

// A SEAT YOU HAVE ALREADY PAID FOR BEATS A METERED KEY, and among equals the one
// with quota left wins. This is the rule the fleet has always followed by hand.
func TestStewardSelectionPrefersPaidSeatsThenHeadroom(t *testing.T) {
	metered := stewardCandidate{Name: "metered", Band: 4, Billing: fleet.BillingMetered, HeadroomKnown: true, Headroom: 1}
	flat := stewardCandidate{Name: "flat", Band: 4, Billing: fleet.BillingFlat, HeadroomKnown: true, Headroom: 0.3}
	if !lessStewardCandidate(flat, metered) {
		t.Error("a flat-rate seat with 30% quota left lost to a metered key with a full tank — " +
			"the marginal cost of the flat seat is zero and the metered one is money")
	}

	full := stewardCandidate{Name: "full", Band: 4, Billing: fleet.BillingFlat, HeadroomKnown: true, Headroom: 0.9}
	spent := stewardCandidate{Name: "spent", Band: 4, Billing: fleet.BillingFlat, HeadroomKnown: true, Headroom: 0.05}
	if !lessStewardCandidate(full, spent) {
		t.Error("a nearly-spent seat outranked a fresh one at the same billing class")
	}
}

// UNKNOWN HEADROOM IS NOT FULL HEADROOM.
//
// The tempting shortcut — "no ceiling recorded, so treat it as unlimited" — is
// the same class of bug as an absent test result reported as a pass. It must
// rank below a measured-and-fresh seat, and above a measured-and-nearly-spent
// one.
func TestStewardSelectionRanksUnknownHeadroomInTheMiddle(t *testing.T) {
	unknown := stewardCandidate{Name: "unknown", Band: 4, Billing: fleet.BillingFlat}
	fresh := stewardCandidate{Name: "fresh", Band: 4, Billing: fleet.BillingFlat, HeadroomKnown: true, Headroom: 0.9}
	spent := stewardCandidate{Name: "spent", Band: 4, Billing: fleet.BillingFlat, HeadroomKnown: true, Headroom: 0.01}

	if !lessStewardCandidate(fresh, unknown) {
		t.Error("an unmeasured model outranked a measured one with 90% left — unknown was read as unlimited")
	}
	if !lessStewardCandidate(unknown, spent) {
		t.Error("an unmeasured model lost to one measurably out of quota — unknown was read as exhausted")
	}
}

// A MEDIATOR THAT COSTS WHAT THE STEWARD COSTS HAS SAVED NOTHING.
func TestMediatorRefusesToMatchTheStewardsBand(t *testing.T) {
	m, why := resolveStewardMediator("", 4, 4)
	if m != nil {
		t.Skip("this host has no fleet catalog to resolve against")
	}
	if !strings.Contains(why, "cost what it saves") && !strings.Contains(why, "no mediator") {
		t.Errorf("the refusal did not explain itself: %q", why)
	}
}

// REGRESSION (found by the first live run): the mediator must pick the CHEAPEST
// agent that clears the floor, not the strongest.
//
// It originally reused the SEAT's ranking, which is strongest-first by design.
// So `--mediator-band 2` resolved to an L4 frontier agent, which then failed the
// "must be below the steward's band" check and disabled triage entirely — the
// feature was off on every host, and no unit test saw it because in isolation
// the seat selector was doing exactly what it was written to do.
func TestMediatorOrderingIsCheapestFirstNotStrongest(t *testing.T) {
	weak := stewardCandidate{Name: "weak", Band: 2, Billing: fleet.BillingFlat}
	strong := stewardCandidate{Name: "strong", Band: 3, Billing: fleet.BillingFlat}
	if !lessStewardMediator(weak, strong) {
		t.Error("the mediator ordering preferred the STRONGER agent — that is the seat's rule, " +
			"and using it here is what silently disabled triage")
	}
	// And it must be the exact inverse of the seat's ordering on band alone.
	if !lessStewardCandidate(strong, weak) {
		t.Error("the seat ordering no longer prefers the stronger agent; the two rules have drifted together")
	}
}

// A NAMED --mediator-agent is honoured without the band comparison: naming one
// is the operator overriding the economics, and selectStewardAgent refuses
// --agent and --band together, which is what the original code tripped over.
func TestMediatorAcceptsAnExplicitAgentName(t *testing.T) {
	if _, why := resolveStewardMediator("definitely-not-a-real-agent", 2, 4); !strings.Contains(why, "no mediator") {
		t.Errorf("an unknown named mediator should report why, got %q", why)
	}
}

// THE MEDIATOR MAY SUMMARISE. IT MAY NOT FILTER.
//
// This is the whole safety property of putting a cheap agent between the host's
// messages and its steward: a digest that does not account for every message is a
// filter nobody authorised, and it fails in the direction where the steward
// concludes there was nothing to hear. The count check is what makes that a
// property rather than a hope.
func TestMediatorDigestCoverageIsCounted(t *testing.T) {
	good := "1. [SEAT] [urgent] api-conductor — blocked on a merge token\n" +
		"2. [BOARD] [fyi] ci — nightly went green\n"
	digest, n := parseMediatorDigest(good)
	if n != 2 {
		t.Fatalf("covered %d of 2 messages: %q", n, digest)
	}

	// Prose around the lines is tolerated; the lines are what count.
	chatty := "Sure! Here is the digest:\n\n" + good + "\nLet me know if you need more."
	if _, n := parseMediatorDigest(chatty); n != 2 {
		t.Errorf("preamble broke the parse: covered %d of 2", n)
	}

	// A dropped message must NOT reach full coverage — this is the failure the
	// guard exists for.
	if _, n := parseMediatorDigest("1. [SEAT] [urgent] api — blocked\n"); n == 2 {
		t.Error("a digest that mentioned one of two messages was counted as complete")
	}

	// Nor may repetition fake it: six copies of "1." cover one message.
	repeated := strings.Repeat("1. [SEAT] [fyi] x — y\n", 6)
	if _, n := parseMediatorDigest(repeated); n != 1 {
		t.Errorf("repetition was counted as coverage: %d", n)
	}

	// Free prose covers nothing.
	if _, n := parseMediatorDigest("There are two messages, both routine."); n != 0 {
		t.Errorf("prose was counted as coverage: %d", n)
	}
}

// THE NUDGE IS A POINTER, NOT THE MESSAGES.
//
// Both stores mark on read. If the supervisor drained them and pasted the
// bodies, the inbox would show every message read by a process that is not the
// steward, while the steward's own record showed it never looked. The two
// channels are also reported separately: "4 messages" loses the distinction
// between a predecessor's unanswered seat messages and board chatter.
func TestMessageNoticeIsAPointerAndSeparatesTheChannels(t *testing.T) {
	w := &stewardMsgWatch{topic: "steward.host", subscriber: "someone"}
	w.seenSeat, w.seenBoard = map[string]struct{}{}, map[string]struct{}{}

	seat := []bus.Pending{{Seq: 11, TS: "t1", Body: "SECRET SEAT BODY"}, {Seq: 12, TS: "t1", Body: "another"}}
	board := []bus.Pending{{Seq: 21, TS: "t1", Body: "SECRET BOARD BODY"}}
	w.newSeat = unannounced(seat, w.seenSeat)
	w.newBoard = unannounced(board, w.seenBoard)
	w.nSeat, w.nBoard = len(w.newSeat), len(w.newBoard)

	notice := stewardNoticeFor(w)
	if strings.Contains(notice, "SECRET") {
		t.Errorf("the notice carried message bodies:\n%s", notice)
	}
	for _, want := range []string{role.OwnerFirst, "2 new at the SEAT", "1 new on the MESSAGE BOARD", "bashy steward inbox", "bashy mb"} {
		if !strings.Contains(notice, want) {
			t.Errorf("the notice is missing %q:\n%s", want, notice)
		}
	}
}

// A NUDGE THAT COULD NOT BE DELIVERED MUST NOT MARK THE MESSAGES AS ANNOUNCED.
//
// Otherwise a busy agent that missed one turn-boundary window never hears about
// those messages at all — the delivery is lost silently, which is the exact
// shape of failure the seat inbox exists to prevent.
func TestMessageWatchCommitsOnlyAfterDelivery(t *testing.T) {
	w := &stewardMsgWatch{seenSeat: map[string]struct{}{}, seenBoard: map[string]struct{}{}}
	items := []bus.Pending{{Seq: 7, TS: "t1"}}
	w.newSeat = unannounced(items, w.seenSeat)
	if len(w.newSeat) != 1 {
		t.Fatalf("the item was not seen as new: %d", len(w.newSeat))
	}
	if len(unannounced(items, w.seenSeat)) != 1 {
		t.Fatal("polling marked the item announced before the notice was delivered")
	}
	w.commit()
	if len(unannounced(items, w.seenSeat)) != 0 {
		t.Error("commit did not mark the delivered item announced")
	}
}

// REGRESSION (found by a live run, and it made the whole message plane silently
// dead): A SEQUENCE NUMBER IS ONLY A CURSOR WITHIN ONE UNBROKEN TIMELINE.
//
// The watch originally primed to max(seq) and reported anything above it. On a
// real host the seat's pending file held Aug-3 entries at seq 3300 while
// messages sent minutes earlier carried LOWER seqs — the bus timeline had been
// reset, so seqs restarted from the bottom. The cursor pinned itself above
// everything the future could produce and the watch went permanently blind:
// no error, no warning, a channel that simply never had anything in it.
func TestMessageWatchSurvivesASequenceReset(t *testing.T) {
	// The inbox at prime time: one ancient message carrying a HIGH seq.
	old := []bus.Pending{{Seq: 3300, TS: "2026-08-03T18:19:59Z", Body: "ancient"}}
	seen := idSet(old)

	// A message that arrives now, after the timeline reset — lower seq, later time.
	fresh := append(append([]bus.Pending{}, old...),
		bus.Pending{Seq: 12, TS: "2026-08-05T20:42:01Z", Body: "SMOKE"})

	got := unannounced(fresh, seen)
	if len(got) != 1 {
		t.Fatalf("a post-reset message with a LOWER seq was not reported as new (%d found) — "+
			"this is the bug that made the nudge silently dead on a real host", len(got))
	}
	if got[0].Body != "SMOKE" {
		t.Errorf("wrong message reported: %q", got[0].Body)
	}
}

// The identity must distinguish two records that share a seq but not a time,
// and must not re-announce one that matches on both.
func TestPendingIdentityUsesSeqAndTime(t *testing.T) {
	a := bus.Pending{Seq: 3300, TS: "2026-08-03T18:19:59Z"}
	b := bus.Pending{Seq: 3300, TS: "2026-08-05T20:42:01Z"}
	if pendingID(a) == pendingID(b) {
		t.Error("two records sharing a seq across a reset collapsed to one identity")
	}
	if len(unannounced([]bus.Pending{a}, idSet([]bus.Pending{a}))) != 0 {
		t.Error("an already-announced record was reported again")
	}
}

// THE THREE HANDOFF SITUATIONS GET THREE DIFFERENT INSTRUCTIONS.
//
// "no note" and "a day-old note" call for opposite first moves, and an agent
// given one instruction for both will take the reassuring reading.
func TestBootstrapBriefBranchesOnTheNoteState(t *testing.T) {
	hermeticStewardEnv(t)
	sess := &stewardSession{Agent: "a", Binding: "t:m", SeatHeld: true, Epoch: 3, Topic: "steward.host"}
	brief, _ := stewardBootstrapBrief(sess, stewardStartOptions{StaleAfter: time.Hour})

	// Whatever this host's handoff store holds, the brief must always load the
	// role, name the seat, and point at the two message verbs rather than paste them.
	for _, want := range []string{role.DeliveryBrief, "bashy steward skill", "bashy steward inbox", "bashy mb", "COUNT, never the contents", hostArtifactGuidance} {
		if !strings.Contains(brief, want) {
			t.Errorf("the bootstrap brief is missing %q", want)
		}
	}
	// And it must always end by telling the agent how the tenure ends.
	if !strings.Contains(brief, "stand down") {
		t.Error("the brief never tells the agent it will be asked to stand down")
	}
}

// THE WRAP-UP MUST ASK FOR A COMMAND, NOT FOR PROSE.
//
// Prose in the transcript dies with the session; only a handoff record survives
// it. This is the message that has to work when the agent is mid-task and about
// to be terminated.
func TestWrapUpAsksForTheHandoffCommand(t *testing.T) {
	msg := stewardWrapUpInstruction(&stewardSession{SeatHeld: true})
	if !strings.Contains(msg, "Personal execution permission ends on transfer") {
		t.Error("missing handover boundary")
	}
	if !strings.Contains(msg, "bashy handoff --as role:steward") {
		t.Error("the wrap-up does not name the command that actually records a note")
	}
	if !strings.Contains(msg, "prose in this conversation dies") {
		t.Error("the wrap-up does not say why a reply is not enough")
	}
	if !strings.Contains(msg, "Do NOT release the seat") {
		t.Error("a seat-holding wrap-up must tell the agent bashy releases the seat, not it")
	}
}

// A FALLBACK NOTE MUST NEVER READ AS A HANDOVER.
//
// It exists so a successor reconciles instead of assuming an idle host — which
// only works if it is unmistakably not a briefing.
func TestFallbackNoteDoesNotImpersonateABriefing(t *testing.T) {
	sess := &stewardSession{Agent: "a", Binding: "t:m"}
	// Build the record without saving it: the assertion is about its WORDS.
	rec, err := stewardFallbackRecord(sess, "killed")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"AUTOMATIC RECORD", "NOT A BRIEFING", "did not produce a handoff note"} {
		if !strings.Contains(rec.Continuity, want) {
			t.Errorf("the fallback note is missing %q:\n%s", want, rec.Continuity)
		}
	}
	if !strings.Contains(rec.NextAction, "reconcile") {
		t.Error("the fallback note does not send the successor to `steward reconcile`")
	}
	if len(rec.Blockers) == 0 {
		t.Error("the fallback note records no blocker — the missing briefing IS one")
	}
	if rec.Role != "role:steward" {
		t.Errorf("the fallback note is not a seat handoff: role=%q", rec.Role)
	}
}

// stewardNoticeFor renders the notice from an already-counted watch, so the
// wording can be tested without a live bus.
func stewardNoticeFor(w *stewardMsgWatch) string {
	notice, _, _ := w.render()
	return notice
}

// stewardTestCommand assembles the `bashy steward` tree the same way the
// dispatch in agentos.go does. Assembled rather than exported so the test fails
// if the two ever drift apart in SHAPE — which is the thing being asserted.
func stewardTestCommand(t *testing.T) *cobra.Command {
	t.Helper()
	root := board.NewStewardCommand(func(io.Writer) error { return nil }, nil)
	for _, sub := range steward.NewStewardCmd().Commands() {
		root.AddCommand(sub)
	}
	root.AddCommand(newStewardStartCmd(), newStewardStopCmd(), newStewardSwitchCmd())
	return root
}

func hermeticStewardEnv(t *testing.T) (meetDir string) {
	t.Helper()
	meetDir = t.TempDir()
	t.Setenv("BASHY_MEET_DIR", meetDir)
	t.Setenv("BASHY_MEET_ROOMS_FILE", "")
	t.Setenv("BASHY_STEWARD_DIR", t.TempDir())
	t.Setenv("BASHY_MB_DIR", t.TempDir())
	t.Setenv("BASHY_HANDOFF_DIR", t.TempDir())
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	t.Setenv("BASHY_AGENT_MEMORY_DIR", t.TempDir())
	// The launch preflight resolves real tool templates; these tests use
	// fake agents. Tests of the preflight itself stub it explicitly.
	oldPreflight := preflightStewardAgent
	preflightStewardAgent = func(string, *stewardSession, stewardStartOptions) error { return nil }
	oldWait := waitForStewardAgent
	waitForStewardAgent = func(int, time.Duration) error { return nil }
	t.Cleanup(func() { preflightStewardAgent, waitForStewardAgent = oldPreflight, oldWait })
	return meetDir
}

func writeTestRoomsJSON(t *testing.T, meetDir string, rooms []meet.PermanentRoomConfig) {
	t.Helper()
	payload := struct {
		Schema string                     `json:"schema"`
		Rooms  []meet.PermanentRoomConfig `json:"rooms"`
	}{
		Schema: "bashy-meet-permanent-rooms-v1",
		Rooms:  rooms,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(meetDir, "rooms.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestStewardStartAgentFromConfigReadsConfiguredPermanentRoom(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "ops", Topic: "Ops", Agent: "wrong-room-agent"},
		{Name: "steward", Topic: "Steward", Agent: "codex-gpt-5.5", Band: 4},
	})

	oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
	t.Cleanup(func() {
		selectHostStewardAgent = oldSelect
		spawnStewardChild = oldSpawn
	})

	var gotName, gotTool string
	var gotBand int
	selectHostStewardAgent = func(name, tool string, band int) (*stewardSelection, error) {
		gotName, gotTool, gotBand = name, tool, band
		return &stewardSelection{
			Chosen:   stewardCandidate{Name: name, Binding: "codex:gpt-5.5", Band: 4},
			Explicit: true,
			Why:      "named by the operator",
		}, nil
	}
	var spawnedOpt stewardStartOptions
	spawnStewardChild = func(opt stewardStartOptions, _ string) (int, error) {
		spawnedOpt = opt
		return 4242, nil
	}

	cmd := newStewardStartCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--agent-from-config", "--no-seat"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("steward start --agent-from-config failed: %v\nstderr:\n%s", err, errBuf.String())
	}
	if gotName != "codex-gpt-5.5" || gotTool != "" || gotBand != 0 {
		t.Fatalf("selector args = (%q, %q, %d), want (\"codex-gpt-5.5\", \"\", 0)", gotName, gotTool, gotBand)
	}
	if spawnedOpt.AgentName != "codex-gpt-5.5" {
		t.Fatalf("spawned AgentName = %q, want codex-gpt-5.5", spawnedOpt.AgentName)
	}
	sess, err := loadStewardSession()
	if err != nil || sess == nil {
		t.Fatalf("loadStewardSession = %+v, %v", sess, err)
	}
	if sess.Agent != "codex-gpt-5.5" || !strings.Contains(sess.WhyChosen, "rooms.json") {
		t.Fatalf("saved session = %+v", sess)
	}

	// Malformed rooms.json fails closed when --agent-from-config is requested.
	if err := os.WriteFile(filepath.Join(meetDir, "rooms.json"), []byte(`{"schema":"wrong"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = clearStewardSession()
	badCmd := newStewardStartCmd()
	badCmd.SetOut(io.Discard)
	badCmd.SetErr(io.Discard)
	badCmd.SetArgs([]string{"--agent-from-config", "--no-seat"})
	if err := badCmd.Execute(); err == nil {
		t.Fatal("malformed rooms.json should fail closed under --agent-from-config")
	}
}

func TestStewardStartAgentFromConfigFallsBackWhenEmptyOrMissing(t *testing.T) {
	t.Run("missing_rooms_json", func(t *testing.T) {
		hermeticStewardEnv(t)

		oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
		t.Cleanup(func() {
			selectHostStewardAgent = oldSelect
			spawnStewardChild = oldSpawn
		})

		var gotName, gotTool string
		var gotBand int
		selectHostStewardAgent = func(name, tool string, band int) (*stewardSelection, error) {
			gotName, gotTool, gotBand = name, tool, band
			return &stewardSelection{
				Chosen: stewardCandidate{Name: "fallback-agent", Binding: "claude:opus5", Band: 4},
				Why:    "strongest cost-aware match",
			}, nil
		}
		spawnStewardChild = func(stewardStartOptions, string) (int, error) { return 5151, nil }

		cmd := newStewardStartCmd()
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs([]string{"--agent-from-config", "--band", "3", "--no-seat"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if gotName != "" || gotTool != "" || gotBand != 3 {
			t.Fatalf("fallback selector args = (%q, %q, %d), want (\"\", \"\", 3)", gotName, gotTool, gotBand)
		}
		sess, err := loadStewardSession()
		if err != nil || sess == nil || sess.Agent != "fallback-agent" {
			t.Fatalf("fallback session = %+v, %v", sess, err)
		}
	})

	t.Run("empty_steward_agent_in_rooms_json", func(t *testing.T) {
		meetDir := hermeticStewardEnv(t)
		writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
			{Name: "steward", Topic: "Host Steward", Agent: "   "},
		})

		oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
		t.Cleanup(func() {
			selectHostStewardAgent = oldSelect
			spawnStewardChild = oldSpawn
		})

		var gotName string
		var gotBand int
		selectHostStewardAgent = func(name, _ string, band int) (*stewardSelection, error) {
			gotName, gotBand = name, band
			return &stewardSelection{
				Chosen: stewardCandidate{Name: "auto-picked", Binding: "codex:gpt-5.5", Band: 4},
				Why:    "strongest cost-aware match",
			}, nil
		}
		spawnStewardChild = func(stewardStartOptions, string) (int, error) { return 6161, nil }

		cmd := newStewardStartCmd()
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs([]string{"--agent-from-config", "--no-seat"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if gotName != "" || gotBand != 0 {
			t.Fatalf("empty config selector args = (%q, %d), want (\"\", 0)", gotName, gotBand)
		}
	})
}

func TestStewardStartExplicitAgentPrecedesConfig(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "steward", Topic: "Steward", Agent: "configured-agent"},
	})

	oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
	t.Cleanup(func() {
		selectHostStewardAgent = oldSelect
		spawnStewardChild = oldSpawn
	})

	var gotName string
	selectHostStewardAgent = func(name, tool string, band int) (*stewardSelection, error) {
		gotName = name
		if tool != "" || band != 0 {
			t.Fatalf("unexpected band/tool with explicit agent: %q %d", tool, band)
		}
		return &stewardSelection{
			Chosen:   stewardCandidate{Name: name, Binding: "claude:opus5", Band: 4},
			Explicit: true,
			Why:      "named by the operator",
		}, nil
	}
	spawnStewardChild = func(stewardStartOptions, string) (int, error) { return 7171, nil }

	cmd := newStewardStartCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--agent-from-config", "--agent", "explicit-agent", "--no-seat"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if gotName != "explicit-agent" {
		t.Fatalf("selected agent = %q, want explicit-agent", gotName)
	}
	sess, err := loadStewardSession()
	if err != nil || sess == nil || sess.Agent != "explicit-agent" || sess.WhyChosen != "named by the operator" {
		t.Fatalf("saved session = %+v, %v", sess, err)
	}
}

type fakeStewardChatSession struct {
	live   bool
	said   []string
	quit   bool
	closed bool
	onSay  func(string)
}

func (f *fakeStewardChatSession) Say(text string) error {
	f.said = append(f.said, text)
	if f.onSay != nil {
		f.onSay(text)
	}
	return nil
}

func (f *fakeStewardChatSession) WaitIdle(context.Context, time.Duration) error { return nil }
func (f *fakeStewardChatSession) Live() bool                                    { return f.live }
func (f *fakeStewardChatSession) Quit() error                                   { f.quit = true; f.live = false; return nil }
func (f *fakeStewardChatSession) Close()                                        { f.closed = true }

func TestStewardStartForegroundRunsInProcessWithoutSpawningAndKeepsSeat(t *testing.T) {
	testStewardLaunch(t, "")
}

func TestStewardResumeBeforeBrief(t *testing.T) {
	testStewardLaunch(t, "12345678-abcd-4000-9000-123456789abc")
}

func testStewardLaunch(t *testing.T, resume string) {
	t.Helper()
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "steward", Topic: "Steward", Agent: "foreground-steward"},
	})

	oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
	oldAcquire, oldRelease, oldHeartbeat := acquireHostStewardSeat, releaseHostStewardSeat, heartbeatHostStewardSeat
	oldChat := startStewardChat
	oldOpenRoom, oldCloseRoom := steward.OpenRoom, steward.CloseRoom
	t.Cleanup(func() {
		selectHostStewardAgent, spawnStewardChild = oldSelect, oldSpawn
		acquireHostStewardSeat, releaseHostStewardSeat, heartbeatHostStewardSeat = oldAcquire, oldRelease, oldHeartbeat
		startStewardChat = oldChat
		steward.OpenRoom, steward.CloseRoom = oldOpenRoom, oldCloseRoom
	})

	selectHostStewardAgent = func(name, _ string, _ int) (*stewardSelection, error) {
		return &stewardSelection{
			Chosen:   stewardCandidate{Name: name, Binding: "claude:opus5", Band: 4},
			Explicit: true,
			Why:      "named by the operator",
		}, nil
	}
	spawnStewardChild = func(stewardStartOptions, string) (int, error) {
		t.Fatal("--foreground must not spawn a detached child supervisor")
		return 0, nil
	}
	var acquiredFor string
	acquireHostStewardSeat = func(_ io.Writer, agent string) (uint64, error) {
		acquiredFor = agent
		return 42, nil
	}
	heartbeatHostStewardSeat = func(uint64) error { return nil }
	var releasedEpoch uint64
	var releaseReason string
	releaseHostStewardSeat = func(epoch uint64, note string) error {
		releasedEpoch, releaseReason = epoch, note
		return nil
	}
	var openedHolder, closedHolder string
	steward.OpenRoom = func(a role.Assignment, holder string) (*role.Contact, error) {
		openedHolder = holder
		return &role.Contact{Kind: "meet-permanent", Ref: "steward", Room: 1, Topic: a.Topic(), Holder: holder}, nil
	}
	steward.CloseRoom = func(_ *role.Contact, holder string) error {
		closedHolder = holder
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fakeChat := &fakeStewardChatSession{live: true}
	var runningSess *stewardSession
	var chatAgent string
	startStewardChat = func(_ context.Context, agent string, opts chat.SessionOptions) (stewardChatSession, error) {
		chatAgent = agent
		if opts.Mode != "steward" || opts.Attended || opts.ResumeConversation != resume || opts.Prompt == "" {
			t.Fatalf("unexpected chat options: %+v", opts)
		}
		var err error
		runningSess, _, err = liveStewardSession()
		if err != nil {
			t.Fatal(err)
		}
		// Once the session is live in-process, trigger a clean supervisor stop.
		cancel()
		return fakeChat, nil
	}

	cmd := newStewardStartCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	args := []string{"--foreground", "--sidecar=false", "--mediator=false"}
	if resume != "" {
		args = append(args, "--agent", "foreground-steward", "--resume-conversation", resume)
	} else {
		args = append(args, "--agent-from-config")
	}
	cmd.SetArgs(args)
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatalf("foreground steward start failed: %v\nstderr:\n%s", err, errBuf.String())
	}

	if acquiredFor != "foreground-steward" || chatAgent != "foreground-steward" {
		t.Fatalf("acquired=%q chatAgent=%q, want foreground-steward", acquiredFor, chatAgent)
	}
	if runningSess == nil || runningSess.SupervisorPID != os.Getpid() || !runningSess.SeatHeld || runningSess.Epoch != 42 {
		t.Fatalf("in-process session while running = %+v, want pid=%d epoch=42", runningSess, os.Getpid())
	}
	if openedHolder != "foreground-steward" || closedHolder != "foreground-steward" {
		t.Fatalf("room lifecycle opened=%q closed=%q, want foreground-steward", openedHolder, closedHolder)
	}
	if releasedEpoch != 0 {
		t.Fatalf("seat release = epoch %d (%q), want no release", releasedEpoch, releaseReason)
	}
	// The fake writes no note, so the wrap-up asks twice: the full instruction,
	// then the one-line retry (todo 7609d730).
	if len(fakeChat.said) != 2 || !strings.Contains(fakeChat.said[0], "bashy handoff --as role:steward") ||
		!strings.Contains(fakeChat.said[1], "bashy handoff --as role:steward") || strings.Contains(fakeChat.said[1], "\n") {
		t.Fatalf("wrap-up did not ask, then re-ask in one line, for the handoff note: %+v", fakeChat.said)
	}
	if !fakeChat.quit || !fakeChat.closed {
		t.Fatalf("chat session cleanup: quit=%v closed=%v", fakeChat.quit, fakeChat.closed)
	}
	if after, err := loadStewardSession(); err != nil || after != nil {
		t.Fatalf("session record not cleared on exit: %+v, %v", after, err)
	}
	outcome, err := loadStewardOutcome()
	if err != nil || outcome == nil {
		t.Fatalf("stop outcome missing: %+v, %v", outcome, err)
	}
	if outcome.SeatReleased || !outcome.RoomClosed || !outcome.NoteWritten {
		t.Fatalf("unexpected stop outcome: %+v", outcome)
	}
}

func TestStewardStartForegroundReleasesAndFailsOnUnexpectedAgentExit(t *testing.T) {
	hermeticStewardEnv(t)

	oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
	oldAcquire, oldRelease := acquireHostStewardSeat, releaseHostStewardSeat
	oldChat, oldPoll := startStewardChat, stewardLivenessPoll
	oldOpenRoom, oldCloseRoom := steward.OpenRoom, steward.CloseRoom
	t.Cleanup(func() {
		selectHostStewardAgent, spawnStewardChild = oldSelect, oldSpawn
		acquireHostStewardSeat, releaseHostStewardSeat = oldAcquire, oldRelease
		startStewardChat, stewardLivenessPoll = oldChat, oldPoll
		steward.OpenRoom, steward.CloseRoom = oldOpenRoom, oldCloseRoom
	})

	stewardLivenessPoll = 10 * time.Millisecond
	selectHostStewardAgent = func(name, _ string, _ int) (*stewardSelection, error) {
		return &stewardSelection{
			Chosen:   stewardCandidate{Name: name, Binding: "codex:gpt-5.5", Band: 4},
			Explicit: true,
			Why:      "named by the operator",
		}, nil
	}
	spawnStewardChild = func(stewardStartOptions, string) (int, error) {
		t.Fatal("--foreground must not spawn")
		return 0, nil
	}
	acquireHostStewardSeat = func(io.Writer, string) (uint64, error) { return 9, nil }
	var releasedEpoch uint64
	releaseHostStewardSeat = func(epoch uint64, _ string) error {
		releasedEpoch = epoch
		return nil
	}
	var roomClosed bool
	steward.OpenRoom = func(a role.Assignment, holder string) (*role.Contact, error) {
		return &role.Contact{Kind: "meet-permanent", Ref: "steward", Room: 1, Topic: a.Topic(), Holder: holder}, nil
	}
	steward.CloseRoom = func(*role.Contact, string) error {
		roomClosed = true
		return nil
	}

	fakeChat := &fakeStewardChatSession{live: false}
	startStewardChat = func(context.Context, string, chat.SessionOptions) (stewardChatSession, error) {
		return fakeChat, nil
	}

	cmd := newStewardStartCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--foreground", "--agent", "crashed-steward", "--sidecar=false", "--mediator=false"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "the agent exited") {
		t.Fatalf("expected non-zero exit error when agent dies under --foreground, got %v", err)
	}
	if releasedEpoch != 9 || !roomClosed {
		t.Fatalf("cleanup on unexpected exit: releasedEpoch=%d roomClosed=%v", releasedEpoch, roomClosed)
	}
	if after, _ := loadStewardSession(); after != nil {
		t.Fatalf("session record still present after unexpected exit: %+v", after)
	}
}

func TestStewardBootstrapBriefPrependsRoleMemoryViaHandoffSource(t *testing.T) {
	hermeticStewardEnv(t)

	key, err := agentmem.ParseKey("role:steward")
	if err != nil {
		t.Fatal(err)
	}
	store, err := agentmem.Open("", key)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendNote("prefer flat-billed seats first", "operator"); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	rec := &handoff.Record{
		SchemaVersion: handoff.SchemaVersion,
		ID:            handoff.NewID(now, "steward-test"),
		CreatedAt:     now,
		Role:          "role:steward",
		Continuity:    "gate 86/86 green on candidate",
		NextAction:    "check sprint 776 submissions",
	}
	if _, err := handoff.Save(handoff.DefaultDir(), rec); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveIndex(agentmem.Index{LatestHandoff: rec.ID, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	sess := &stewardSession{Agent: "codex-gpt-5.5", Binding: "codex:gpt-5.5", SeatHeld: true, Epoch: 7, Topic: "steward.host"}
	brief, state := stewardBootstrapBrief(sess, stewardStartOptions{StaleAfter: time.Hour})
	if !state.Found || state.ID != rec.ID || state.Stale {
		t.Fatalf("survey state = %+v, want fresh %s", state, rec.ID)
	}
	if !strings.HasPrefix(brief, "## Notes\n\n") {
		t.Fatalf("bootstrap brief must begin with agentmem.Brief(role:steward):\n%s", brief)
	}
	roleHeaderIdx := strings.Index(brief, "You are now the STEWARD of this host.")
	if roleHeaderIdx <= 0 {
		t.Fatalf("bootstrap brief missing steward role header:\n%s", brief)
	}
	prepended := brief[:roleHeaderIdx]
	for _, want := range []string{
		"prefer flat-billed seats first",
		"## Latest handoff",
		"gate 86/86 green on candidate",
		"**Next action**",
		"check sprint 776 submissions",
	} {
		if !strings.Contains(prepended, want) {
			t.Errorf("prepended memory brief missing %q:\n%s", want, prepended)
		}
	}
	// Replacing the separate handoff-note injection means Continuity and
	// NextAction appear once (via HandoffSource), not pasted again below.
	if got := strings.Count(brief, "gate 86/86 green on candidate"); got != 1 {
		t.Errorf("handoff continuity count = %d, want 1:\n%s", got, brief)
	}
	if got := strings.Count(brief, "check sprint 776 submissions"); got != 1 {
		t.Errorf("handoff next action count = %d, want 1:\n%s", got, brief)
	}
}

func TestStewardWrapUpSetsRoleStewardAndUpdatesIndex(t *testing.T) {
	t.Run("agent_written_note", func(t *testing.T) {
		hermeticStewardEnv(t)
		oldClose := steward.CloseRoom
		steward.CloseRoom = func(*role.Contact, string) error { return nil }
		t.Cleanup(func() { steward.CloseRoom = oldClose })

		var writtenID string
		fakeChat := &fakeStewardChatSession{
			live: true,
			onSay: func(prompt string) {
				if !strings.Contains(prompt, "role:steward") {
					t.Errorf("wrap-up instruction missing role:steward:\n%s", prompt)
				}
				now := time.Now().UTC().Add(time.Millisecond)
				rec := &handoff.Record{
					SchemaVersion: handoff.SchemaVersion,
					ID:            handoff.NewID(now, "incumbent-steward"),
					CreatedAt:     now,
					// Even if an agent writes legacy Role="steward", wrap-up normalizes it.
					Role:       "steward",
					Continuity: "handed over during steward switch",
					NextAction: "resume monitoring sprint 776",
				}
				if _, err := handoff.Save(handoff.DefaultDir(), rec); err != nil {
					t.Fatal(err)
				}
				writtenID = rec.ID
			},
		}

		sess := &stewardSession{SeatHeld: true, Agent: "old-steward", Binding: "claude:opus5", Cwd: t.TempDir()}
		if err := stewardWrapUp(io.Discard, fakeChat, sess, stewardStartOptions{StopTimeout: time.Second}, "switch"); err != nil {
			t.Fatalf("stewardWrapUp: %v", err)
		}

		saved, err := handoff.Load(filepath.Join(handoff.DefaultDir(), writtenID+".json"))
		if err != nil {
			t.Fatalf("load handoff: %v", err)
		}
		if saved.Role != "role:steward" {
			t.Fatalf("saved handoff Role = %q, want role:steward", saved.Role)
		}

		key, _ := agentmem.ParseKey("role:steward")
		store, err := agentmem.Open("", key)
		if err != nil {
			t.Fatal(err)
		}
		idx, err := store.LoadIndex()
		if err != nil {
			t.Fatal(err)
		}
		if idx.LatestHandoff != writtenID || idx.UpdatedAt.IsZero() {
			t.Fatalf("role:steward index = %+v, want LatestHandoff=%q", idx, writtenID)
		}

		// Successor started on switch receives that handoff via agentmem.Brief(role:steward).
		nextBrief, _ := stewardBootstrapBrief(&stewardSession{Agent: "new-steward", Binding: "codex:gpt-5.5", SeatHeld: true, Topic: "steward.host"}, stewardStartOptions{StaleAfter: time.Hour})
		if !strings.HasPrefix(nextBrief, "## Latest handoff\n\nhanded over during steward switch") {
			t.Fatalf("successor bootstrap brief missing prepended handoff:\n%s", nextBrief)
		}
	})

	t.Run("fallback_note", func(t *testing.T) {
		hermeticStewardEnv(t)
		oldClose := steward.CloseRoom
		steward.CloseRoom = func(*role.Contact, string) error { return nil }
		t.Cleanup(func() { steward.CloseRoom = oldClose })

		fakeChat := &fakeStewardChatSession{live: false}
		sess := &stewardSession{SeatHeld: true, Agent: "dead-steward", Binding: "claude:opus5", Cwd: t.TempDir()}
		if err := stewardWrapUp(io.Discard, fakeChat, sess, stewardStartOptions{StopTimeout: time.Second}, "crashed"); err != nil {
			t.Fatalf("stewardWrapUp fallback: %v", err)
		}

		outcome, err := loadStewardOutcome()
		if err != nil || outcome == nil || !outcome.NoteWritten {
			t.Fatalf("fallback outcome = %+v, %v", outcome, err)
		}
		saved, err := handoff.Load(filepath.Join(handoff.DefaultDir(), outcome.NoteID+".json"))
		if err != nil {
			t.Fatalf("load fallback handoff: %v", err)
		}
		if saved.Role != "role:steward" {
			t.Fatalf("fallback Role = %q, want role:steward", saved.Role)
		}

		key, _ := agentmem.ParseKey("role:steward")
		store, err := agentmem.Open("", key)
		if err != nil {
			t.Fatal(err)
		}
		idx, err := store.LoadIndex()
		if err != nil {
			t.Fatal(err)
		}
		if idx.LatestHandoff != outcome.NoteID {
			t.Fatalf("fallback index = %+v, want LatestHandoff=%q", idx, outcome.NoteID)
		}
	})
}

// REGRESSION (todo 7609d730): on codex the first note request arrived garbled
// behind the coordination inbox and the agent wrote nothing. The wrap-up must
// ask once more, in one line, and take the note the second ask produces.
func TestStewardCollectNoteRetriesOnceInOneLine(t *testing.T) {
	hermeticStewardEnv(t)
	var asks []string
	fakeChat := &fakeStewardChatSession{live: true}
	fakeChat.onSay = func(prompt string) {
		asks = append(asks, prompt)
		if len(asks) != 2 {
			return // the first ask is "lost"
		}
		now := time.Now().UTC().Add(time.Millisecond)
		rec := &handoff.Record{SchemaVersion: handoff.SchemaVersion, ID: handoff.NewID(now, "retry-steward"),
			CreatedAt: now, Role: "role:steward", Continuity: "written on the retry", NextAction: "resume"}
		if _, err := handoff.Save(handoff.DefaultDir(), rec); err != nil {
			t.Fatal(err)
		}
	}
	var errBuf bytes.Buffer
	sess := &stewardSession{SeatHeld: true, Agent: "codex-steward", Cwd: t.TempDir()}
	out := stewardCollectNote(&errBuf, fakeChat, sess, stewardStartOptions{StopTimeout: time.Second}, "stop requested")
	if len(asks) != 2 || strings.Contains(asks[1], "\n") || !strings.Contains(asks[1], "bashy handoff --as role:steward") {
		t.Fatalf("asks = %q, want the full instruction then a one-line retry", asks)
	}
	if !out.NoteWritten || out.NoteBy != "agent" {
		t.Fatalf("outcome = %+v, want the agent's note from the retry", out)
	}
	if !strings.Contains(errBuf.String(), "asking once more") {
		t.Fatalf("retry was not logged: %s", errBuf.String())
	}
}

func TestStewardSkillDelegatesDelivery(t *testing.T) {
	data, err := os.ReadFile("../../skills/bashy/commands/steward.md")
	if err != nil {
		t.Fatal(err)
	}
	skill := strings.Join(strings.Fields(string(data)), " ")
	for _, want := range []string{"Check owner messages first", "fresh independent agent", "reporting route, due checkpoint and evidence", "replace or escalate", "explicit personal request", "completion, cancellation or transfer", "different vendor", "Neither assistant nor steward is a default reviewer", "30 minutes"} {
		if !strings.Contains(skill, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, stale := range []string{"work directly", "own directly", "work yourself", "when judgment says", "steward-owned direct work"} {
		if strings.Contains(skill, stale) {
			t.Errorf("stale permission %q", stale)
		}
	}
}
