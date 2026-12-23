package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/agentpty"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/weave"
)

type workerFixture struct {
	b                     remoteBinding
	ops                   workerActions
	run                   remoteWorkerRun
	starts, steers, stops int
}

func workerTest(t *testing.T) *workerFixture {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(key, home)
	}
	for _, key := range []string{"BASHY_HOME", "BASHY_SPRINT_DIR", "BASHY_ROOM_DIR", "BASHY_COORD_DIR", "BASHY_FLEET_DIR", ask.DirEnv} {
		t.Setenv(key, t.TempDir())
	}
	for _, key := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "WEAVE_AGENT", "BASHY_INSTANCE", "BASHY_PRINCIPAL", "BASHY_FLEET_TOKEN", "BASHY_API_KEY"} {
		t.Setenv(key, "")
	}
	f := &workerFixture{b: remoteBinding{Sprint: 7, Repo: t.TempDir(), User: "owner", Relation: "owner", Kind: "worker", Name: "worker-start", Generation: "first", Check: func() error { return nil }}}
	f.run = remoteWorkerRun{agentsQueueItem: agentsQueueItem{ID: 2, WrapperPID: os.Getpid(), State: "working", Created: time.Now().UTC(), Workspace: t.TempDir()}, Register: "abcdef123456"}
	store := todo.RepoStore(f.b.Repo)
	for _, s := range []*issue.Issue{
		{ID: f.run.Register, Title: "Linked worker", Sprint: 7, Weave: 2},
		{ID: "abcdef123457", Title: "Unassigned work", Sprint: 7},
		{ID: "abcdef123458", Title: "Private work", Sprint: 8},
		{ID: "abcdef123450", Title: "Outside text", Reporter: "remote-contractor", Sprint: 7},
		{ID: "abcdef123459", Title: "Reused sprint number", Sprint: 7, SprintID: "different"},
	} {
		if _, err := store.Add(s); err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir string, v any) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "queue.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := agentsSprintRun{Repo: filepath.Base(f.b.Repo), ID: f.run.ID, Queue: "fixture-queue", Born: f.run.Created}
	write(os.Getenv("BASHY_SPRINT_DIR"), sprintWaitQueue{Stories: []*sprintWaitStory{{ID: 7, Column: "doing", Runs: []agentsSprintRun{link}}, {ID: 8, Column: "doing"}}})
	dir := filepath.Join(weave.StateRoot(), link.Queue)
	write(dir, map[string]any{"root": f.b.Repo, "items": []remoteWorkerRun{f.run}})
	f.run.log = filepath.Join(dir, "logs", "issue-2.log")
	if err := os.MkdirAll(filepath.Dir(f.run.log), 0700); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("weave-2-%d", os.Getpid())
	if err := room.Join(room.Card{ID: id, Mode: "weave", PID: os.Getpid(), Cwd: f.run.Workspace, Joined: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { room.Leave(id) })
	f.ops = workerActions{
		launch: func(_ context.Context, b remoteBinding, story, agent string, recheck func() error) (string, error) {
			if err := recheck(); err != nil {
				return "", err
			}
			f.starts++
			if b.Sprint != 7 || story != "abcdef123457" || agent != "stand-in" {
				t.Fatal("unexpected dispatch")
			}
			it, err := store.Resolve(story)
			if err != nil {
				t.Fatal(err)
			}
			it.Weave = 3
			if _, err := store.Save(it); err != nil {
				t.Fatal(err)
			}
			return "3-1", nil
		},
		steer: func(c room.Card, from, text string) (chat.SteerReceipt, error) {
			if c.ID != id || text != "continue" {
				t.Fatal("wrong steer")
			}
			f.steers++
			return chat.SteerReceipt{ID: id, TurnStarted: true}, nil
		},
		stop: func(_ context.Context, got string, approve func(string, string, time.Time) error) error {
			if got != id {
				t.Fatal("wrong session")
			}
			if approve(f.b.Repo, f.run.Register, f.run.Created.Add(time.Second)) == nil || approve(f.b.Repo, "other", f.run.Created) == nil {
				t.Fatal("changed assignment approved")
			}
			if err := approve(f.b.Repo, f.run.Register, f.run.Created); err != nil {
				return err
			}
			f.stops++
			return nil
		},
	}
	return f
}
func (f *workerFixture) call(t *testing.T, action string) (map[string]any, error) {
	t.Helper()
	args := map[string]any{"worker": f.run.handle()}
	if action == "steer" {
		args["text"] = "continue"
	}
	if action == "start" {
		args = map[string]any{"story": "abcdef123457", "agent": "stand-in"}
	}
	result, err := f.ops.run(t.Context(), f.b, action, args)
	if err != nil {
		return nil, err
	}
	return result.(map[string]any), nil
}
func (f *workerFixture) approve(t *testing.T) {
	t.Helper()
	if err := setWorkerApproval(f.b, true); err != nil {
		t.Fatal(err)
	}
}
func (f *workerFixture) refuseOther(t *testing.T, action string) {
	t.Helper()
	other := f.b
	other.Sprint = 8
	args := map[string]any{"worker": f.run.handle()}
	if action == "steer" {
		args["text"] = "continue"
	}
	if got, err := f.ops.run(t.Context(), other, action, args); got != nil || !errors.Is(err, errRemoteWorker) || strings.Contains(err.Error(), f.run.handle()) {
		t.Fatalf("other session disclosed: %v %v", got, err)
	}
}

func TestRemoteSessionAudience(t *testing.T) {
	f := workerTest(t)
	f.approve(t)
	for _, rel := range []string{"", "account", "member"} {
		f.b.Relation = rel
		for _, action := range []string{"start", "status", "output", "steer", "stop"} {
			if _, err := f.call(t, action); err == nil {
				t.Fatal(rel, action)
			}
		}
	}
	if f.starts+f.steers+f.stops != 0 {
		t.Fatal("non-owner mutation")
	}
}
func TestRemoteSessionApproval(t *testing.T) {
	f := workerTest(t)
	for _, action := range []string{"start", "steer", "stop"} {
		if _, err := f.call(t, action); err == nil || !strings.Contains(err.Error(), "bashy approve show") {
			t.Fatalf("expected local approval for %s: %v", action, err)
		}
	}
	pending, err := ask.PendingApprovals()
	if err != nil || len(pending) != 3 {
		t.Fatal("pending", len(pending), err)
	}
	for _, req := range pending {
		if req.Approval.Argv[1] == "steer" {
			if _, err := ask.Decide(req.ID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := f.ops.run(t.Context(), f.b, "steer", map[string]any{"worker": f.run.handle(), "text": "different"}); err == nil {
		t.Fatal("changed request approved")
	}
	if _, err := f.call(t, "steer"); err != nil || f.steers != 1 {
		t.Fatal("exact steer", err)
	}
	if _, err := f.call(t, "steer"); err == nil {
		t.Fatal("single approval replayed")
	}
	for _, cause := range []string{"offer stopped", "sprint closed", "approval withdrawn"} {
		for _, action := range []string{"start", "steer", "stop"} {
			f.approve(t)
			checks := 0
			lastCheck := 2
			if action == "start" {
				lastCheck = 3
			}
			f.b.Check = func() error {
				checks++
				if checks == lastCheck {
					if cause == "approval withdrawn" {
						return setWorkerApproval(f.b, false)
					}
					return errors.New(cause)
				}
				return nil
			}
			if _, err := f.call(t, action); err == nil || checks != lastCheck {
				t.Fatal(cause, action, err, checks)
			}
		}
	}
	if f.starts+f.stops != 0 || f.steers != 1 {
		t.Fatal("ran after revocation")
	}
}
func TestRemoteSessionStart(t *testing.T) {
	f := workerTest(t)
	f.approve(t)
	if _, err := f.ops.run(t.Context(), f.b, "start", map[string]any{"story": "abcdef123458", "agent": "stand-in"}); err == nil {
		t.Fatal("other sprint")
	}
	if _, err := f.ops.run(t.Context(), f.b, "start", map[string]any{"story": "abcdef123459", "agent": "stand-in"}); err == nil {
		t.Fatal("other sprint UUID")
	}
	if _, err := f.ops.run(t.Context(), f.b, "start", map[string]any{"story": "abcdef123450", "agent": "stand-in"}); err == nil {
		t.Fatal("outside text became instructions")
	}
	if got, err := f.call(t, "start"); err != nil || got["worker"] != "3-1" || f.starts != 1 {
		t.Fatal(got, err)
	}
	f.b.Generation = "second"
	if _, err := f.call(t, "stop"); err == nil {
		t.Fatal("grant survived re-offer")
	}
}
func TestRemoteSessionReplay(t *testing.T) {
	f := workerTest(t)
	f.approve(t)
	if _, err := f.call(t, "start"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.call(t, "start"); err == nil || f.starts != 1 {
		t.Fatal("duplicate assignment")
	}
}
func TestRemoteSessionFollow(t *testing.T) {
	f := workerTest(t)
	if err := os.WriteFile(f.run.log, []byte("old\n[weave] launch started at=fixture\n"+strings.Repeat("row\n", 39)+"token=ghp_"+strings.Repeat("x", 36)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := f.call(t, "status")
	if err != nil || got["state"] != "working" {
		t.Fatal(got, err)
	}
	got, err = f.call(t, "output")
	if err != nil {
		t.Fatal(err)
	}
	output := got["output"].(string)
	if strings.Contains(output, "old") || strings.Contains(output, "ghp_") || strings.Count(output, "row") != 39 {
		t.Fatal("output length or redaction")
	}
	f.refuseOther(t, "status")
	f.refuseOther(t, "output")
}
func TestRemoteSessionSteer(t *testing.T) {
	f := workerTest(t)
	f.approve(t)
	got, err := f.call(t, "steer")
	if err != nil || got["delivery"] != "delivered" || f.steers != 1 {
		t.Fatal(got, err)
	}
	f.ops.steer = func(room.Card, string, string) (chat.SteerReceipt, error) {
		return chat.SteerReceipt{}, errors.New("unavailable")
	}
	got, err = f.call(t, "steer")
	if err != nil || got["delivery"] != "refused" || got["reason"] == "" {
		t.Fatal(got, err)
	}
	f.refuseOther(t, "steer")
}
func TestRemoteSessionHeld(t *testing.T) {
	f := workerTest(t)
	f.approve(t)
	f.ops.steer = func(room.Card, string, string) (chat.SteerReceipt, error) {
		return chat.SteerReceipt{}, agentpty.ErrHeldTyping
	}
	got, err := f.call(t, "steer")
	if err != nil || got["delivery"] != "held" || got["reason"] != agentpty.ErrHeldTyping.Error() {
		t.Fatal(got, err)
	}
}
func TestRemoteSessionStop(t *testing.T) {
	f := workerTest(t)
	f.approve(t)
	work := filepath.Join(f.run.Workspace, "work")
	if err := os.WriteFile(work, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := f.call(t, "stop")
	if err != nil || got["state"] != "stopped" || f.stops != 1 {
		t.Fatal(got, err)
	}
	if data, err := os.ReadFile(work); err != nil || string(data) != "keep" {
		t.Fatal("lost work")
	}
	f.refuseOther(t, "stop")
}
