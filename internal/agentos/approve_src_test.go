package agentos

import (
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/src"
)

// raiseSrcEdit raises a protected-edit approval through the ask store and
// returns its ID. t.Setenv keeps the store and src home isolated.
func raiseSrcEdit(t *testing.T, argv ...string) string {
	t.Helper()
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	r, err := ask.Raise(ask.ApprovalSpec{Source: ask.SourceConfirm, Argv: argv})
	if err != nil {
		t.Fatalf("Raise: %v", err)
	}
	return r.ID
}

// decide records the PERSON's answer through the human channel. It names the
// channel instead of relying on the test process having no agent identity: under
// an agent harness a bare local Decide is (correctly) the agent's decision.
func decide(t *testing.T, id, verdict string) {
	t.Helper()
	if _, err := ask.Decide(id, ask.Decision{Verdict: verdict}, ask.DecideOpts{Via: ask.ViaHuman}); err != nil {
		t.Fatalf("Decide: %v", err)
	}
}

func TestApproveSrcRefusesWithoutHumanAnswer(t *testing.T) {
	id := raiseSrcEdit(t, "src", "protected-edit", "yoke", "pkg/ask/store.go")
	if _, err := approveSrcRecord("yoke", []string{"pkg/ask/store.go"}, id, ""); err == nil {
		t.Fatal("approved without a recorded human answer (self-approve)")
	} else if !strings.Contains(err.Error(), "cannot self-approve") {
		t.Fatalf("wrong refusal: %v", err)
	}
	if recs, _ := src.ListApprovals("", "yoke"); len(recs) != 0 {
		t.Fatalf("a refusal wrote %d approval record(s)", len(recs))
	}
}

func TestApproveSrcRefusesDeny(t *testing.T) {
	id := raiseSrcEdit(t, "src", "protected-edit", "yoke", "pkg/ask/store.go")
	decide(t, id, ask.VerdictDeny)
	if _, err := approveSrcRecord("yoke", []string{"pkg/ask/store.go"}, id, ""); err == nil {
		t.Fatal("approved on a recorded deny")
	}
}

func TestApproveSrcWritesAfterHumanAllow(t *testing.T) {
	id := raiseSrcEdit(t, "src", "protected-edit", "yoke", "pkg/ask/store.go")
	decide(t, id, ask.VerdictAllow)
	got, err := approveSrcRecord("yoke", []string{"pkg/ask/store.go"}, id, "test")
	if err != nil {
		t.Fatalf("refused a recorded human allow: %v", err)
	}
	recs, err := src.ListApprovals("", "yoke")
	if err != nil || len(recs) != 1 {
		t.Fatalf("approvals = %v, %v", recs, err)
	}
	if recs[0].ID != got || len(recs[0].Paths) != 1 || recs[0].Paths[0] != "pkg/ask/store.go" {
		t.Fatalf("record = %+v", recs[0])
	}
	if recs[0].Approver == "" {
		t.Fatal("record has no approver")
	}
}

func TestApproveSrcRefusesMismatchedEdit(t *testing.T) {
	id := raiseSrcEdit(t, "src", "protected-edit", "yoke", "pkg/ask/store.go")
	decide(t, id, ask.VerdictAllow)
	// An allow for one edit cannot authorize another repo or other paths.
	for _, tc := range []struct {
		repo  string
		paths []string
	}{
		{"yoke", []string{"pkg/policy/x.go"}},
		{"sh", []string{"pkg/ask/store.go"}},
	} {
		if _, err := approveSrcRecord(tc.repo, tc.paths, id, ""); err == nil {
			t.Fatalf("approved mismatched edit %v/%v", tc.repo, tc.paths)
		}
	}
}

func TestApproveSrcRefusesCorePaths(t *testing.T) {
	id := raiseSrcEdit(t, "src", "protected-edit", "yoke", "pkg/src/state.go")
	decide(t, id, ask.VerdictAllow)
	if _, err := approveSrcRecord("yoke", []string{"pkg/src/state.go"}, id, ""); err == nil {
		t.Fatal("approved a core path")
	} else if !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("wrong refusal: %v", err)
	}
}

func TestApproveSrcRefusesSkillOnlyPaths(t *testing.T) {
	id := raiseSrcEdit(t, "src", "protected-edit", "yoke", "pkg/weave/engine.go")
	decide(t, id, ask.VerdictAllow)
	if _, err := approveSrcRecord("yoke", []string{"pkg/weave/engine.go"}, id, ""); err == nil {
		t.Fatal("wrote an approval no merge requires")
	}
}

// An allow decided by an agent process is the agent's, recorded via agent, and
// never authorizes a protected edit: an agent cannot approve its own change by
// running `bashy approve allow`. Sprint 791 attribution fix.
func TestApproveSrcRefusesAnAgentsAllow(t *testing.T) {
	id := raiseSrcEdit(t, "src", "protected-edit", "yoke", "pkg/ask/store.go")
	t.Setenv("BASHY_AGENT", "genie-seat")
	// With no delegation the agent's allow is refused outright; even a
	// delegate's allow is recorded via delegate, which is not a human channel.
	if _, err := ask.Decide(id, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{}); err == nil {
		t.Fatal("an agent with no delegation allowed a protected edit's approval")
	}
	t.Setenv("BASHY_AGENT", "")
	if _, err := ask.SetDelegation(ask.Delegation{To: "genie-seat", Kinds: []string{ask.NeedApproval}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_AGENT", "genie-seat")
	if _, err := ask.Decide(id, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{}); err != nil {
		t.Fatalf("delegate Decide: %v", err)
	}
	if _, err := approveSrcRecord("yoke", []string{"pkg/ask/store.go"}, id, ""); err == nil || !strings.Contains(err.Error(), "cannot self-approve") {
		t.Fatalf("an agent's allow authorized a protected edit: %v", err)
	}
}
