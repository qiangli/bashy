package agentos

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/todo"
)

func TestSuperviseFixLimits(t *testing.T) {
	limits := ask.DefaultSupervisionLimits()
	for _, tc := range []struct {
		name, priority, triage string
		depth, used, failed    int
		want                   bool
	}{
		{"boundary", "p1", "fix", 2, 2, 2, true},
		{"urgent", "p0", "fix", 1, 0, 0, true},
		{"priority", "p2", "fix", 2, 2, 2, false},
		{"depth", "p1", "fix", 3, 2, 2, false},
		{"fourth", "p1", "fix", 2, 3, 2, false},
		{"third failure", "p1", "fix", 2, 2, 3, false},
		{"untriaged", "p0", "", 0, 0, 0, false},
		{"park", "p0", "park", 1, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := supervision{todo: &board.Todo{Kind: "bug", Priority: tc.priority, FindingInfo: todo.FindingInfo{Feedback: true, Depth: tc.depth, Triage: tc.triage, FixFailures: tc.failed}}, budget: &rootBudget{reserved: tc.used}}
			if !s.finding() || s.canFix(limits) != tc.want {
				t.Fatal(tc)
			}
		})
	}
}

func TestSuperviseBoundedKinds(t *testing.T) {
	s := supervision{todo: &board.Todo{Kind: "bug", Priority: "p1", FindingInfo: todo.FindingInfo{Triage: "fix"}}, budget: &rootBudget{}}
	limits := ask.DefaultSupervisionLimits()
	if !s.canFix(limits) {
		t.Fatal("bug refused")
	}
	s.todo.Kind = "feature"
	if s.canFix(limits) {
		t.Fatal("default started a feature")
	}
	rules, err := ask.ParseRules([]byte("supervise: {kinds: [bug, feature]}"), "fixture")
	if err != nil || !s.canFix(rules.Supervise) {
		t.Fatalf("owner allow list ignored: %v", err)
	}
}
func TestSuperviseRootBudget(t *testing.T) {
	b := &board.Board{Sprints: []board.Sprint{{ID: 1, UUID: "one", SpecRef: "todo:root", Column: "done"}, {ID: 2, UUID: "two", SpecRef: "todo:child", Column: "done"}},
		Todos: []board.Todo{{ID: "root", SprintID: 1}, {ID: "child", FindingInfo: todo.FindingInfo{Parent: "root", Depth: 1}},
			{ID: "a", Kind: "bug", Status: "todo", Priority: "p1", FindingInfo: todo.FindingInfo{Parent: "root", Depth: 1, Triage: "fix"}},
			{ID: "b", Kind: "bug", Status: "todo", Priority: "p1", FindingInfo: todo.FindingInfo{Parent: "root", Depth: 1, Triage: "fix"}}}}
	p := sandboxPool(t)
	t.Setenv("BASHY_HOME", t.TempDir())
	if err := state.SetAuto(os.Getenv("BASHY_HOME"), true); err != nil {
		t.Fatal(err)
	}
	starts := 0
	d := superviseDeps{pool: func(context.Context) (*agentpool.Pool, error) { return p, nil }, board: func(context.Context) ([]supervision, error) { return supervisionItems(b), nil },
		policy: func() (func(string, bool) (bool, error), error) {
			return func(string, bool) (bool, error) { return true, nil }, nil
		},
		steer: func(string, string) error { starts++; return nil }}
	for range 2 {
		if err := superviseTick(t.Context(), os.Getenv("BASHY_HOME"), d); err != nil {
			t.Fatal(err)
		}
	}
	if starts != 1 {
		t.Fatalf("one slot left, started %d", starts)
	}
}

func TestSuperviseFindingSandbox(t *testing.T) {
	isolateIssueWorkflow(t)
	home := os.Getenv("BASHY_HOME")
	for _, k := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "BASHY_INSTANCE", "WEAVE_AGENT", "BASHY_PRINCIPAL", "BASHY_AGENTIC", "BASHY_SPRINT"} {
		t.Setenv(k, "")
	}
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, home)
	}
	for _, k := range []string{"BASHY_SPRINT_DIR", "BASHY_COORD_DIR"} {
		t.Setenv(k, filepath.Join(home, k))
	}
	t.Setenv("USER", "owner")
	root := t.TempDir()
	t.Chdir(root)
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	st := todo.RepoStore(root)
	// Completed work stays visible to the budget even after its seat is gone.
	done := func(name string, parent *issue.Issue, sprint int64) *issue.Issue {
		t.Helper()
		it, err := todo.Add(st, name, "", "p1", nil, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if parent != nil {
			it.Parent = parent.ID
			it.Depth = parent.Depth + 1
		}
		it.Status = "done"
		it.Sprint = sprint
		if _, err := st.Save(it); err != nil {
			t.Fatal(err)
		}
		return it
	}
	request := done("request", nil, 0)
	deep := done("second", done("first", request, 0), 0)
	full := done("full", nil, 1)
	done("grandchild", done("child", full, 2), 3)
	file := func(name string, parent *issue.Issue) string {
		t.Helper()
		f, err := issue.File(ctx, st, issue.Issue{Text: name, Source: "cli", Reporter: "worker", Kind: issue.KindBug, Ref: "todo:" + parent.ID})
		if err != nil {
			t.Fatal(err)
		}
		return f.ID
	}
	good := file("urgent", request)
	file("low", request)
	file("too deep", deep)
	file("fourth", full)
	failed := file("retry", request)
	p := sandboxPool(t)
	open := func(context.Context) (*agentpool.Pool, error) { return p, nil }
	starts := 0
	d := superviseDeps{board: func(ctx context.Context) ([]supervision, error) { return supervisionBoard(ctx, io.Discard) }, policy: ask.SupervisionGate, pool: open, steer: func(seat, msg string) error {
		if !strings.Contains(msg, "todo:"+good) {
			t.Fatalf("unexpected start %s", msg)
		}
		starts++
		_, err := todo.SetStatus(st, good, "done")
		return err
	}}
	tick := func() {
		t.Helper()
		if err := superviseTick(ctx, home, d); err != nil {
			t.Fatal(err)
		}
	}
	auto := func(on bool) {
		if err := state.SetAuto(home, on); err != nil {
			t.Fatal(err)
		}
	}
	auto(false)
	tick()
	if err := triageTick(ctx, home, nil, nil); err != nil {
		t.Fatal(err)
	}
	auto(true)
	// A blanket grant must not start any pending finding.
	path := filepath.Join(home, "approve-rules.yaml")
	if err := os.WriteFile(path, []byte("rules:\n  - id: all\n    match: {labels: [supervise, todo]}\n    allow: approve\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tick()
	if p.Backend.(*sandboxSeats).n != 0 {
		t.Fatal("untriaged lease")
	}
	triage := func() {
		p.Agents[0].Band = 2
		if err := triageTick(ctx, home, open, func(_ context.Context, _ string, q []triageItem) ([]triageResult, error) {
			var out []triageResult
			for _, it := range q {
				priority := "p1"
				if it.Title == "low" {
					priority = "p2"
				}
				out = append(out, triageResult{Request: it.Request, Outcome: "fix", Priority: priority, Points: 1})
			}
			return out, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	triage()
	for range 3 {
		if _, err := todo.SetStatus(st, failed, "done"); err != nil {
			t.Fatal(err)
		}
		file("retry", request)
		triage()
	}
	leases := p.Backend.(*sandboxSeats).n
	p.Agents[0].Band = 5
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	tick()
	tick()
	it, err := st.Resolve(good)
	if err != nil || it.Status != "done" || it.Depth != 1 || it.Priority != "p1" || starts != 1 {
		t.Fatalf("starts %d item %+v err %v", starts, it, err)
	}
	pending, err := ask.PendingNeeds()
	if err != nil || len(pending) != 1 || !ask.NeedsHuman(pending[0], time.Now()) || pending[0].Approval.Need.Key != "fix-retry:todo:"+failed || len(pending[0].Approval.Options) != 2 {
		t.Fatalf("needs: %+v %v", pending, err)
	}
	if _, err := ask.Decide(pending[0].ID, ask.Decision{Verdict: ask.VerdictDeny}, ask.DecideOpts{Caller: ask.Caller{Human: "owner"}, Via: ask.ViaBoard}); err != nil {
		t.Fatal(err)
	}
	if err := triageTick(ctx, home, nil, nil); err != nil {
		t.Fatal(err)
	}
	tick()
	if needs, err := ask.PendingNeeds(); err != nil || len(needs) != 0 || p.Backend.(*sandboxSeats).n != leases+1 {
		t.Fatal(needs, err, p.Backend)
	}
}

func TestSuperviseKindsFromStore(t *testing.T) {
	isolateIssueWorkflow(t)
	root := t.TempDir()
	t.Chdir(root)
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	st := todo.RepoStore(root)
	for _, kind := range []string{"bug", "feature"} {
		it, err := todo.AddWith(st, kind, "", "p1", nil, "", "", func(it *issue.Issue) { it.Kind = kind; it.Triage = "fix" })
		if err != nil {
			t.Fatal(err)
		}
		items, err := supervisionBoard(t.Context(), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, s := range items {
			if s.todo != nil && s.todo.ID == it.ID {
				found = true
				if s.todo.Kind != kind || s.canFix(ask.DefaultSupervisionLimits()) != (kind == "bug") {
					t.Fatalf("stored %s, loaded %+v", kind, s.todo)
				}
			}
		}
		if !found {
			t.Fatalf("missing %s", it.ID)
		}
	}
}
