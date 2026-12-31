// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
)

// stubStewardLaunch makes `steward start` select name and record the spawn
// instead of launching an agent.
func stubStewardLaunch(t *testing.T, name string) *int {
	t.Helper()
	spawned := 0
	oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
	t.Cleanup(func() { selectHostStewardAgent, spawnStewardChild = oldSelect, oldSpawn })
	selectHostStewardAgent = func(string, string, int) (*stewardSelection, error) {
		return &stewardSelection{Chosen: stewardCandidate{Name: name, Binding: "codex:gpt", Tool: "codex", Band: 4}, Explicit: true}, nil
	}
	spawnStewardChild = func(stewardStartOptions, string) (int, error) {
		spawned++
		return os.Getpid(), nil
	}
	return &spawned
}

// privateStewardRegistry points the seat store at a test-private registry.
// It also pins the host identity the seat records (a machine ID and a user):
// minimal images, such as the release build image, have an empty
// /etc/machine-id and no USER, and the product refuses a seat without them.
func privateStewardRegistry(t *testing.T) {
	t.Helper()
	t.Setenv("BASHY_HOST_ID", "steward-test-host")
	t.Setenv("USER", "steward-test-user")
	root := t.TempDir()
	old := stewardStoreOptions
	stewardStoreOptions = func() []steward.Option { return []steward.Option{steward.WithRegistryRoot(root)} }
	t.Cleanup(func() { stewardStoreOptions = old })
}

func TestStewardAppVerifierApprovesOnlyTheTypedEpoch(t *testing.T) {
	c := steward.Capability{FromEpoch: 7}
	if at, err := (stewardAppVerifier{typed: "7"}).VerifyCapability(context.Background(), c); err != nil || !at.Approved || at.Channel != "steward-app" || at.Grade != steward.GradeAudit {
		t.Fatalf("typed 7 for epoch 7: %+v, %v", at, err)
	}
	if at, _ := (stewardAppVerifier{typed: "6"}).VerifyCapability(context.Background(), c); at.Approved || !strings.Contains(at.Why, "expected 7") {
		t.Fatalf("typed 6 for epoch 7 approved or unexplained: %+v", at)
	}
}

// The operator's ask (sprint 780): Start from the app takes the seat and
// starts the steward in process. No terminal, and the seat is really taken.
func TestStewardAppStartTakesTheSeatInProcess(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	spawned := stubStewardLaunch(t, "codex-app")

	st, err := openHostStewardStore()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := st.Status(time.Now())
	msg, err := stewardAppStart("codex", "0", false, io.Discard)
	if err != nil {
		t.Fatalf("stewardAppStart: %v", err)
	}
	after, err := st.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if after.Authority.Vacant || after.Authority.Epoch <= before.Authority.Epoch {
		t.Fatalf("seat not taken: before %+v after %+v", before.Authority, after.Authority)
	}
	if after.Authority.Holder.Name != "codex-app" {
		t.Fatalf("window holder = %q, want codex-app", after.Authority.Holder.Name)
	}
	if *spawned != 1 || !strings.Contains(msg, "running on") {
		t.Fatalf("spawned=%d msg=%q, want the supervisor started", *spawned, msg)
	}
}

func TestStewardAppStartRefusesAWrongEpochAndChangesNothing(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	spawned := stubStewardLaunch(t, "codex-app")
	if _, err := stewardAppStart("codex", "41", false, io.Discard); err == nil || !strings.Contains(err.Error(), "epoch") {
		t.Fatalf("wrong epoch: err = %v, want an epoch refusal", err)
	}
	st, _ := openHostStewardStore()
	view, _ := st.Status(time.Now())
	if !view.Authority.Vacant || *spawned != 0 {
		t.Fatalf("a wrong epoch changed something: vacant=%v spawned=%d", view.Authority.Vacant, *spawned)
	}
}

func TestStewardAppStartCheckLeavesARunningStewardAlone(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	if err := saveStewardSession(&stewardSession{Agent: "codex-running", SupervisorPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	_, already, err := stewardAppStartCheck("claude", "", false)
	if err != nil || !strings.Contains(already, "already running on codex-running") {
		t.Fatalf("already=%q err=%v", already, err)
	}
}

// The typed epoch reaches the verb as an argument, so an agent session may not
// use it: only the person's app, through meet, may.
func TestStewardWindowStartRefusesAgentSessions(t *testing.T) {
	hermeticStewardEnv(t)
	t.Setenv("BASHY_AGENTIC", "1")
	cmd := newStewardWindowCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"start", "codex", "--confirm", "0"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "agent session") {
		t.Fatalf("agent session: err = %v, want a refusal", err)
	}
}

func TestStewardWindowStatusListsAgentsAndRunningAgent(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	if err := saveStewardSession(&stewardSession{Agent: "codex-running", SupervisorPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	st := stewardWindowStatus()
	if !st.Running || st.Agent != "codex-running" || len(st.Agents) == 0 {
		t.Fatalf("status = %+v, want running on codex-running with agents", st)
	}
	seen := map[string]string{}
	for _, a := range st.Agents {
		key := a.Tool + ":" + a.Model
		if prev, dup := seen[key]; dup {
			t.Fatalf("%s and %s are both listed for %s; the app lists one agent per tool and model", prev, a.Name, key)
		}
		seen[key] = a.Name
		if st.Members[a.Name] != meet.StewardMemberOK {
			t.Fatalf("%s is offered but its answer is %q", a.Name, st.Members[a.Name])
		}
	}
	if len(st.Members) < len(st.Agents) {
		t.Fatalf("%d answers for %d agents", len(st.Members), len(st.Agents))
	}

	// With no usable tool each agent still has its reason.
	stewardOperable = func(string) (bool, string) { return false, "not installed" }
	st = stewardWindowStatus()
	if len(st.Agents) != 0 || len(st.Members) == 0 || st.Detail == "" {
		t.Fatalf("no tool: %+v", st)
	}
	for name, answer := range st.Members {
		if answer != meet.StewardMemberNotReady {
			t.Fatalf("%s: %q", name, answer)
		}
	}
}

// The stop posts its outcome to the owner's chat, whatever happened.
func TestStewardWindowStopPostsOutcome(t *testing.T) {
	hermeticStewardEnv(t)
	var posts []string
	old := switchPostToStewardRoom
	switchPostToStewardRoom = func(room, text string) error {
		posts = append(posts, room+": "+text)
		return nil
	}
	t.Cleanup(func() { switchPostToStewardRoom = old })
	var errBuf bytes.Buffer
	_ = runStewardWindowStop("dm-room", &errBuf)
	if len(posts) != 1 || !strings.HasPrefix(posts[0], "dm-room: ") {
		t.Fatalf("posts = %q, want one outcome in dm-room", posts)
	}
}

func TestWireMeetInstallsStewardHost(t *testing.T) {
	old := meet.StewardHost
	t.Cleanup(func() { meet.StewardHost = old })
	meet.StewardHost = nil
	wireMeet()
	if meet.StewardHost == nil {
		t.Fatal("the bashy front door does not install meet.StewardHost")
	}
}

// The operator's rule (sprint 780): the steward is meant to be on. The app's
// auto-start takes the seat with no typed epoch, but never after the person
// stopped the steward on purpose.
func TestStewardAppAutoStartUnlessStoppedOnPurpose(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	spawned := stubStewardLaunch(t, "codex-app")

	markStewardStoppedByUser()
	if _, err := stewardAppStart("", "", true, io.Discard); err == nil || !strings.Contains(err.Error(), "on purpose") {
		t.Fatalf("auto-start after a deliberate stop: err = %v, want a refusal", err)
	}
	if *spawned != 0 || !stewardWindowStatus().StoppedByUser {
		t.Fatalf("auto-start ran after a deliberate stop (spawned=%d)", *spawned)
	}

	clearStewardStoppedByUser()
	if _, err := stewardAppStart("", "", true, io.Discard); err != nil {
		t.Fatalf("auto-start: %v", err)
	}
	st, _ := openHostStewardStore()
	view, _ := st.Status(time.Now())
	if view.Authority.Vacant || *spawned != 1 {
		t.Fatalf("auto-start did not take the seat and start: vacant=%v spawned=%d", view.Authority.Vacant, *spawned)
	}
}

// A deliberate Start clears the stopped-by-you mark.
func TestStewardAppStartClearsStoppedByUser(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	stubStewardLaunch(t, "codex-app")
	markStewardStoppedByUser()
	if _, err := stewardAppStart("codex", "0", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if stewardStoppedByUser() {
		t.Fatal("a deliberate Start left the stopped-by-you mark")
	}
}

// Live on the dev box (sprint 780): the meet service's PATH lacked ~/.local/bin,
// so the app's agent picker hid claude, muse and agy.
func TestEnsureUserBinPathAddsLocalBin(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(home+"/.local/bin", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	ensureUserBinPath()
	if !strings.Contains(os.Getenv("PATH"), home+"/.local/bin") {
		t.Fatalf("PATH = %q, want it to include ~/.local/bin", os.Getenv("PATH"))
	}
	before := os.Getenv("PATH")
	ensureUserBinPath()
	if os.Getenv("PATH") != before {
		t.Fatalf("second call changed PATH again: %q", os.Getenv("PATH"))
	}
}

func TestStewardRefusalLineDropsLogNoise(t *testing.T) {
	out := "2026/12/03 08:24:18 WARN llmbudget: missing metadata\n2026/12/03 08:24:18 WARN llmbudget: x\nbashy steward: type the seat's epoch (4) to confirm taking the seat"
	if got := stewardRefusalLine(out); got != "type the seat's epoch (4) to confirm taking the seat" {
		t.Fatalf("refusal line = %q", got)
	}
}

func TestStewardRestartAfterStop(t *testing.T) {
	for _, path := range []string{"window", "cli"} {
		t.Run(path, func(t *testing.T) {
			isolatedStewardFleet(t)
			hermeticStewardEnv(t)
			privateStewardRegistry(t)
			t.Setenv(steward.EpochEnv, "")
			spawned := stubStewardLaunch(t, "codex-app")
			if _, err := stewardAppStart("codex", "0", false, io.Discard); err != nil {
				t.Fatal(err)
			}
			sess, err := loadStewardSession()
			if err != nil || sess == nil {
				t.Fatalf("session %v: %v", sess, err)
			}
			markStewardStoppedByUser()
			if err := stewardStandDown(io.Discard, sess, stewardStartOptions{}, "stop requested", &stewardStopOutcome{}); err != nil {
				t.Fatal(err)
			}
			t.Setenv(steward.EpochEnv, "")
			st, _ := openHostStewardStore()
			v, _ := st.Status(time.Now())
			t.Setenv("BASHY_EPISODE", "second-episode")
			t.Setenv("BASHY_AGENT", "another-session")
			t.Logf("after stop: vacant=%v epoch=%d", v.Authority.Vacant, v.Authority.Epoch)
			if path == "window" {
				_, err = stewardAppStart("codex", "", false, io.Discard)
			} else {
				cmd := newStewardStartCmd()
				cmd.SetOut(io.Discard)
				cmd.SetErr(io.Discard)
				cmd.SetArgs([]string{"--agent", "codex"})
				err = cmd.Execute()
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := stewardHeartbeat(sess.Epoch); err != nil {
				t.Fatal(err)
			}
			next, err := loadStewardSession()
			if err != nil || next == nil || next.Epoch != sess.Epoch || *spawned != 2 {
				t.Fatalf("restart: %+v %v launches=%d", next, err, *spawned)
			}
		})
	}
}

func TestStewardKeptSeatFencedByTakeover(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	stubStewardLaunch(t, "codex-app")
	if _, err := stewardAppStart("codex", "0", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	sess, _ := loadStewardSession()
	if err := stewardStandDown(io.Discard, sess, stewardStartOptions{}, "stop requested", &stewardStopOutcome{}); err != nil {
		t.Fatal(err)
	}
	if !stewardWindowStatus().SeatKept {
		t.Fatal("missing kept seat")
	}
	st, err := openHostStewardStore(steward.WithVerifier(stewardAppVerifier{typed: "1"}))
	if err != nil {
		t.Fatal(err)
	}
	other := steward.Self()
	other.Episode = "successor-episode"
	other.Name = "successor"
	g, err := st.Authorize(t.Context(), steward.GrantRequest{Action: steward.ActionTakeover, Grantee: other, Actor: "operator", Reason: "take over", Attended: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Takeover(t.Context(), other, steward.SeatRequest{GrantID: g.ID, Attended: true, Intent: "take over"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if stewardWindowStatus().SeatKept {
		t.Fatal("kept seat survived takeover")
	}
	if _, err = acquireStewardSeat(io.Discard, "codex"); err == nil {
		t.Fatal("CLI bypassed takeover")
	}
	if _, err = stewardAppStart("codex", "", false, io.Discard); err == nil {
		t.Fatal("window bypassed takeover")
	}
}

func TestStewardAppPreflightBeforeClaim(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	stubStewardLaunch(t, "codex-app")
	preflightStewardAgent = func(string, *stewardSession, stewardStartOptions) error { return io.ErrClosedPipe }
	if _, err := stewardAppStart("codex", "0", false, io.Discard); err == nil {
		t.Fatal("expected refusal")
	}
	s := stewardWindowStatus()
	if s.Epoch != 0 || s.StartOutcome == nil || s.StartOutcome.OK || s.StartOutcome.Fix == "" || !strings.Contains(s.StartOutcome.Detail, io.ErrClosedPipe.Error()) {
		t.Fatalf("status: %+v outcome: %+v", s, s.StartOutcome)
	}
}

// S885.1 (5), todo 718b23daca4d: a live seat held under the caller's episode
// but by another agent is not reused for --agent, and the printed commands
// seat the named agent rather than whoever runs them.
func TestStewardStartRefusesSeatHeldByAnotherAgent(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	st, err := openHostStewardStore(steward.WithVerifier(stewardAppVerifier{typed: "0"}))
	if err != nil {
		t.Fatal(err)
	}
	caller := steward.Self()
	caller.Name = "caller-agent"
	g, err := st.Authorize(t.Context(), steward.GrantRequest{Action: steward.ActionClaim, Grantee: caller, Actor: "operator", Reason: "seat", Attended: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Claim(t.Context(), caller, steward.SeatRequest{GrantID: g.ID, Attended: true, Intent: "seat"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var msg bytes.Buffer
	_, err = acquireStewardSeat(&msg, "codex")
	if err == nil {
		t.Fatal("start reused a seat held by caller-agent for codex")
	}
	if !strings.Contains(msg.String(), "held by caller-agent, not by codex") ||
		!strings.Contains(err.Error(), "BASHY_AGENT='codex' bashy steward authorize --action takeover") ||
		!strings.Contains(err.Error(), "BASHY_AGENT='codex' bashy steward takeover") {
		t.Fatalf("message %q, error %v", msg.String(), err)
	}
	if epoch, err := acquireStewardSeat(io.Discard, "caller-agent"); err != nil || epoch == 0 {
		t.Fatalf("holder's own start: epoch %d, %v", epoch, err)
	}
}

// Sprint 926 (story ea5b8d7da0b9): a supervisor started with --agent under a
// tenure exported to it heartbeats as the journal's holder for that epoch. Its
// own process identity is an anonymous session (no launch record), which the
// journal refused as a non-holder, so the supervisor stood down.
func TestStewardSupervisorHeartbeatsAsVerifiedHolder(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	t.Cleanup(func() { supervisedSeat.Store(nil) })
	st, err := openHostStewardStore(steward.WithVerifier(stewardAppVerifier{typed: "0"}))
	if err != nil {
		t.Fatal(err)
	}
	holder := steward.Self()
	holder.Name, holder.Episode = "owner-genie", "episode-of-the-claiming-agent"
	g, err := st.Authorize(t.Context(), steward.GrantRequest{Action: steward.ActionClaim, Grantee: holder, Actor: "operator", Reason: "seat", Attended: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	view, err := st.Claim(t.Context(), holder, steward.SeatRequest{GrantID: g.ID, Attended: true, Intent: "seat"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	epoch := view.Authority.Epoch
	t.Setenv(steward.EpochEnv, strconv.FormatUint(epoch, 10))
	got, err := acquireStewardSeat(io.Discard, "owner-genie")
	if err != nil || got != epoch {
		t.Fatalf("acquire: epoch %d err %v, want %d", got, err, epoch)
	}
	if err := stewardHeartbeat(epoch); err != nil {
		t.Fatalf("heartbeat under the verified tenure: %v", err)
	}
	// The epoch stays the fence: any other epoch is still refused.
	if err := stewardHeartbeat(epoch + 1); err == nil {
		t.Fatal("heartbeat with a different epoch was accepted")
	}
}

func TestStewardWindowStatusComparisonJSON(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	sel, err := selectStewardAgent("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	store, err := openHostStewardStore()
	if err != nil {
		t.Fatal(err)
	}
	view, err := store.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	cmd := newStewardWindowCmd()
	cmd.SetOut(&output)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"status"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var status meet.StewardStatus
	if err := json.Unmarshal(output.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Authority == nil || !reflect.DeepEqual(*status.Authority, view.Authority) || status.Bindings[sel.Chosen.Name] != sel.Chosen.Binding {
		t.Fatalf("status comparison data = %+v, want authority %+v and %s=%s", status, view.Authority, sel.Chosen.Name, sel.Chosen.Binding)
	}
}

func TestConditionalStewardHostFailsClosed(t *testing.T) {
	// An invalid executable makes any accidental use of the ordinary start path fail.
	host := execStewardHost{exe: "/nonexistent-steward-test"}
	_, err := host.ChangeConditional(t.Context(), meet.StewardConditionalChange{
		Agent: "candidate", Binding: "binding", Action: "claim", Origin: "page:audit", RequestID: "request",
	}, "")
	if err == nil || !strings.Contains(err.Error(), "cannot enforce") {
		t.Fatalf("conditional operation should explain its refusal: %v", err)
	}
}

func TestStewardWindowHolder(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	stubStewardLaunch(t, "codex-app")
	if _, err := stewardAppStart("codex", "0", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	st, err := openHostStewardStore()
	if err != nil {
		t.Fatal(err)
	}
	view, err := st.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_AGENT", "codex-app")
	t.Setenv("BASHY_EPISODE", "holder-new-episode")
	holder := steward.Self()
	if _, err := st.Decide(holder, view.Authority.Epoch, "fixture", "decision", "reason", nil, time.Now()); err != nil {
		t.Fatalf("holder decide: %v", err)
	}
	t.Setenv("BASHY_AGENT", "other-agent")
	t.Setenv("BASHY_EPISODE", "other-episode")
	if _, err := st.Decide(steward.Self(), view.Authority.Epoch, "fixture", "decision", "reason", nil, time.Now()); err == nil {
		t.Fatal("other agent wrote to journal")
	}
	if _, err := st.Decide(holder, view.Authority.Epoch+1, "fixture", "decision", "reason", nil, time.Now()); err == nil {
		t.Fatal("wrong epoch wrote to journal")
	}
	oldSeat, oldRun := loadDirectorStewardSeat, runDirectorPassCommand
	t.Cleanup(func() { loadDirectorStewardSeat, runDirectorPassCommand = oldSeat, oldRun })
	loadDirectorStewardSeat = func() (steward.View, error) { return st.Status(time.Now()) }
	ran := false
	runDirectorPassCommand = func(_ context.Context, env []string, reader string) (string, error) {
		ran = reader == "codex-app" && envValue(env, "BASHY_AGENT") == "codex-app"
		return "ok", nil
	}
	if _, err := invokeDirectorInboxPass(t.Context(), "codex-app"); err != nil || !ran {
		t.Fatalf("director pass: ran=%v err=%v", ran, err)
	}
	sess, err := loadStewardSession()
	if err != nil {
		t.Fatal(err)
	}
	sess.Epoch++
	if _, err := stewardDirectorPassEnv(nil, sess, "codex-app"); err == nil {
		t.Fatal("wrong epoch ran director pass")
	}
	st, err = openHostStewardStore(steward.WithVerifier(stewardAppVerifier{typed: strconv.FormatUint(view.Authority.Epoch, 10)}))
	if err != nil {
		t.Fatal(err)
	}
	successor := steward.Self()
	grant, err := st.Authorize(t.Context(), steward.GrantRequest{Action: steward.ActionTakeover, Grantee: successor, Actor: "operator", Reason: "fixture takeover", Attended: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Takeover(t.Context(), successor, steward.SeatRequest{GrantID: grant.ID, Attended: true, Intent: "fixture takeover"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Decide(holder, view.Authority.Epoch, "fixture", "old decision", "reason", nil, time.Now()); err == nil {
		t.Fatal("old epoch wrote after takeover")
	}
}

func TestStewardWindowKeptTakeover(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv(steward.EpochEnv, "")
	spawned := stubStewardLaunch(t, "codex-app")
	st, err := openHostStewardStore(steward.WithVerifier(stewardAppVerifier{typed: "0"}))
	if err != nil {
		t.Fatal(err)
	}
	holder := steward.Self()
	holder.Name = "session-legacy"
	g, err := st.Authorize(t.Context(), steward.GrantRequest{Action: steward.ActionClaim, Grantee: holder, Actor: "operator", Reason: "fixture", Attended: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	view, err := st.Claim(t.Context(), holder, steward.SeatRequest{GrantID: g.ID, Attended: true, Intent: "fixture"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := writeStewardJSONAtomic(filepath.Join(st.Dir(), "kept-seat.json"), keptStewardSeat{Epoch: view.Authority.Epoch, Agent: "codex-app", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if stewardWindowStatus().SeatKept {
		t.Fatal("page would hide number for a legacy holder")
	}
	if _, err := acquireStewardSeat(io.Discard, "codex-app"); err == nil {
		t.Fatal("CLI reused legacy kept seat")
	}
	if _, err := stewardAppStart("codex", "", true, io.Discard); err == nil || !strings.Contains(err.Error(), "press Start") {
		t.Fatalf("auto start: %v", err)
	}
	for _, bad := range []string{"", "999"} {
		if _, err := stewardAppStart("codex", bad, false, io.Discard); err == nil || *spawned != 0 {
			t.Fatalf("bad number %q: launches=%d err=%v", bad, *spawned, err)
		}
	}
	if _, err := stewardAppStart("codex", strconv.FormatUint(view.Authority.Epoch, 10), false, io.Discard); err != nil {
		t.Fatal(err)
	}
	after, err := st.Status(time.Now())
	if err != nil || *spawned != 1 || after.Authority.Holder.Name != "codex-app" || after.Authority.Epoch <= view.Authority.Epoch {
		t.Fatalf("takeover: %+v, launches=%d, err=%v", after.Authority, *spawned, err)
	}
}
