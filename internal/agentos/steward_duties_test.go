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
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/chat"
)

func TestStewardDutySchedule(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	duties := []stewardDuty{
		{Name: "first", Interval: time.Minute, Timeout: time.Second},
		{Name: "later", Interval: time.Hour, Timeout: time.Second},
		{Name: "second", Interval: time.Minute, Timeout: time.Second},
	}
	var journal bytes.Buffer
	schedule := newStewardDutySchedule(duties, func() time.Time { return now }, func(_ context.Context, duty stewardDuty) int {
		if duty.Name == "first" {
			return 7
		}
		return 0
	})
	encoder := json.NewEncoder(&journal)
	check := func() {
		t.Helper()
		if err := schedule.check(t.Context(), encoder); err != nil {
			t.Fatal(err)
		}
	}
	check()
	if journal.Len() != 0 {
		t.Fatal("duties ran before their first interval")
	}
	now = now.Add(time.Minute)
	check()
	now = now.Add(20 * time.Minute) // resume after missing twenty intervals
	check()
	check() // the same wake time must not trigger further catch-up
	decoder := json.NewDecoder(&journal)
	for _, name := range []string{"first", "second", "first", "second"} {
		var run stewardDutyRun
		if err := decoder.Decode(&run); err != nil {
			t.Fatal(err)
		}
		wantStatus := 0
		if name == "first" {
			wantStatus = 7
		}
		if run.Name != name || run.ExitStatus != wantStatus || run.TimedOut {
			t.Fatalf("run = %+v, want %s with status %d", run, name, wantStatus)
		}
	}
	if decoder.More() {
		t.Fatal("unexpected duty run")
	}
}

// S885.1 (2): a failed duty keeps its error text in the journal, where
// `steward duties` shows it; a successful one records none.
func TestStewardDutyJournalKeepsFailureText(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	duties := []stewardDuty{
		{Name: "bad", Interval: time.Minute, Timeout: time.Second},
		{Name: "good", Interval: time.Minute, Timeout: time.Second},
	}
	out := &dutyOutputTail{w: io.Discard}
	io.WriteString(out, "stale text from before the run\n")
	schedule := newStewardDutySchedule(duties, func() time.Time { return now }, func(_ context.Context, duty stewardDuty) int {
		if duty.Name == "bad" {
			io.WriteString(out, "steward supervise: 3 of 123 store(s) not read\n")
			return 1
		}
		io.WriteString(out, "noise\n")
		return 0
	})
	schedule.output = out.take
	var journal bytes.Buffer
	now = now.Add(time.Minute)
	if err := schedule.check(t.Context(), json.NewEncoder(&journal)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "duty-runs.jsonl"), journal.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := newStewardDutiesCmd()
	cmd.Flags().String("dir", dir, "")
	var shown bytes.Buffer
	cmd.SetOut(&shown)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	want := "bad  2026-12-07T00:01:00Z  exit=1  timed_out=false\n  error: steward supervise: 3 of 123 store(s) not read\ngood  2026-12-07T00:01:00Z  exit=0  timed_out=false\n"
	if shown.String() != want {
		t.Fatalf("steward duties =\n%s\nwant\n%s", shown.String(), want)
	}
}

func TestStewardDutyTimeoutKeepsHeartbeatRunning(t *testing.T) {
	hermeticStewardEnv(t)
	oldDuties, oldRunner, oldPoll := stewardDuties, executeStewardDuty, stewardDutyPoll
	oldChat, oldHeartbeat, oldHeartbeatPoll := startStewardChat, heartbeatHostStewardSeat, stewardHeartbeatPoll
	t.Cleanup(func() {
		stewardDuties, executeStewardDuty, stewardDutyPoll = oldDuties, oldRunner, oldPoll
		startStewardChat, heartbeatHostStewardSeat, stewardHeartbeatPoll = oldChat, oldHeartbeat, oldHeartbeatPoll
	})
	stewardDutyPoll, stewardHeartbeatPoll = time.Millisecond, time.Millisecond
	stewardDuties = []stewardDuty{
		{Name: "hung", Interval: time.Millisecond, Timeout: 250 * time.Millisecond},
		{Name: "next", Interval: time.Millisecond, Timeout: time.Second},
	}
	next, heartbeatDuringRun := make(chan struct{}, 1), make(chan struct{}, 1)
	hung := make(chan struct{}, 1)
	executeStewardDuty = func(ctx context.Context, duty stewardDuty) int {
		if duty.Name == "hung" {
			hung <- struct{}{}
			<-ctx.Done()
			<-hung
			return -1
		}
		select {
		case next <- struct{}{}:
		default:
		}
		return 0
	}
	startStewardChat = func(context.Context, string, chat.SessionOptions) (stewardChatSession, error) {
		return &fakeStewardChatSession{live: true}, nil
	}
	heartbeatHostStewardSeat = func(uint64) error {
		if len(hung) != 0 {
			select {
			case heartbeatDuringRun <- struct{}{}:
			default:
			}
		}
		return nil
	}
	if err := saveStewardSession(&stewardSession{Agent: "duty-test", Topic: "role:steward", SeatHeld: true, Epoch: 7}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runStewardSupervisor(ctx, io.Discard, stewardStartOptions{KeepSeat: true, NoNote: true})
	}()
	select {
	case <-next:
	case <-ctx.Done():
		t.Error("the next duty never ran")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(heartbeatDuringRun) == 0 {
		t.Error("no heartbeat while the duty was running")
	}
	dir, err := stewardStateDir()
	if err != nil {
		t.Fatal(err)
	}
	journal, err := os.Open(filepath.Join(dir, "duty-runs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	decoder := json.NewDecoder(journal)
	var first, second stewardDutyRun
	if err := decoder.Decode(&first); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(&second); err != nil {
		t.Fatal(err)
	}
	if first.Name != "hung" || !first.TimedOut || first.ExitStatus != -1 || second.Name != "next" || second.ExitStatus != 0 {
		t.Fatalf("unexpected journal runs: %+v then %+v", first, second)
	}
}

func TestStewardDutyCommand(t *testing.T) {
	const helperMode = "BASHY_TEST_STEWARD_DUTY"
	switch os.Getenv(helperMode) {
	case "exit":
		os.Exit(7)
	case "hang":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	duty := stewardDuty{
		Command: []string{"-test.run=^TestStewardDutyCommand$"},
		Effects: []string{atlas.EffRead},
	}
	t.Setenv(helperMode, "exit")
	if status := runStewardDuty(t.Context(), duty); status != 7 {
		t.Fatalf("exit status = %d, want 7", status)
	}
	changing := duty
	changing.Effects = []string{"write"}
	if status := runStewardDuty(t.Context(), changing); status != -1 {
		t.Fatalf("changing duty was launched, status = %d", status)
	}
	t.Setenv(helperMode, "hang")
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if status := runStewardDuty(ctx, duty); status == 0 || ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("hung subprocess returned status %d with context error %v", status, ctx.Err())
	}
}

func TestStewardGaugeRefreshDuty(t *testing.T) {
	for _, d := range stewardDuties {
		if d.Name == "gauges" && d.Interval > 0 && d.Timeout > 0 {
			return
		}
	}
	t.Fatal("no periodic gauge refresh")
}
