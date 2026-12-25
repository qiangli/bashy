package agentos

import (
	"bytes"
	"context"
	"fmt"
	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/weave"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Both seats run the real sprint verbs. Only the judgments and delivery
// transport are scripted. No host readings or vendor executables are used.
func TestSuperviseSandbox(t *testing.T) {
	home := t.TempDir()
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "BASHY_PRINCIPAL", "WEAVE_AGENT", "BASHY_INSTANCE", "BASHY_AGENTIC"} {
		t.Setenv(key, "")
	}
	for _, key := range []string{"HOME", "USERPROFILE", "BASHY_HOME"} {
		t.Setenv(key, home)
	}
	for _, key := range []string{"BASHY_SPRINT_DIR", "BASHY_COORD_DIR", "BASHY_ROOM_DIR", "BASHY_TODO_DIR", ask.DirEnv} {
		t.Setenv(key, filepath.Join(home, key))
	}
	t.Setenv("USER", "owner")
	t.Setenv("BASHY_SPRINT_ANNOUNCE", "0")
	root := t.TempDir()
	t.Chdir(root)
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Sandbox")
	git("config", "user.email", "fake@example.invalid")
	p := sandboxPool(t)
	open := func(context.Context) (*agentpool.Pool, error) { return p, nil }
	for i := 1; i <= 2; i++ {
		id := fmt.Sprintf("seat-%d", i)
		if err := fleet.New().SaveAgent(fleet.Agent{Name: id, Tool: "claude", Model: "opus5"}); err != nil {
			t.Fatal(err)
		}
		if err := room.Join(room.Card{ID: id, Nick: id, PID: os.Getpid(), Mode: "interactive", Caps: []string{"steer-inbox:chat-steer-" + id}}); err != nil {
			t.Fatal(err)
		}
		defer room.Leave(id)
	}
	run := func(args ...string) string {
		t.Helper()
		c := weave.NewSprintCmd(weave.WithSprintPool(open))
		var out bytes.Buffer
		c.SetArgs(args)
		c.SetOut(&out)
		c.SetErr(&out)
		if err := c.Execute(); err != nil {
			return "ERROR " + err.Error() + " " + out.String()
		}
		return out.String()
	}
	must := func(args ...string) string {
		t.Helper()
		out := run(args...)
		if strings.HasPrefix(out, "ERROR") {
			t.Fatalf("%v: %.600s", args, out)
		}
		return out
	}
	t.Setenv("WEAVE_CONDUCTOR", "seat-1")
	must("add", "sandbox", "--primary-goal", "exercise pool", "--spec", "fixture.md")
	must("add", "untouched")
	store := todo.RepoStore(root)
	it, err := todo.Add(store, "work", "", "p0", nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	it.Sprint = 1
	if _, err = store.Save(it); err != nil {
		t.Fatal(err)
	}
	if _, err = todo.Prepare(store, it.ID, "seat-1"); err != nil {
		t.Fatal(err)
	}
	must("track", "1")
	items, err := supervisionBoard(t.Context(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var key string
	for _, s := range items {
		if s.Sprint == 1 {
			key = s.Item
		}
	}
	if key == "" {
		t.Fatalf("missing card: %+v", items)
	}
	r, err := ask.RaiseNeed(ask.NeedSpec{Kind: ask.NeedApproval, Key: "supervise:" + key, Title: "Supervise " + key + "?"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ask.Decide(r.ID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Caller: ask.Caller{Human: "owner"}, Via: ask.ViaBoard}); err != nil {
		t.Fatal(err)
	}
	var prompts []string
	d := superviseDeps{board: func(ctx context.Context) ([]supervision, error) { return supervisionBoard(ctx, io.Discard) }, policy: ask.SupervisionGate, pool: open, steer: func(id, text string) error { prompts = append(prompts, text); return nil }}
	var mailbox []string
	d.owner = "owner@example.invalid"
	attempts := 0
	d.mail = func(_ context.Context, to, k, body string) error {
		if to != d.owner || k != key {
			t.Fatal("misdirected mail")
		}
		attempts++
		if attempts == 1 {
			return fmt.Errorf("offline")
		}
		mailbox = append(mailbox, body)
		return nil
	}
	tick := func() {
		t.Helper()
		if err := superviseTick(t.Context(), home, d); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	if len(prompts) != 1 || !strings.Contains(prompts[0], key) {
		t.Fatalf("dispatch %q", prompts)
	}
	question := []string{"supervise", "1", "--question", "Allow the scope exception?", "--recommend", "no", "--timeout", "1ms"}
	if out := run(question...); !strings.Contains(out, "deadline exceeded") {
		t.Fatalf("expected owner wait: %.350s", out)
	}
	pending, err := ask.PendingNeeds()
	if err != nil || len(pending) != 1 || !ask.NeedsHuman(pending[0], time.Now()) {
		t.Fatalf("owner needs: %v %v", pending, err)
	}
	tick()
	if len(prompts) != 1 {
		t.Fatal("restarted pending seat")
	}
	if _, err = ask.Decide(pending[0].ID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Caller: ask.Caller{Human: "owner"}, Via: ask.ViaBoard}); err != nil {
		t.Fatal(err)
	}
	if result := must(question...); !strings.Contains(result, "allow") {
		t.Fatalf("no answer: %s", result)
	}
	args := []string{"supervise", "1", "--trims", "removed duplicate", "--estimate", "5m from comparable run", "--brief", "deliver fixture", "--timeout", "1ms"}
	for _, pair := range [][2]string{{"--judge", "seat-1"}, {"--tests", "unit"}, {"--max", "6h"}} {
		if got := run(args...); !strings.HasPrefix(got, "ERROR") || !strings.Contains(strings.SplitN(got, "\n", 2)[0], pair[0]) {
			t.Fatalf("missing %s: %.150s", pair[0], got)
		}
		args = append(args, pair[:]...)
	}
	out := run(args...)
	if !strings.Contains(out, "timeout") {
		t.Fatalf("expected handback wait: %.500s", out)
	}
	dispatchCard := must("show", "1", "--json")
	if strings.Count(dispatchCard, "Judge: seat-1. Tests: unit. Hard stop: 6h0m0s.") < 2 || !strings.Contains(dispatchCard, `"supervision"`) {
		t.Fatalf("missing decision or handoff: %s", dispatchCard)
	}
	t.Setenv("WEAVE_CONDUCTOR", "seat-2")
	must("take", "1", "--owner", "seat-2")
	must("claim", "1", it.ID, "--owner", "seat-2")
	must("submit", "1", it.ID, "--as", "seat-2", "-m", "targeted test passes")
	must("handoff", "1", "--to", "seat-1", "-m", "ready for review")
	t.Setenv("WEAVE_CONDUCTOR", "seat-1")
	must("supervise", "1", "--resume", "--timeout", "100ms")
	must("comment", "1", "--kind", "review", "-m", "low risk, checked targeted assertions")
	if err := fleet.New().SaveAgent(fleet.Agent{Name: "review-b", Tool: "codex", Model: "gpt-5.5"}); err != nil {
		t.Fatal(err)
	}
	reviewSeatID := room.AgentClaimID("review-b")
	if err := room.Join(room.Card{ID: reviewSeatID, Nick: "review-b", Tool: "codex", Model: "gpt-5.5", PID: os.Getpid(), Mode: "interactive", Caps: []string{room.CapInboxDelivery}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEAVE_CONDUCTOR", "review-b")
	must("review-result", "1", "--story", it.ID, "--verdict", "approve")
	room.Leave(reviewSeatID)
	t.Setenv("WEAVE_CONDUCTOR", "seat-1")
	must("accept", "1", it.ID, "--no-rating", "-m", "checked assertions")
	git("add", "docs/todo")
	git("commit", "-qm", "record review")
	must("end", "1", "--no-scorecard")
	tick()
	if attempts != 0 {
		t.Fatal("reported before cleanup")
	}
	for range 2 {
		must("supervise", "1", "--cleanup", "Cleanup complete. Delivered fixture. Gaps and decisions none.", "--follow-up", "add another example")
	}
	personal, err := todo.UserStore(todo.DefaultOwner)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := personal.List(); err != nil || len(rows) != 1 {
		t.Fatalf("follow-ups %d %v", len(rows), err)
	}
	if err := superviseTick(t.Context(), home, d); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("mail failure: %v", err)
	}
	seats, err := p.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	for _, seat := range seats {
		if seat.Lease != "" {
			t.Fatal("lease retained after cleanup")
		}
	}
	tick()
	tick()
	rows, err := state.ReadAutoLog(home)
	if err != nil {
		t.Fatal(err)
	}
	var today []string
	for _, r := range rows {
		if r.Source == "supervise" && r.Result == "report" {
			today = append(today, r.Detail)
		}
	}
	if len(today) != 1 || len(mailbox) != 1 || today[0] != mailbox[0] || !strings.Contains(today[0], "5m from comparable") || !strings.Contains(today[0], "Delivered fixture") {
		t.Fatalf("Today %v mail %v", today, mailbox)
	}
	card := must("show", "1", "--json")
	for _, want := range []string{"removed duplicate", "5m from comparable", "seat-2", "low risk", "accepted", "Cleanup complete", "done"} {
		if !strings.Contains(card, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.Contains(must("show", "2", "--json"), `"column": "backlog"`) {
		t.Fatal("touched unapproved sprint")
	}
}

func TestSuperviseMailReplay(t *testing.T) {
	sent := 0
	run := func(args ...string) ([]byte, error) {
		if args[0] != "google" || args[2] != "account=owner@example.invalid" {
			t.Fatal(args)
		}
		switch args[1] {
		case "gmail-list":
			if sent > 0 {
				return []byte(`{"messages":[{"id":"delivered"}]}`), nil
			}
			return []byte("{}"), nil
		case "gmail-send":
			if args[3] != "to=owner@example.invalid" || args[5] != "body=fixture" {
				t.Fatal(args)
			}
			sent++
			return []byte(`{"id":"delivered"}`), nil
		}
		t.Fatal(args)
		return nil, nil
	}
	for range 2 {
		if err := sendSupervisorNotice("owner@example.invalid", "sprint:fixture", "fixture", run); err != nil {
			t.Fatal(err)
		}
	}
	if sent != 1 {
		t.Fatal(sent)
	}
}
