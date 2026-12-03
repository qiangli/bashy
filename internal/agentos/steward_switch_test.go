// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/meet"
)

// stubStewardSwitchSeams replaces the switch seams and restores them on cleanup.
// Validation is left real unless the caller stubs validateStewardSwitchAgent.
func stubStewardSwitchSeams(t *testing.T) (calls *struct {
	Stopped *stewardSession
	Force   bool
	Started stewardStartOptions
	Posted  string
	Room    string
	Stops   int
	Starts  int
	Posts   int
	Control *stewardControlRequest
}) {
	t.Helper()
	calls = &struct {
		Stopped *stewardSession
		Force   bool
		Started stewardStartOptions
		Posted  string
		Room    string
		Stops   int
		Starts  int
		Posts   int
		Control *stewardControlRequest
	}{}
	oldValidate, oldLive := validateStewardSwitchAgent, switchLiveStewardSession
	oldStop, oldStart, oldPost := switchStopStewardSession, switchStartStewardSession, switchPostToStewardRoom
	oldCtl, oldWait := switchPostControl, switchWaitControl
	t.Cleanup(func() {
		validateStewardSwitchAgent, switchLiveStewardSession = oldValidate, oldLive
		switchStopStewardSession, switchStartStewardSession, switchPostToStewardRoom = oldStop, oldStart, oldPost
		switchPostControl, switchWaitControl = oldCtl, oldWait
	})
	switchPostControl = func(req *stewardControlRequest) error {
		req.ID = "ctl-1"
		calls.Control = req
		return nil
	}
	switchWaitControl = func(id string, _ int, _, _ time.Duration) (*stewardControlResult, error) {
		return &stewardControlResult{ID: id, Action: stewardControlSwitch, OK: true, Agent: calls.Control.Agent,
			Previous: "old-agent", NoteWritten: true, NoteID: "note-123", NoteBy: "agent"}, nil
	}
	switchLiveStewardSession = func() (*stewardSession, bool, error) { return nil, false, nil }
	switchStopStewardSession = func(_ io.Writer, sess *stewardSession, _ time.Duration, force bool) (*stewardStopOutcome, error) {
		calls.Stops++
		calls.Stopped, calls.Force = sess, force
		return &stewardStopOutcome{Agent: sess.Agent, NoteWritten: true, NoteID: "note-123", NoteBy: "agent", NoteDetail: "resume the gate work"}, nil
	}
	switchStartStewardSession = func(_ context.Context, _, _ io.Writer, opt stewardStartOptions) error {
		calls.Starts++
		calls.Started = opt
		return nil
	}
	switchPostToStewardRoom = func(room, text string) error {
		calls.Posts++
		calls.Posted, calls.Room = text, room
		return nil
	}
	return calls
}

func runStewardSwitchCmd(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := newStewardSwitchCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), errBuf.String(), err
}

func TestStewardSwitchRefusesUnknownAgent(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "steward", Topic: "Steward", Agent: "old-agent"},
	})
	calls := stubStewardSwitchSeams(t)
	// Validation stays real: this name is in no fleet catalog.
	_, _, err := runStewardSwitchCmd(t, "definitely-not-a-real-agent-xyz")
	if err == nil || !strings.Contains(err.Error(), "steward switch:") {
		t.Fatalf("unknown agent switch = %v, want a steward switch refusal", err)
	}
	if calls.Stops != 0 || calls.Starts != 0 || calls.Posts != 0 {
		t.Fatalf("unknown agent caused side effects: stops=%d starts=%d posts=%d", calls.Stops, calls.Starts, calls.Posts)
	}
	agent, err := configuredStewardAgent()
	if err != nil {
		t.Fatal(err)
	}
	if agent != "old-agent" {
		t.Fatalf("rooms.json steward.agent = %q after refused switch, want unchanged old-agent", agent)
	}
}

// REGRESSION (sprint 776 real-agent test): a switch stopped the incumbent and
// released the seat, so the successor needed a fresh attended claim and a
// switch asked for from chat never finished. With a steward running, the
// switch is now a request to the running supervisor: no stop, no start, no
// seat change here.
func TestStewardSwitchHandsOverInPlaceThroughTheSupervisor(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "ops", Topic: "Ops", Agent: "ops-agent"},
		{Name: "steward", Topic: "Steward", Agent: "old-agent"},
	})
	calls := stubStewardSwitchSeams(t)
	validateStewardSwitchAgent = func(name string) (string, error) { return name, nil }
	switchLiveStewardSession = func() (*stewardSession, bool, error) {
		return &stewardSession{Agent: "old-agent", SupervisorPID: 4242}, false, nil
	}

	out, _, err := runStewardSwitchCmd(t, "new-agent", "--reply-room", "dm-zoe-steward")
	if err != nil {
		t.Fatalf("switch failed: %v", err)
	}
	if calls.Stops != 0 || calls.Starts != 0 {
		t.Fatalf("stops=%d starts=%d, want the supervisor to hand over in place", calls.Stops, calls.Starts)
	}
	if calls.Control == nil || calls.Control.Action != stewardControlSwitch ||
		calls.Control.Agent != "new-agent" || calls.Control.ReplyRoom != "dm-zoe-steward" {
		t.Fatalf("control request = %+v, want switch to new-agent replying to dm-zoe-steward", calls.Control)
	}
	if calls.Posts != 0 {
		t.Fatalf("the CLI posted %d times; the supervisor posts the outcome", calls.Posts)
	}
	if !strings.Contains(out, "old-agent → new-agent") || !strings.Contains(out, "note-123") {
		t.Errorf("switch output:\n%s", out)
	}
	if agent, err := configuredStewardAgent(); err != nil || agent != "new-agent" {
		t.Fatalf("steward.agent = %q, %v; want new-agent after a successful switch", agent, err)
	}
}

// A refused switch (here: the supervisor reports the successor cannot be
// launched) leaves steward.agent unchanged, and is not re-posted by the CLI:
// the supervisor already told both rooms.
func TestStewardSwitchRefusedKeepsSettingAndIsPostedOnce(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "steward", Topic: "Steward", Agent: "old-agent"},
	})
	calls := stubStewardSwitchSeams(t)
	validateStewardSwitchAgent = func(name string) (string, error) { return name, nil }
	switchLiveStewardSession = func() (*stewardSession, bool, error) {
		return &stewardSession{Agent: "old-agent", SupervisorPID: 4242}, false, nil
	}
	switchWaitControl = func(id string, _ int, _, _ time.Duration) (*stewardControlResult, error) {
		return &stewardControlResult{ID: id, OK: false, Error: "muse cannot be launched, so old-agent stays on"}, nil
	}
	_, _, err := runStewardSwitchCmd(t, "muse", "--reply-room", "dm-zoe-steward")
	if err == nil || !strings.Contains(err.Error(), "stays on") {
		t.Fatalf("err = %v", err)
	}
	if calls.Posts != 0 {
		t.Fatalf("posted %d times, want 0 (the supervisor posted)", calls.Posts)
	}
	if agent, _ := configuredStewardAgent(); agent != "old-agent" {
		t.Fatalf("steward.agent = %q after a refused switch, want old-agent", agent)
	}
}

// With no steward running, a failure from a chat request is posted to the
// room it came from.
func TestStewardSwitchFailureFromChatIsPostedThere(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "steward", Topic: "Steward", Agent: "old-agent"},
	})
	calls := stubStewardSwitchSeams(t)
	validateStewardSwitchAgent = func(name string) (string, error) { return name, nil }
	switchStartStewardSession = func(context.Context, io.Writer, io.Writer, stewardStartOptions) error {
		return errors.New("the seat must be acquired first")
	}
	if _, _, err := runStewardSwitchCmd(t, "new-agent", "--reply-room", "dm-zoe-steward"); err == nil {
		t.Fatal("want the start failure")
	}
	if calls.Posts != 1 || calls.Room != "dm-zoe-steward" || !strings.Contains(calls.Posted, "seat must be acquired") {
		t.Fatalf("posts=%d room=%q text=%q", calls.Posts, calls.Room, calls.Posted)
	}
}

func TestStewardSwitchPersistsStewardAgentSetting(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	writeTestRoomsJSON(t, meetDir, []meet.PermanentRoomConfig{
		{Name: "ops", Topic: "Ops", Agent: "ops-agent"},
		{Name: "steward", Topic: "Steward", Agent: "old-agent", Band: 4},
	})
	calls := stubStewardSwitchSeams(t)
	validateStewardSwitchAgent = func(name string) (string, error) { return name, nil }

	if _, _, err := runStewardSwitchCmd(t, "new-agent"); err != nil {
		t.Fatalf("switch failed: %v", err)
	}
	if calls.Starts != 1 {
		t.Fatalf("starts = %d, want the successor started once", calls.Starts)
	}
	// The persisted override reads back through meet's own reader, which
	// decodes rooms.json with DisallowUnknownFields.
	rooms, err := meet.ConfiguredPermanentRooms()
	if err != nil {
		t.Fatalf("persisted rooms.json does not round-trip through meet: %v", err)
	}
	var stewardRoom, opsRoom *meet.PermanentRoomConfig
	for i := range rooms {
		switch rooms[i].Name {
		case "steward":
			stewardRoom = &rooms[i]
		case "ops":
			opsRoom = &rooms[i]
		}
	}
	if stewardRoom == nil || stewardRoom.Agent != "new-agent" {
		t.Fatalf("persisted steward room = %+v, want agent new-agent", stewardRoom)
	}
	if opsRoom == nil || opsRoom.Agent != "ops-agent" {
		t.Fatalf("unrelated room was disturbed: %+v", opsRoom)
	}
	raw, err := os.ReadFile(filepath.Join(meetDir, "rooms.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"new-agent"`) {
		t.Fatalf("rooms.json on disk does not name the new agent:\n%s", raw)
	}
}

func TestStewardSwitchIsMounted(t *testing.T) {
	cmd := stewardTestCommand(t)
	for _, c := range cmd.Commands() {
		if c.Name() == "switch" {
			return
		}
	}
	t.Error("`bashy steward` does not offer the `switch` verb")
}
