// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/role"
	"github.com/qiangli/yoke/pkg/steward"
)

// controlHarness runs a foreground steward supervisor against fakes and lets
// a test drive it through the control channel, the way `steward stop` and
// `steward switch` do.
type controlHarness struct {
	t        *testing.T
	mu       sync.Mutex
	chats    map[string]*fakeStewardChatSession
	launched []string
	refuse   map[string]bool // startStewardChat fails for these
	posts    []string
	released uint64
	opened   []string
	done     chan error
}

func newControlHarness(t *testing.T, first string) *controlHarness {
	t.Helper()
	return controlHarnessWithSetup(t, first, nil)
}

func controlHarnessWithSetup(t *testing.T, first string, beforeStart func()) *controlHarness {
	t.Helper()
	meetDir := hermeticStewardEnv(t)
	if beforeStart != nil {
		beforeStart()
	}
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{{Name: "steward", Topic: "Steward", Agent: first}})
	h := &controlHarness{t: t, chats: map[string]*fakeStewardChatSession{}, refuse: map[string]bool{}, done: make(chan error, 1)}

	oldSelect, oldSpawn := selectHostStewardAgent, spawnStewardChild
	oldAcquire, oldRelease, oldHeartbeat := acquireHostStewardSeat, releaseHostStewardSeat, heartbeatHostStewardSeat
	oldChat, oldPoll, oldCtlPoll := startStewardChat, stewardLivenessPoll, stewardControlPoll
	oldPreflight, oldPost := preflightStewardAgent, postStewardSwitchOutcome
	oldOpenRoom, oldCloseRoom := steward.OpenRoom, steward.CloseRoom
	t.Cleanup(func() {
		selectHostStewardAgent, spawnStewardChild = oldSelect, oldSpawn
		acquireHostStewardSeat, releaseHostStewardSeat, heartbeatHostStewardSeat = oldAcquire, oldRelease, oldHeartbeat
		startStewardChat, stewardLivenessPoll, stewardControlPoll = oldChat, oldPoll, oldCtlPoll
		preflightStewardAgent, postStewardSwitchOutcome = oldPreflight, oldPost
		steward.OpenRoom, steward.CloseRoom = oldOpenRoom, oldCloseRoom
	})
	stewardLivenessPoll, stewardControlPoll = 10*time.Millisecond, 10*time.Millisecond
	selectHostStewardAgent = func(name, _ string, _ int) (*stewardSelection, error) {
		return &stewardSelection{Chosen: stewardCandidate{Name: name, Binding: name + ":m", Band: 4}, Explicit: true, Why: "named by the operator"}, nil
	}
	spawnStewardChild = func(stewardStartOptions, string) (int, error) { t.Fatal("foreground must not spawn"); return 0, nil }
	acquireHostStewardSeat = func(io.Writer, string) (uint64, error) { return 42, nil }
	heartbeatHostStewardSeat = func(uint64) error { return nil }
	releaseHostStewardSeat = func(epoch uint64, _ string) error {
		h.mu.Lock()
		h.released = epoch
		h.mu.Unlock()
		return nil
	}
	preflightStewardAgent = func(agent string, _ *stewardSession, _ stewardStartOptions) error {
		if agent == "unlaunchable" {
			return errors.New(`agent launch: refusing to launch "muse" with --yolo`)
		}
		return nil
	}
	postStewardSwitchOutcome = func(_, text string) {
		h.mu.Lock()
		h.posts = append(h.posts, text)
		h.mu.Unlock()
	}
	steward.OpenRoom = func(a role.Assignment, holder string) (*role.Contact, error) {
		h.mu.Lock()
		h.opened = append(h.opened, holder)
		h.mu.Unlock()
		return &role.Contact{Kind: "meet-permanent", Ref: "steward", Room: 1, Topic: a.Topic(), Holder: holder}, nil
	}
	steward.CloseRoom = func(*role.Contact, string) error { return nil }
	startStewardChat = func(_ context.Context, agent string, _ chat.SessionOptions) (stewardChatSession, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.launched = append(h.launched, agent)
		if h.refuse[agent] {
			return nil, errors.New("launch refused")
		}
		c := &fakeStewardChatSession{live: true}
		h.chats[agent] = c
		return c, nil
	}

	go func() {
		cmd := newStewardStartCmd()
		var out, errBuf bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs([]string{"--foreground", "--agent-from-config", "--sidecar=false", "--mediator=false", "--stop-timeout=1s"})
		h.done <- cmd.ExecuteContext(context.Background())
	}()
	h.waitLive(first)
	return h
}

func (h *controlHarness) waitLive(agent string) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s, _ := loadStewardSession(); s != nil && s.Agent == agent && !s.AgentLiveAt.IsZero() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("%s never came up", agent)
}

func (h *controlHarness) request(req *stewardControlRequest) *stewardControlResult {
	h.t.Helper()
	if err := postStewardControl(req); err != nil {
		h.t.Fatal(err)
	}
	res, err := waitStewardControlResult(req.ID, 0, 5*time.Second, 10*time.Second)
	if err != nil {
		h.t.Fatal(err)
	}
	return res
}

func (h *controlHarness) stop() {
	h.t.Helper()
	if err := postStewardControl(&stewardControlRequest{Action: stewardControlStop}); err != nil {
		h.t.Fatal(err)
	}
	select {
	case err := <-h.done:
		if err != nil {
			h.t.Fatalf("supervisor: %v", err)
		}
	case <-time.After(10 * time.Second):
		h.t.Fatal("supervisor did not stop")
	}
}

func asked(c *fakeStewardChatSession) bool {
	for _, s := range c.said {
		if strings.Contains(s, "bashy handoff --as role:steward") {
			return true
		}
	}
	return false
}

// THE FIX FOR (a): the switch happens inside the running supervisor. The
// incumbent is asked for its note while alive, the successor is started, and
// the seat is never released.
func TestStewardSwitchInPlaceKeepsTheSeat(t *testing.T) {
	h := newControlHarness(t, "old-agent")
	res := h.request(&stewardControlRequest{Action: stewardControlSwitch, Agent: "new-agent", ReplyRoom: "dm-zoe-steward"})
	if !res.OK || res.Agent != "new-agent" || res.Previous != "old-agent" {
		t.Fatalf("result = %+v", res)
	}
	h.waitLive("new-agent")
	h.mu.Lock()
	old := h.chats["old-agent"]
	released := h.released
	posts := append([]string(nil), h.posts...)
	opened := append([]string(nil), h.opened...)
	h.mu.Unlock()
	if !asked(old) || !old.quit || !old.closed {
		t.Fatalf("incumbent: said=%v quit=%v closed=%v, want asked for a note then quit", old.said, old.quit, old.closed)
	}
	if released != 0 {
		t.Fatalf("the seat was released (epoch %d) during a switch", released)
	}
	if !res.NoteWritten {
		t.Fatalf("no handoff note recorded: %+v", res)
	}
	if len(posts) != 1 || !strings.Contains(posts[0], "old-agent → new-agent") {
		t.Fatalf("outcome posts = %q", posts)
	}
	if opened[len(opened)-1] != "new-agent" {
		t.Fatalf("room holders opened = %v, want new-agent last", opened)
	}
	if s, _ := loadStewardSession(); s == nil || s.Epoch != 42 || !s.SeatHeld {
		t.Fatalf("session after switch = %+v, want the same seat (epoch 42)", s)
	}

	h.stop()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !asked(h.chats["new-agent"]) {
		t.Fatal("the stop did not ask the successor for its note")
	}
	if h.released != 0 {
		t.Fatalf("stop released epoch %d, want 0", h.released)
	}
}

// A successor the launcher refuses is refused BEFORE the incumbent is
// disturbed.
func TestStewardSwitchRefusedBeforeTouchingTheIncumbent(t *testing.T) {
	h := newControlHarness(t, "old-agent")
	res := h.request(&stewardControlRequest{Action: stewardControlSwitch, Agent: "unlaunchable"})
	if res.OK || !strings.Contains(res.Error, "stays on") {
		t.Fatalf("result = %+v", res)
	}
	h.mu.Lock()
	old := h.chats["old-agent"]
	h.mu.Unlock()
	if len(old.said) != 0 || old.quit {
		t.Fatalf("incumbent disturbed: said=%v quit=%v", old.said, old.quit)
	}
	h.stop()
}

// A successor that will not start rolls back to the incumbent: a failed
// switch never leaves the host without a steward.
func TestStewardSwitchRollsBackWhenTheSuccessorWillNotStart(t *testing.T) {
	h := newControlHarness(t, "old-agent")
	h.mu.Lock()
	h.refuse["bad-agent"] = true
	h.mu.Unlock()
	res := h.request(&stewardControlRequest{Action: stewardControlSwitch, Agent: "bad-agent"})
	if res.OK || !res.RolledBack || res.Agent != "old-agent" {
		t.Fatalf("result = %+v", res)
	}
	h.waitLive("old-agent")
	h.mu.Lock()
	launched := append([]string(nil), h.launched...)
	released := h.released
	h.mu.Unlock()
	if strings.Join(launched, ",") != "old-agent,bad-agent,old-agent" {
		t.Fatalf("launches = %v", launched)
	}
	if released != 0 {
		t.Fatal("the seat was released during a rolled-back switch")
	}
	h.stop()
}

// REGRESSION (sprint 776 real-agent test): a stop by SIGTERM killed the agent
// before it was asked for a handoff note. A stop through the control channel
// reaches the wrap-up with the agent alive.
func TestStewardStopThroughControlAsksTheLiveAgent(t *testing.T) {
	h := newControlHarness(t, "old-agent")
	h.stop()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !asked(h.chats["old-agent"]) {
		t.Fatal("the agent was not asked for a note")
	}
	if h.released != 0 {
		t.Fatalf("released epoch %d, want 0", h.released)
	}
}

func TestWaitStewardAgentLiveReportsAnExitedSupervisor(t *testing.T) {
	hermeticStewardEnv(t)
	err := waitStewardAgentLive(999999, time.Second)
	if err == nil || !strings.Contains(err.Error(), "exited before the agent came up") {
		t.Fatalf("err = %v", err)
	}
}

// REGRESSION (sprint 776 real-agent test): start reported "started" for muse
// while the supervisor then failed the unsafe-launch guard. The launch is
// now checked before the seat is touched.
func TestStewardStartRefusesAnUnlaunchableAgentBeforeTheSeat(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{{Name: "steward", Topic: "Steward", Agent: "muse-x"}})
	oldSelect, oldAcquire := selectHostStewardAgent, acquireHostStewardSeat
	t.Cleanup(func() { selectHostStewardAgent, acquireHostStewardSeat = oldSelect, oldAcquire })
	selectHostStewardAgent = func(name, _ string, _ int) (*stewardSelection, error) {
		return &stewardSelection{Chosen: stewardCandidate{Name: name, Band: 4}, Explicit: true, Why: "named by the operator"}, nil
	}
	acquired := false
	acquireHostStewardSeat = func(io.Writer, string) (uint64, error) { acquired = true; return 1, nil }
	preflightStewardAgent = func(string, *stewardSession, stewardStartOptions) error {
		return errors.New(`agent launch: refusing to launch "muse" with --yolo`)
	}
	cmd := newStewardStartCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--agent-from-config"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "cannot be launched as the steward") {
		t.Fatalf("err = %v", err)
	}
	if acquired {
		t.Fatal("the seat was claimed for an agent that cannot launch")
	}
}
