package agentos

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/ladder"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/todo"
)

func TestTriageDuty(t *testing.T) {
	if !slices.ContainsFunc(stewardDuties, func(d stewardDuty) bool { return d.Name == "triage" }) {
		t.Fatal("missing triage duty")
	}
}

func TestTriageDutyProposesDispatchWhenAutoOff(t *testing.T) {
	isolateIssueWorkflow(t)
	for _, k := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "BASHY_INSTANCE", "WEAVE_AGENT", "BASHY_PRINCIPAL", "BASHY_AGENTIC", "BASHY_SPRINT"} {
		t.Setenv(k, "")
	}
	t.Setenv("USER", "owner")
	home := os.Getenv("BASHY_HOME")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	st := todo.RepoStore(t.TempDir())
	ctx := t.Context()
	if _, err := issue.File(ctx, st, issue.Issue{Text: "queued finding", Kind: issue.KindBug, Source: "cli", Reporter: "worker"}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetAuto(home, false); err != nil {
		t.Fatal(err)
	}
	leased := false
	open := func(context.Context) (*agentpool.Pool, error) { leased = true; return sandboxPool(t), nil }
	if err := triageTick(ctx, home, open, nil); err != nil {
		t.Fatal(err)
	}
	if leased {
		t.Fatal("triage leased an agent while automation is off")
	}
	proposals, err := state.Proposals()
	if err != nil {
		t.Fatal(err)
	}
	if len(proposals) != 1 || proposals[0].Action != "dispatch" || proposals[0].Subject != "triage of 1 queued findings" {
		t.Fatalf("proposals = %+v", proposals)
	}
}

func TestTriageTick(t *testing.T) {
	isolateIssueWorkflow(t)
	for _, k := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "BASHY_INSTANCE", "WEAVE_AGENT", "BASHY_PRINCIPAL", "BASHY_AGENTIC", "BASHY_SPRINT"} {
		t.Setenv(k, "")
	}
	t.Setenv("USER", "owner")
	home := os.Getenv("BASHY_HOME")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	st := todo.RepoStore(t.TempDir())
	ctx := t.Context()
	p := sandboxPool(t)
	p.Agents[0].Band = 2
	open := func(context.Context) (*agentpool.Pool, error) { return p, nil }
	ids := map[string]string{}
	file := func(name string) {
		f, err := issue.File(ctx, st, issue.Issue{Text: name, Kind: issue.KindBug, Source: "cli", Reporter: "worker"})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = f.ID
	}
	for _, name := range []string{"park", "fix", "known", "reject"} {
		file(name)
	}
	if err := state.SetAuto(home, false); err != nil {
		t.Fatal(err)
	}
	if err := triageTick(ctx, home, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	released := func(n int) {
		t.Helper()
		sessions, err := p.Sessions()
		if err != nil || len(sessions) != 0 || p.Backend.(*sandboxSeats).n != n {
			t.Fatal(sessions, err, p.Backend)
		}
	}
	brief := func(ctx context.Context, seat string, q []triageItem) ([]triageResult, error) {
		sessions, err := p.Sessions()
		if err != nil || len(sessions) != 1 || sessions[0].ID != seat || sessions[0].Request.Role != "triage" {
			t.Fatal(sessions, err)
		}
		var out []triageResult
		for _, i := range q {
			out = append(out, triageResult{Request: i.Request, Outcome: i.Title, Priority: "p1", Points: 2, Workaround: "use alternate route"})
		}
		return out, nil
	}
	if err := triageTick(ctx, home, open, brief); err != nil {
		t.Fatal(err)
	}
	released(1)
	for name, id := range ids {
		it, err := st.Resolve(id)
		if err != nil || it.Triage != name || it.Sprint != 0 || it.Assignee != "" {
			t.Fatal(name, it, err)
		}
		switch name {
		case "fix":
			if it.Points != 2 || it.Priority != "p1" || it.Status != todo.StatusTodo {
				t.Fatal(it)
			}
		case "known":
			if it.Workaround == "" || it.Status != todo.StatusKnown {
				t.Fatal(it)
			}
		case "park":
			if it.Status != todo.StatusBlocked {
				t.Fatal(it)
			}
		case "reject":
			if it.Status != todo.StatusWontfix || it.Closed == nil {
				t.Fatal(it)
			}
		}
	}
	if needs, err := ask.PendingNeeds(); err != nil || len(needs) != 0 {
		t.Fatal(needs, err)
	}
	if err := triageTick(ctx, home, nil, nil); err != nil {
		t.Fatal(err)
	}
	released(1)
	file("park")
	q, err := triageQueue()
	if err != nil || len(q) != 1 || q[0].id != ids["park"] {
		t.Fatal(q, err)
	}
	if err := triageTick(ctx, home, open, func(context.Context, string, []triageItem) ([]triageResult, error) {
		return nil, context.DeadlineExceeded
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	released(2)
	if err := triageTick(ctx, home, open, func(context.Context, string, []triageItem) ([]triageResult, error) {
		return []triageResult{{Request: q[0].Request, Outcome: "fix"}}, nil
	}); err == nil {
		t.Fatal("accepted fix without priority or size")
	}
	released(3)
	if err := triageTick(ctx, home, open, brief); err != nil {
		t.Fatal(err)
	}
	released(4)
	file("park")
	if err := triageTick(ctx, home, nil, nil); err != nil {
		t.Fatal(err)
	}
}

// The seat that sets priority and points is told what they mean.
func TestTriageBriefDefinesLevelsAndScale(t *testing.T) {
	brief := triageBriefText("/tmp/triage-x")
	for _, want := range []string{todo.PriorityHelp, ladder.PointScaleText(), "/tmp/triage-x", "reply.json"} {
		if !strings.Contains(brief, want) {
			t.Fatalf("triage brief lacks %q: %s", want, brief)
		}
	}
}

// Triage may not hand on points the launcher will refuse.
func TestTriageRefusesPointsOffTheScale(t *testing.T) {
	for _, points := range []int{1, 2, 3, 5, 8} {
		if d := (triageResult{Outcome: "fix", Priority: "p1", Points: points}); !d.valid() {
			t.Fatalf("%d points refused", points)
		}
	}
	for _, points := range []int{0, 4, 6, 13, -1} {
		if d := (triageResult{Outcome: "fix", Priority: "p1", Points: points}); d.valid() {
			t.Fatalf("%d points accepted", points)
		}
	}
	if msg := triageInvalid("fb-1").Error(); !strings.Contains(msg, "fb-1") || !strings.Contains(msg, ladder.PointScaleText()) || !strings.Contains(msg, "p0-p3") {
		t.Fatalf("refusal does not name the scale: %s", msg)
	}
}
