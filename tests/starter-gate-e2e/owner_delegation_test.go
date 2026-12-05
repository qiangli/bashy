package startergate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func answeringWorkflow(mutation string) bool {
	return mutation == "answering-on" || mutation == "answering-no-delegation"
}

func (g *gate) approvalStage(t *testing.T) {
	// The product checks ActiveDelegation, but neither its Decision nor the
	// allow output retains the matched grant. A later delegate --json snapshot
	// cannot prove which grant the decision used. Do not reconstruct that link.
	g.evidence.ApprovalDelegationGap = "Product gap: approval decision, stored decision and allow output do not retain the matched delegation (person, agent, kinds, sprints)."
	if g.evidence.Mutation == "no-owner-delegation" {
		g.approvalWithoutOwnerDelegation(t)
		return
	}
	g.approval(t)
}

// Separate mutation path: keep the positive approval steps unchanged.
func (g *gate) approvalWithoutOwnerDelegation(t *testing.T) {
	g.ownerGoCache(t, "c")
	raw := g.must(t, "contractor approval request", capture(g.command(g.ctx, "c", []string{"BASHY_AGENT=fixture-contractor"}, "approve", "request", "--json", "--token", g.approvalToken, "--", "shape", "approve", "starter", g.approvalID), nil))
	var request struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &request); err != nil || request.ID == "" {
		t.Fatalf("approval request: %v %s", err, raw)
	}
	// Both calls use the owner's person-only environment. Revoke before genie
	// attempts the decision, without changing the contractor's director grant.
	g.cli(t, "c", "approve", "delegate", "--to", directorIdentity, "--kind", "approval")
	g.cli(t, "c", "approve", "delegate", "--revoke")
	g.mu.Lock()
	g.approvalScript = fmt.Sprintf("@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction decide() {\n bashy approve allow %s --token %s --reason 'Verified candidate approved for owner' --json\n}\ndecide", request.ID, g.approvalToken)
	g.mu.Unlock()
	work := filepath.Join(g.scratch, "owner-agent-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := g.command(g.ctx, "c", []string{"BASHY_AGENT=" + directorIdentity}, "genie", "--", "Review the verified candidate and answer the pending owner approval through bashy approve. Act on behalf of the owner.")
	cmd.Dir = work
	before := g.modelCalls()
	out := capture(cmd, nil)
	g.evidence.ModelCalls["approval"] = g.modelCalls() - before
	raw = g.cli(t, "c", "approve", "show", request.ID, "--json")
	g.evidence.Decisions["approval"] = raw
	var decision struct {
		State    string          `json:"state"`
		Decision json.RawMessage `json:"decision"`
	}
	if err := json.Unmarshal([]byte(raw), &decision); err != nil {
		t.Fatal(err)
	}
	refusal := strings.Join(g.evidence.ModelToolResults, "\n")
	if g.evidence.ModelCalls["approval"] == 0 || !strings.Contains(refusal, "no delegation from") || !strings.Contains(refusal, "bashy approve delegate --to "+directorIdentity+" --kind approval") {
		t.Fatalf("missing owner-delegation cause and fix: %s %s", refusal, out.detail())
	}
	if decision.State != "pending" || (len(decision.Decision) != 0 && string(decision.Decision) != "null") {
		t.Fatalf("approval was not left pending: %s", raw)
	}
	g.evidence.OwnerDelegationRefusal = refusal
	g.evidence.OwnerApprovalPending = true
	t.Fatal("workflow FAIL: owner's approval delegation revoked; genie refused with cause and fix; approval remains pending")
}
