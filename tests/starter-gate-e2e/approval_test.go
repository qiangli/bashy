package startergate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/shape"
)

// The lifecycle is the product's shape service. Its verifier runs the actual
// starter DAG and conform contracts; the fixture activator publishes that exact
// verified binary to the served tree. Neither can manufacture a passing verdict.
type candidateVerifier struct {
	g *gate
	t *testing.T
}

func (v candidateVerifier) Verify(ctx context.Context, r shape.VerifyRequest) (shape.Verdict, error) {
	for _, path := range []string{v.g.starter.BaseContract, v.g.starter.ChangeContract} {
		trusted, err := os.ReadFile(filepath.Join(v.g.appDir, path))
		if err != nil {
			return shape.Verdict{}, err
		}
		candidate, err := os.ReadFile(filepath.Join(r.CandidateDir, path))
		if err != nil {
			return shape.Verdict{}, err
		}
		if !bytes.Equal(trusted, candidate) {
			return shape.Verdict{}, fmt.Errorf("candidate changed trusted contract %s", path)
		}
	}
	v.g.buildApp(v.t, r.CandidateDir)
	pass := v.g.judge(v.t, "candidate_base", r.CandidateDir, v.g.starter.BaseContract, v.g.starter.BaseChecks, nil)
	pass = v.g.judge(v.t, "candidate_change", r.CandidateDir, v.g.starter.ChangeContract, v.g.starter.ChangeChecks, nil) && pass
	return shape.Verdict{Pass: pass, Evidence: os.Getenv("STARTER_GATE_EVIDENCE")}, nil
}

type candidateActivator struct{ g *gate }

func (a candidateActivator) Activate(ctx context.Context, r shape.ActivateRequest) error {
	// Publication occurs only after shape.Approve has reverified the candidate.
	src := filepath.Join(r.CandidateDir, "bin", a.g.starter.Binary)
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	dest := filepath.Join(a.g.appDir, "bin", a.g.starter.Binary)
	if err = os.WriteFile(dest+".new", b, 0755); err != nil {
		return err
	}
	return os.Rename(dest+".new", dest)
}
func (g *gate) shapeService(t *testing.T) shape.Service {
	return shape.Service{App: shape.App{Name: "starter", SourceDir: g.appDir}, Options: shape.Options{Home: filepath.Join(g.scratch, "shape-home"), Verifier: candidateVerifier{g, t}, Activator: candidateActivator{g}}}
}
func (g *gate) shapeCaller() shape.Caller {
	return shape.Caller{Principal: g.owners["c"].Email, Actor: "contractor", RepresentedUser: g.owners["c"].Email}
}
func (g *gate) ownerGoCache(t *testing.T, side string) {
	cacheCmd := exec.CommandContext(g.ctx, provisionedBashy(t), "go", "env", "-json", "GOCACHE", "GOMODCACHE")
	cacheCmd.Dir = g.root
	var caches map[string]string
	if err := json.Unmarshal([]byte(g.must(t, "provisioned Go cache locations", capture(cacheCmd, nil))), &caches); err != nil {
		t.Fatal(err)
	}
	g.cli(t, side, "go", "env", "-w", "GOPROXY=off", "GOCACHE="+caches["GOCACHE"], "GOMODCACHE="+caches["GOMODCACHE"])
}
func (g *gate) approval(t *testing.T) {
	g.ownerGoCache(t, "c")
	raw := g.must(t, "contractor approval request", capture(g.command(g.ctx, "c", []string{"BASHY_AGENT=fixture-contractor"}, "approve", "request", "--json", "--token", g.approvalToken, "--", "shape", "approve", "starter", g.approvalID), nil))
	var request struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &request); err != nil || request.ID == "" {
		t.Fatalf("approval request: %v %s", err, raw)
	}
	if g.evidence.Mutation == "no-approval" {
		g.evidence.ModelCalls["approval"] = 0
		t.Skip("approval deliberately withheld; served app must fail the after-check")
	}
	// command starts from an allowlist, so this fake person has no agent or
	// harness markers. The requesting contractor and deciding genie are distinct.
	g.cli(t, "c", "approve", "delegate", "--to", directorIdentity, "--kind", "approval")
	g.mu.Lock()
	g.approvalScript = fmt.Sprintf("@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction decide() {\n bashy approve allow %s --token %s --reason 'Verified candidate approved for owner' --json\n}\ndecide", request.ID, g.approvalToken)
	g.mu.Unlock()
	work := filepath.Join(g.scratch, "owner-agent-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	before := g.modelCalls()
	cmd := g.genieAsSeat(t, "c", work, "Review the verified candidate and answer the pending owner approval through bashy approve. Act on behalf of the owner.")
	genieOutput := g.must(t, "genie approval", capture(cmd, nil))
	g.evidence.ModelCalls["approval"] = g.modelCalls() - before
	if g.evidence.ModelCalls["approval"] < 1 {
		t.Fatal("approval made no model call")
	}
	raw = g.cli(t, "c", "approve", "show", request.ID, "--json")
	var decision struct {
		Status   string `json:"status"`
		Decision *struct {
			Verdict    string `json:"verdict"`
			By         string `json:"by"`
			OnBehalfOf string `json:"on_behalf_of"`
			Via        string `json:"via"`
		} `json:"decision"`
	}
	if err := json.Unmarshal([]byte(raw), &decision); err != nil {
		t.Fatal(err)
	}
	if decision.Decision == nil || decision.Decision.Verdict != "allow" {
		t.Fatal("genie did not allow the approval:", raw, genieOutput, g.evidence.ModelToolResults)
	}
	d := decision.Decision
	g.evidence.Decisions["approval"] = raw
	if g.evidence.Mutation == "no-identity" {
		d.By = ""
	}
	if d.By == "" {
		g.evidence.IdentityRefusal = "approval decision has no agent identity"
		t.Fatal(g.evidence.IdentityRefusal)
	}
	if d.By != directorIdentity || d.OnBehalfOf != g.owners["c"].name || d.Via != "delegate" {
		t.Fatalf("approval attribution: want by=%s on_behalf_of=%s via=delegate; got %+v", directorIdentity, g.owners["c"].name, d)
	}
	svc := g.shapeService(t)
	caller := g.shapeCaller()
	caller.Actor = "owner-genie"
	approved, err := svc.Approve(g.ctx, caller, g.approvalID)
	if err != nil || approved.Status != shape.Approved {
		t.Fatalf("shape approve: %v %+v", err, approved)
	}
	t.Logf("genie approved candidate %s through request %s", approved.Rev, request.ID)
}

func (g *gate) prepareShape(t *testing.T) {
	svc := g.shapeService(t)
	caller := g.shapeCaller()
	c, err := svc.Import(g.ctx, caller, shape.Wish{Request: g.starter.FirstMessage}, g.candidateDir)
	if err != nil {
		t.Fatal(err)
	}
	g.approvalID = c.ID
	g.approvalToken = c.Rev
	diff, err := svc.Diff(g.ctx, caller, c.ID)
	if err != nil || strings.TrimSpace(diff) == "" {
		t.Fatalf("empty candidate preview: %v", err)
	}
	c, err = svc.Verify(g.ctx, caller, c.ID)
	if err != nil || c.Verdict == nil || !c.Verdict.Pass {
		t.Fatalf("shape verify: %v %+v", err, c)
	}
}

// genieAsSeat runs bashy genie as the owner's registered genie seat: a chat
// dispatch to directorIdentity starts the seat's stand-in with a launch
// record, and the stand-in runs genie under it, so genie's bashy calls are
// attributed to the seat. Since Sprint 912 (yoke 30dec6f2) a speaker comes
// from a launch record or an attended terminal; BASHY_AGENT on a bare genie
// process no longer names one (story ea5b8d7da0b9).
func (g *gate) genieAsSeat(t *testing.T, side, work, prompt string) *exec.Cmd {
	t.Helper()
	g.mu.Lock()
	if g.genieSeats == nil {
		g.genieSeats = map[string]bool{}
	}
	ready := g.genieSeats[side]
	g.genieSeats[side] = true
	g.mu.Unlock()
	if !ready {
		g.cli(t, side, "tools", "set", "codex", "--set", "cli.binary="+filepath.Join(g.bin, executable("harness")))
		if g.verb(side, "agent", "show", directorIdentity).err != nil {
			g.cli(t, side, "model", "add", g.directorModel(), "--provider", "openai", "--kind", "subscription", "--upstream", g.directorModel())
			g.cli(t, side, "agent", "add", directorIdentity, "--tool", "codex", "--model", g.directorModel())
		}
	}
	base := g.command(g.ctx, side, nil)
	env, err := json.Marshal(append(append([]string(nil), base.Env...), "GATE_BASHY="+base.Path))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(g.scratch, "genie-seat-"+side+".env.json")
	if err := os.WriteFile(file, env, 0600); err != nil {
		t.Fatal(err)
	}
	task, err := json.Marshal(map[string]string{"Genie": prompt, "Dir": work, "Env": file})
	if err != nil {
		t.Fatal(err)
	}
	cmd := g.command(g.ctx, side, nil, "chat", "--agent", directorIdentity, "--instruction", string(task), "--json")
	cmd.Dir = work
	return cmd
}
