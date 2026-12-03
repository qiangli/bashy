// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/agentmem"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/foreman"
	"github.com/qiangli/yoke/pkg/handoff"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/weave"
)

func execTestSprintCmd(t *testing.T, args ...string) (string, string) {
	t.Helper()
	cmd := newSprintCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("sprint %v failed: %v\nstdout:\n%s\nstderr:\n%s", args, err, out.String(), errOut.String())
	}
	return out.String(), errOut.String()
}

func TestSprintHandoffCheckpointIndexAndBootstrapBrief(t *testing.T) {
	isolateUnifiedInbox(t)
	const (
		mgrA = "sprint-mem-mgr-a"
		mgrB = "sprint-mem-mgr-b"
	)
	for _, name := range []string{mgrA, mgrB} {
		if err := fleet.New().SaveAgent(fleet.Agent{Name: name, Tool: "codex", Model: "gpt5.6-sol"}); err != nil {
			t.Fatal(err)
		}
	}

	execTestSprintCmd(t, "add", "Agent memory sprint", "--primary-goal", "verify conductor memory", "--spec", "docs/plan.md")

	key1, err := agentmem.ParseKey("role:conductor:1")
	if err != nil {
		t.Fatal(err)
	}
	store1, err := agentmem.Open("", key1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store1.AppendNote("run targeted package tests only", mgrA); err != nil {
		t.Fatal(err)
	}

	// `sprint start` prepends Brief(role:conductor:1) when notes exist.
	t.Setenv("WEAVE_CONDUCTOR", mgrA)
	startOut, _ := execTestSprintCmd(t, "start", "1", "--owner", mgrA, "--for", "2h")
	if !strings.HasPrefix(startOut, "## Notes\n\n") || !strings.Contains(startOut, "run targeted package tests only") {
		t.Fatalf("sprint start output missing prepended Brief(role:conductor:1):\n%s", startOut)
	}
	if strings.Index(startOut, "run targeted package tests only") > strings.Index(startOut, "sprint start: sprint #1 started") {
		t.Fatalf("Brief(role:conductor:1) was not prepended ahead of sprint start output:\n%s", startOut)
	}

	// `sprint checkpoint` updates the conductor index with SprintUUID and UpdatedAt.
	execTestSprintCmd(t, "checkpoint", "1", "-m", "M1 and M2 merged; M3 under test")
	idxAfterCheckpoint, err := store1.LoadIndex()
	if err != nil {
		t.Fatal(err)
	}
	if idxAfterCheckpoint.SprintUUID == "" || idxAfterCheckpoint.UpdatedAt.IsZero() {
		t.Fatalf("checkpoint did not update index: %+v", idxAfterCheckpoint)
	}

	// `sprint handoff` writes a Role=role:conductor:1 handoff record and updates LatestHandoff in index.json.
	execTestSprintCmd(t, "handoff", "1", "-m", "M3 implementation complete; next: verify targeted tests")
	idxAfterHandoff, err := store1.LoadIndex()
	if err != nil {
		t.Fatal(err)
	}
	if idxAfterHandoff.LatestHandoff == "" || idxAfterHandoff.SprintUUID != idxAfterCheckpoint.SprintUUID {
		t.Fatalf("handoff did not update index: %+v", idxAfterHandoff)
	}
	rec, err := handoff.Load(filepath.Join(handoff.DefaultDir(), idxAfterHandoff.LatestHandoff+".json"))
	if err != nil {
		t.Fatalf("load sprint handoff record: %v", err)
	}
	if rec.Role != "role:conductor:1" {
		t.Fatalf("sprint handoff Role = %q, want role:conductor:1", rec.Role)
	}
	if !strings.Contains(rec.Continuity, "M3 implementation complete") {
		t.Fatalf("sprint handoff Continuity = %q", rec.Continuity)
	}

	// `sprint take` by a new manager prepends Brief(role:conductor:1): notes + latest handoff + SprintContinuity.
	t.Setenv("WEAVE_CONDUCTOR", mgrB)
	takeOut, _ := execTestSprintCmd(t, "take", "1", "--owner", mgrB)
	if !strings.HasPrefix(takeOut, "## Notes\n\n") {
		t.Fatalf("sprint take output must start with Brief(role:conductor:1):\n%s", takeOut)
	}
	bannerIdx := strings.Index(takeOut, "sprint take: sprint #1:")
	if bannerIdx <= 0 {
		t.Fatalf("sprint take output missing banner:\n%s", takeOut)
	}
	prepended := takeOut[:bannerIdx]
	for _, want := range []string{
		"run targeted package tests only",
		"## Latest handoff",
		"M3 implementation complete; next: verify targeted tests",
		"## Sprint continuity",
	} {
		if !strings.Contains(prepended, want) {
			t.Errorf("prepended take brief missing %q:\n%s", want, prepended)
		}
	}

	// `--json` output stays valid JSON even when Brief(role:conductor:1) is non-empty.
	jsonOut, _ := execTestSprintCmd(t, "take", "1", "--owner", mgrB, "--json")
	var envelope map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &envelope); err != nil {
		t.Fatalf("sprint take --json emitted invalid JSON: %v\n%s", err, jsonOut)
	}
}

func TestStartSprintOwnerFirstTurnPrependsConductorBrief(t *testing.T) {
	isolateUnifiedInbox(t)
	oldRun, oldLoad, oldTell, oldStop := runSprintOwnerForeman, loadSprintOwnerState, sendSprintOwnerTell, stopSprintOwnerForeman
	oldControl, oldTransport, oldSupported := waitSprintOwnerControl, waitSprintOwnerTransport, sprintOwnerControlSupported
	t.Cleanup(func() {
		runSprintOwnerForeman, loadSprintOwnerState = oldRun, oldLoad
		sendSprintOwnerTell, stopSprintOwnerForeman = oldTell, oldStop
		waitSprintOwnerControl, waitSprintOwnerTransport = oldControl, oldTransport
		sprintOwnerControlSupported = oldSupported
	})

	const mgr = "assigned-sprint-manager"
	if err := fleet.New().SaveAgent(fleet.Agent{Name: mgr, Tool: "codex", Model: "gpt5.6-sol"}); err != nil {
		t.Fatal(err)
	}

	execTestSprintCmd(t, "add", "Assigned manager sprint", "--primary-goal", "verify first turn brief", "--spec", "docs/plan.md")
	t.Setenv("WEAVE_CONDUCTOR", mgr)
	execTestSprintCmd(t, "take", "1", "--owner", mgr)
	execTestSprintCmd(t, "checkpoint", "1", "-m", "live card continuity from checkpoint")

	key, _ := agentmem.ParseKey("role:conductor:1")
	store, err := agentmem.Open("", key)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendNote("standing note for conductor 1", mgr); err != nil {
		t.Fatal(err)
	}

	live := false
	sprintOwnerControlSupported = func() bool { return true }
	loadSprintOwnerState = func(string) (foreman.State, error) {
		if live {
			return foreman.State{Agent: mgr}, nil
		}
		return foreman.State{}, os.ErrNotExist
	}
	runSprintOwnerForeman = func(context.Context, string, weave.SprintOwnerRequest) error {
		live = true
		return nil
	}
	waitSprintOwnerControl = func(context.Context, string, time.Duration) error { return nil }
	var delivered []string
	sendSprintOwnerTell = func(_ string, brief string) (foreman.Ack, error) {
		delivered = append(delivered, brief)
		return foreman.Ack{OK: true, Accepted: true}, nil
	}
	waitSprintOwnerTransport = func(context.Context, string, string, time.Duration) (room.OwnerTransport, error) {
		return room.TransportManaged, nil
	}
	stopSprintOwnerForeman = func(string) error { return nil }

	// First turn (!reused): Brief(role:conductor:1) with card continuity as SprintContinuity is prepended.
	sess, err := startSprintOwner(context.Background(), weave.SprintOwnerRequest{
		Sprint: 1, Owner: mgr, Brief: "execute the sprint plan",
	})
	if err != nil {
		t.Fatalf("first turn startSprintOwner: %v", err)
	}
	if sess.Reused || len(delivered) != 1 {
		t.Fatalf("first turn = %+v, delivered=%d", sess, len(delivered))
	}
	first := delivered[0]
	if !strings.HasPrefix(first, "## Notes\n\n") || !strings.HasSuffix(first, "execute the sprint plan") {
		t.Fatalf("unexpected first-turn payload:\n%s", first)
	}
	for _, want := range []string{
		"standing note for conductor 1",
		"## Sprint continuity",
		"live card continuity from checkpoint",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("first-turn brief missing %q:\n%s", want, first)
		}
	}

	// Subsequent turn on an already-running session (reused): not re-prepended.
	sess2, err := startSprintOwner(context.Background(), weave.SprintOwnerRequest{
		Sprint: 1, Owner: mgr, Brief: "follow-up instruction",
	})
	if err != nil {
		t.Fatalf("reused startSprintOwner: %v", err)
	}
	if !sess2.Reused || len(delivered) != 2 || delivered[1] != "follow-up instruction" {
		t.Fatalf("reused turn = %+v, delivered[1]=%q", sess2, delivered[1])
	}
}
