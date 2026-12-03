// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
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
	Stops   int
	Starts  int
	Posts   int
}) {
	t.Helper()
	calls = &struct {
		Stopped *stewardSession
		Force   bool
		Started stewardStartOptions
		Posted  string
		Stops   int
		Starts  int
		Posts   int
	}{}
	oldValidate, oldLive := validateStewardSwitchAgent, switchLiveStewardSession
	oldStop, oldStart, oldPost := switchStopStewardSession, switchStartStewardSession, switchPostToStewardRoom
	t.Cleanup(func() {
		validateStewardSwitchAgent, switchLiveStewardSession = oldValidate, oldLive
		switchStopStewardSession, switchStartStewardSession, switchPostToStewardRoom = oldStop, oldStart, oldPost
	})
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
	switchPostToStewardRoom = func(text string) error {
		calls.Posts++
		calls.Posted = text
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

func TestStewardSwitchHandsNoteOverAndPostsSwitch(t *testing.T) {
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

	out, _, err := runStewardSwitchCmd(t, "new-agent")
	if err != nil {
		t.Fatalf("switch failed: %v", err)
	}
	if calls.Stops != 1 || calls.Stopped == nil || calls.Stopped.Agent != "old-agent" || calls.Force {
		t.Fatalf("handoff stop = stops %d stopped %+v force %v, want one non-force stop of old-agent", calls.Stops, calls.Stopped, calls.Force)
	}
	if calls.Starts != 1 || calls.Started.AgentName != "new-agent" {
		t.Fatalf("successor start = starts %d opt %+v, want one start of new-agent", calls.Starts, calls.Started)
	}
	for _, want := range []string{"old-agent", "new-agent", "note-123"} {
		if !strings.Contains(calls.Posted, want) {
			t.Errorf("room post %q does not mention %q", calls.Posted, want)
		}
	}
	if !strings.Contains(out, "note-123") {
		t.Errorf("switch output does not report the handed-over note:\n%s", out)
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
