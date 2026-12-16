package agentos

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/room"
)

// W1 (S914 a64dc1437815): a heartbeat alone reads "alive, not producing";
// a seat that writes a file in its workspace reads producing.
func TestAgentRosterProgressIsOutputNotHeartbeat(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	idleDir, busyDir := t.TempDir(), t.TempDir()
	joined := time.Now().UTC().Add(-2 * time.Second).Truncate(time.Second)
	beat := time.Now().UTC().Format(time.RFC3339)
	for _, card := range []room.Card{
		{ID: "idle-seat", Nick: "idle-seat", Tool: "codex", Binding: "codex:a", Mode: "interactive", Task: "story a", PID: os.Getpid(), Cwd: idleDir, Joined: joined.Format(time.RFC3339), Updated: beat},
		{ID: "busy-seat", Nick: "busy-seat", Tool: "claude", Binding: "claude:b", Mode: "interactive", Task: "story b", PID: os.Getpid(), Cwd: busyDir, Joined: joined.Format(time.RFC3339), Updated: beat},
	} {
		if err := room.Join(card); err != nil {
			t.Fatal(err)
		}
		id := card.ID
		t.Cleanup(func() { room.Leave(id) })
	}
	if err := os.WriteFile(filepath.Join(busyDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{
		{ID: 1, Title: "quiet", Column: "doing", Lease: &agentsSprintLease{Holder: "quiet-manager", At: time.Now()}},
		{ID: 2, Title: "noted", Column: "doing", Lease: &agentsSprintLease{Holder: "noting-manager", At: time.Now()},
			Thread: []agentsThreadNote{{At: time.Now().Add(-time.Minute), Author: "noting-manager", Kind: "decision", Body: "noting-manager accepted story abc: ok"}}},
	}})

	assignments, err := reconciledAgentRoster()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]agentAssignment{}
	for _, a := range assignments {
		got[a.Agent] = a
	}
	if a := got["idle-seat"]; a.Output != outputNotProducing || !a.LastProgress.IsZero() {
		t.Fatalf("heartbeat-only seat = %#v, want alive, not producing", a)
	}
	if a := got["busy-seat"]; a.Output != outputProducing || a.ProgressKind != "file" {
		t.Fatalf("writing seat = %#v, want producing from a file", a)
	}
	if a := got["quiet-manager"]; a.Output != outputNotProducing {
		t.Fatalf("lease-only manager = %#v, want alive, not producing", a)
	}
	if a := got["noting-manager"]; a.Output != outputProducing || a.ProgressKind != "accepted" {
		t.Fatalf("manager with a card note = %#v, want producing", a)
	}
	if s := summarizeAgentRoster(assignments); s.NotProducing < 2 {
		t.Fatalf("summary = %#v, want the two silent seats counted", s)
	}
}
