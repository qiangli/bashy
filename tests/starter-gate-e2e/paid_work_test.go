package startergate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/slot"
	"github.com/qiangli/yoke/pkg/src"
)

const paidStory = "f00dbabeabc1"

type paidLeg struct {
	*gate
	name, venue, worker, repo, invite, candidate, revision, paymentKey string
	leaseToken                                                         string // the manager seat's lease token, as a real manager carries it
	sites                                                              *paidSites
	sources                                                            map[string]string
}

func (g *gate) paidWorkJourney(t *testing.T) {
	if !g.step("build", func(t *testing.T) {
		g.buildTools(t, append(slices.Clone(stagedYokeAdapters), "sprint", "group", "delegate"), true)
	}) || !g.step("starter", g.prepareStarter) || !g.step("base_contract", g.baseContract) || !g.step("before_change", g.beforeChange) {
		return
	}
	base := g.appDir
	scratch := g.scratch
	defer func() { g.scratch = scratch }()
	yokeDir := filepath.Join(g.root, "..", "yoke")
	s4 := strings.TrimSpace(g.sourceGit(t, yokeDir, "log", "-1", "--format=%H", "--grep=Story-ID: 4a9a84defd87", "HEAD"))
	g.evidence.Commits["shape_submit_story"] = s4
	g.evidence.Decisions["paid-work"] = "Named chat stand-ins, fake hub accounts and loopback Freelancer and PayPal. Solo uses one named agent and tool for both seats."
	for _, name := range recipe.PaidWorkLegs {
		g.scratch = filepath.Join(scratch, name)
		p := &paidLeg{gate: g, name: name, venue: name, worker: "b", sources: map[string]string{}}
		if name == "solo" {
			p.venue = "directory"
		}
		if !g.step(name+"/setup", func(t *testing.T) { p.setupPaid(t, base) }) {
			continue
		}
		steps := [len(recipe.PaidWorkSteps)]func(*testing.T){p.create, p.post, p.outside, p.award, p.deliver, p.assignee, p.earlyClaim, p.approve, p.pendingPay, p.pay, p.replay, p.ledger, p.private}
		for i, step := range steps {
			if !recipe.PaidWorkStepApplies(name, recipe.PaidWorkSteps[i]) {
				continue
			}
			n := name + "/" + recipe.PaidWorkSteps[i]
			if recipe.PaidWorkSteps[i] == "submit_assignee" && s4 == "" {
				g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: n, Status: "NOT_RUN", Reason: recipe.PaidWorkS4Reason})
				continue
			}
			if g.mode == "native" {
				g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: n, Status: "NOT_RUN", Reason: "requires the seated paid-work journey"})
				continue
			}
			if !g.step(n, step) {
				break
			}
		}
	}
}

func (p *paidLeg) policy() *fleet.AppShaping {
	// The starter's own declared build (its .bsh build emits the gitignored
	// assets the server embeds, then go build into bin/), copied to
	// {output}: the same policy the visitor row uses.
	harness := filepath.Join(p.bin, executable("bashy"))
	// A contained verification gets an empty HOME. Point both checks at
	// the same staged tools, including retries run by shape submit.
	check := func(script string, args ...string) []string {
		const env = `set -e; export BASHY="$0" BASHY_ADAPTERS_ROOT="$1" BASHY_ADAPTER_CACHE="$1/cache" BASHY_BIN_CACHE="$2"; shift 2; `
		return append([]string{harness, "-c", env + script, harness, p.bin, hostBinCache()}, args...)
	}
	build := `"$BASHY" --bashsharp "./$1.bsh" build; cp "bin/$1" "$2"`
	return &fleet.AppShaping{Kind: "cli", Build: check(build, p.starter.Binary, "{output}"), Test: check(`"$BASHY" dag -f "$1" test`, filepath.Join(p.starter.SpecDir, "dag.md"))}
}

func (p *paidLeg) setupPaid(t *testing.T, base string) {
	g := p.gate
	fake := cloudboxfake.New(g.t)
	g.owners = map[string]*owner{}
	for _, s := range []string{"c", "b", "a", "loser"} {
		o := seedOwner(fake, s)
		g.owners[s] = o
		g.setupOwner(t, s, fake.URL())
	}
	p.repo = filepath.Join(g.scratch, "stories")
	g.git(t, "init", "--initial-branch=main", p.repo)
	g.git(t, "-C", p.repo, "commit", "--allow-empty", "-m", "fixture story repository")
	p.sites = newPaidSites(g.t, g.owners[p.worker].Email)
	for _, s := range []string{"c", p.worker, "a", "loser"} {
		home := filepath.Join(g.owners[s].home, "bashy")
		dir, err := src.CheckoutDestination(home, "starter")
		if err != nil {
			t.Fatal(err)
		}
		g.git(t, "clone", "--no-hardlinks", base, dir)
		g.git(t, "-C", dir, "branch", "pristine", "HEAD")
		p.sources[s] = dir
		p.fixture(t, s, "tools", "set", "codex", "--set", "cli.binary="+filepath.Join(g.bin, "harness"))
		p.fixture(t, s, "model", "add", "fixture-model", "--provider", "openai", "--kind", "subscription", "--upstream", "fixture-model")
		p.fixture(t, s, "agent", "add", p.agent(s), "--tool", "codex", "--model", "fixture-model")
		if s == "c" {
			p.fixture(t, s, "agent", "add", directorIdentity, "--tool", "codex", "--model", "fixture-model")
		}
		app := []string{"app", "add", "starter", "--set", "type=shaped", "--set", "source=" + dir, "--set", "shaping.kind=cli"}
		policy := p.policy()
		for i, arg := range policy.Build {
			app = append(app, "--set", fmt.Sprintf("shaping.build.%d=%s", i, arg))
		}
		for i, arg := range policy.Test {
			app = append(app, "--set", fmt.Sprintf("shaping.test.%d=%s", i, arg))
		}
		p.fixture(t, s, app...)
		revision := strings.TrimSpace(g.git(t, "-C", dir, "rev-parse", "HEAD"))
		store := slot.Store{App: "starter", Home: home, ReleaseRevision: revision}
		exe := filepath.Join(base, "bin", g.starter.Binary)
		release, err := store.Stage(exe, revision, "base contract passed")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Activate(release, exe); err != nil {
			t.Fatal(err)
		}
		for _, tool := range []string{"paid-work", "freelancer", "paypal", "workflow"} {
			p.fixture(t, s, "commands", "add", tool, "--force", "--set", "exec.0="+filepath.Join(g.bin, "bashy"), "--set", "exec.1=--bashsharp", "--set", "exec.2="+filepath.Join(g.root, "examples", tool, tool+".bsh"), "--set", "effects.0=read", "--set", "effects.1=write", "--set", "effects.2=exec", "--set", "effects.3=net", "--set", "effects.4=spend")
		}
	}
	p.fixture(t, "c", "group", "add", "crew", g.owners["c"].Email)
	p.fixture(t, "c", "profile", "card", "set", "--group", "crew", "name=Starter Crew")
	if g.mode == "native" {
		r := p.invoke("c", "work", "status", "1", "--dry-run")
		p.must(t, "stand-in preflight", r)
		if !strings.Contains(r.stderr, "sprint budget show 1") {
			t.Fatalf("runbook did not describe budget read: %s", r.detail())
		}
		return
	}
	// The manager owns the active sprint before the runbook sets its budget.
	p.fixture(t, "c", "sprint", "add", "Shape the starter", "--column", "doing")
	p.fixture(t, "c", "sprint", "edit", "1", "--primary-goal", "Ship the paid starter change", "--spec", filepath.Join(g.root, "..", "docs", "plan-paid-work-workflow-e2e.md"))
	p.fixture(t, "c", "sprint", "take", "1", "--owner", p.agent("c"))
	// The owner's agent holds the manager seat and acts for the owner person
	// (BASHY_PRINCIPAL), so it proves the seat the way a manager does: with the
	// lease token sprint take stored on the board.
	sum := sha256.Sum256([]byte(p.agent("c")))
	tok, err := os.ReadFile(filepath.Join(p.scratch, "board", "lease-1-"+hex.EncodeToString(sum[:])+".token"))
	if err != nil || len(bytes.TrimSpace(tok)) == 0 {
		t.Fatalf("sprint take stored no lease token for %s: %v", p.agent("c"), err)
	}
	p.leaseToken = string(bytes.TrimSpace(tok))
	p.fixture(t, "c", "todo", "add", "Implement the starter change", "--repo", "--sprint", "1", "--id", paidStory)
	// A person grants authority once. command builds a fresh allowlisted environment.
}

func (p *paidLeg) agent(side string) string {
	if p.name == "solo" && side == p.worker {
		return "agent-c"
	}
	return "agent-" + side
}
func (p *paidLeg) command(ctx context.Context, side string, args ...string) *exec.Cmd {
	o := p.owners[side]
	env := []string{"BASHY_AGENT=" + p.agent(side), "BASHY_PRINCIPAL=" + o.name, "BASHY_SPRINT_DIR=" + filepath.Join(p.scratch, "board"), "BASHY_SPRINT_ANNOUNCE=0", "FREELANCER_API=" + p.sites.freelancer.URL, "PAYPAL_API=" + p.sites.paypal.URL, "TMPDIR=" + o.home}
	if side == "c" && p.leaseToken != "" {
		env = append(env, "BASHY_SPRINT_LEASE_TOKEN="+p.leaseToken)
	}
	if side == "c" {
		env = append(env, "FREELANCER_TOKEN=fixture-owner", "PAYPAL_CLIENT_ID=fixture-app", "PAYPAL_CLIENT_SECRET=fixture-secret")
	}
	if side == "b" {
		env = append(env, "FREELANCER_TOKEN=fixture-55")
	}
	if side == "loser" {
		env = append(env, "FREELANCER_TOKEN=fixture-56")
	}
	cmd := p.gate.command(ctx, side, env, args...)
	cmd.Dir = p.repo
	return cmd
}

func (p *paidLeg) fixture(t *testing.T, side string, args ...string) string {
	t.Helper()
	return p.must(t, strings.Join(args, " "), capture(p.command(p.ctx, side, args...), nil))
}
func (p *paidLeg) invoke(side string, args ...string) result {
	return p.dispatch(side, p.agent(side), append([]string{"paid-work"}, args...))
}

// dispatch runs one runbook step through the named agent seat. The agent acts
// for the seat's person: BASHY_PRINCIPAL is that person and BASHY_AGENT marks
// the agent, as in the hitl contract's agent:NAME caller. A principal set to
// the agent's own name is no one's, and owner-only steps refuse it.
func (p *paidLeg) dispatch(side, agent string, args []string) result {
	config := map[string]string{"bashy": filepath.Join(p.bin, "bashy"), "paid_seat": "persona", "repo": p.repo, "principal": p.owners[side].name, "FREELANCER_API": p.sites.freelancer.URL, "PAYPAL_API": p.sites.paypal.URL}
	// The named agent starts with a scrubbed environment. Give its child
	// the same staged adapters and tools as the owner-side verifier.
	config["BASHY_ADAPTERS_ROOT"] = p.bin
	config["BASHY_ADAPTER_CACHE"] = filepath.Join(p.bin, "cache")
	config["BASHY_BIN_CACHE"] = hostBinCache()
	if agent == directorIdentity {
		config["paid_seat"] = "delegate"
	}
	if side == "c" {
		config["FREELANCER_TOKEN"], config["PAYPAL_CLIENT_ID"], config["PAYPAL_CLIENT_SECRET"] = "fixture-owner", "fixture-app", "fixture-secret"
	}
	data, err := json.Marshal(config)
	if err == nil {
		err = os.WriteFile(filepath.Join(p.bin, "harness.json"), data, 0600)
	}
	if err != nil {
		return result{err: err}
	}
	task, _ := json.Marshal(args)
	cmd := p.command(p.ctx, side, "chat", "--agent", agent, "--instruction", string(task), "--json")
	r := capture(cmd, nil)
	if r.err != nil {
		return r
	}
	var turn struct {
		Nick, Output string
		ExitCode     int `json:"exit_code"`
	}
	var reply struct {
		Status         *int
		Stdout, Stderr string
	}
	if json.Unmarshal([]byte(r.stdout), &turn) != nil || turn.Nick != agent || turn.ExitCode != 0 || json.Unmarshal([]byte(turn.Output), &reply) != nil || reply.Status == nil {
		return result{err: fmt.Errorf("missing %s stand-in reply: %s", agent, r.detail())}
	}
	r = result{stdout: reply.Stdout, stderr: reply.Stderr}
	if *reply.Status != 0 {
		r.err = paidExit(*reply.Status)
	}
	return unattended(r)
}
func (p *paidLeg) run(t *testing.T, side string, args ...string) string {
	t.Helper()
	return p.must(t, strings.Join(args, " "), p.invoke(side, args...))
}

type paidExit int

func (e paidExit) Error() string { return fmt.Sprintf("runbook exit %d", int(e)) }

func refusePaid(t *testing.T, r result, want string) {
	t.Helper()
	if r.err == nil || !strings.Contains(r.detail(), want) {
		t.Fatalf("want refusal %q, got %v: %s", want, r.err, r.detail())
	}
}

func (p *paidLeg) create(t *testing.T) {
	const summary = "Contract for the starter change"
	args := []string{"job", "create", "1", "--min", "4137", "--max", "8913", "--summary", summary, "--team", "crew", "--app", "starter", "--circle", "work-apps"}
	if p.name == "solo" {
		args = append(args, "--self-work")
	}
	p.run(t, "c", args...)
	raw := p.run(t, "c", "job", "update", "1", "--weight", paidStory+"=100")
	var v struct {
		Min     int `json:"min_cents"`
		Max     int `json:"max_cents"`
		Stories []struct {
			Story  string
			Weight float64
		}
	}
	if json.Unmarshal([]byte(raw), &v) != nil || v.Min != 413700 || v.Max != 891300 || len(v.Stories) != 1 || v.Stories[0].Story != paidStory || v.Stories[0].Weight != 100 {
		t.Fatalf("wrong budget: %s", raw)
	}
	if card := p.fixture(t, "c", "profile", "card", "show", "--group", "crew", "--json"); !strings.Contains(card, summary) {
		t.Fatal(card)
	}

}

func (p *paidLeg) pending(t *testing.T, args ...string) string {
	t.Helper()
	before := p.sites.writes.Load()
	r := p.invoke("c", args...)
	refusePaid(t, r, "pending")
	var pending struct {
		Status string
		Key    string `json:"approval_key"`
	}
	if r.err != paidExit(6) || json.Unmarshal([]byte(r.stdout), &pending) != nil || pending.Status != "pending" || pending.Key == "" || p.sites.writes.Load() != before {
		t.Fatalf("expected pending approval and zero new sends: %s", r.detail())
	}
	raw := p.fixture(t, "c", "approve", "show", "key:"+pending.Key, "--json")
	var view struct {
		State string
		Need  struct{ Risk []string }
	}
	if json.Unmarshal([]byte(raw), &view) != nil || view.State != "pending" || !slices.Contains(view.Need.Risk, "money") {
		t.Fatalf("missing pending money request: %s", raw)
	}
	return "key:" + pending.Key
}
func (p *paidLeg) allow(t *testing.T, key string) {
	// Money is the person's to allow (chain of command: a money request goes to
	// the final stop and no agent may allow it, even on instruction). The test
	// plays the owner person: BASHY_PRINCIPAL is the owner, no agent marker.
	p.must(t, "owner decision", capture(p.gate.command(p.ctx, "c", []string{"BASHY_PRINCIPAL=" + p.owners["c"].name}, "approve", "allow", key, "--option", "yes", "--reason", "Verified fixture transaction", "--json"), nil))
	raw := p.fixture(t, "c", "approve", "show", key, "--json")
	var v struct {
		State    string
		Decision struct {
			By, Via   string
			Principal string `json:"on_behalf_of"`
			Option    string `json:"option_id"`
		}
	}
	if json.Unmarshal([]byte(raw), &v) != nil || v.State != "allow" || v.Decision.Option != "yes" || v.Decision.By != p.owners["c"].name {
		t.Fatalf("the money decision must be the owner person's: %s", raw)
	}
}
func (p *paidLeg) post(t *testing.T) {
	args := []string{"job", "post", "1", "--venue", p.venue, "--title", "Shape starter"}
	if p.venue == "freelancer" {
		args = append(args, "--workflow-compatible")
		p.allow(t, p.pending(t, args...))
	}
	raw := p.run(t, "c", args...)
	if p.venue == "directory" {
		var listing struct{ Person, App string }
		if json.Unmarshal([]byte(raw), &listing) != nil || listing.Person != p.owners["c"].ID || listing.App != "starter" {
			t.Fatalf("directory post: %s", raw)
		}
	} else if p.sites.writes.Load() != 1 {
		t.Fatal("expected one project post")
	}
}
func (p *paidLeg) outside(t *testing.T) {
	before := p.sites.writes.Load()
	// Check the range before committing any funds on the provider.
	args := []string{"job", "award", "1", "--bidder", "loser", "--bid", "8", "--email", p.owners["loser"].Email, "--amount", "9917"}
	refusePaid(t, p.invoke("c", args...), "outside the range")
	if p.sites.writes.Load() != before || len(p.invitations(t, "loser")) != 0 {
		t.Fatal("out-of-range award changed provider or invitations")
	}
}
func (p *paidLeg) invitations(t *testing.T, side string) []string {
	raw := p.fixture(t, side, "member", "invitations", "--json")
	var v struct {
		Invitations []struct {
			ID   string
			From string `json:"from_email"`
		}
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err, raw)
	}
	var ids []string
	for _, i := range v.Invitations {
		if i.From == p.owners["c"].Email && i.ID != "" {
			ids = append(ids, i.ID)
		}
	}
	return ids
}
func (p *paidLeg) award(t *testing.T) {
	if p.venue == "freelancer" {
		p.placeBids(t)
		raw := p.run(t, "c", "job", "bids", "1")
		var bids struct {
			Result struct{ Bids []struct{ ID int } }
		}
		if json.Unmarshal([]byte(raw), &bids) != nil || len(bids.Result.Bids) != 2 || bids.Result.Bids[0].ID != 7 || bids.Result.Bids[1].ID != 8 {
			t.Fatalf("expected both bids: %s", raw)
		}
	}
	if p.venue == "directory" {
		// The post opened the owner's team page: candidates apply there (any
		// signed-in account), and the owner reads the list and picks the winner.
		team := p.owners["c"].ID + "/crew"
		link := "https://niwota.info/teamspace/" + team
		// The contractor's agent applies through the runbook; the other bidder is
		// an outside account with no seat here and applies as a person.
		p.run(t, p.worker, "work", "apply", link, "-m", "Application from "+p.agent(p.worker)+" for the starter change", "--meet", "https://meet.example.test/"+p.worker)
		p.fixture(t, "loser", "group", "apply", link, "-m", "Application from the other bidder", "--meet", "https://meet.example.test/loser")
		raw := p.run(t, "c", "job", "screen", "1")
		var list struct {
			Candidates []struct {
				Email   string
				PageURL string `json:"page_url"`
			}
		}
		if json.Unmarshal([]byte(raw), &list) != nil || len(list.Candidates) != 2 {
			t.Fatalf("the owner must see both candidates on the team page: %s", raw)
		}
		for _, c := range list.Candidates {
			if c.PageURL == "" || (c.Email != p.owners[p.worker].Email && c.Email != p.owners["loser"].Email) {
				t.Fatalf("candidate without a page link or from nowhere: %s", raw)
			}
		}
	}
	args := []string{"job", "award", "1", "--bidder", p.agent(p.worker), "--bid", "7", "--amount", "6719"}
	if p.venue == "directory" {
		args = append(args, "--email", p.owners[p.worker].Email)
	} else {
		args = append(args, "--workflow-compatible", "--bidder-id", "55")
	}
	if p.venue == "freelancer" {
		p.allow(t, p.pending(t, args...))
	}
	p.run(t, "c", args...)
	if p.venue == "freelancer" {
		if p.sites.writes.Load() != 4 || len(p.invitations(t, p.worker)) != 0 {
			t.Fatal("expected one post, two bids and one award without invitations")
		}
		// Simulate separate, venue-compatible onboarding by the two existing dhnt.io accounts.
		p.fixture(t, "c", "member", "invite", p.owners[p.worker].Email, "--circle", "work-apps")
	}
	ids := p.invitations(t, p.worker)
	if len(ids) != 1 || len(p.invitations(t, "loser")) != 0 {
		t.Fatal("expected only the winner to receive a work invitation")
	}
	p.invite = ids[0]
}

func (p *paidLeg) importCandidate(t *testing.T, side, from string) (shape.Service, shape.Caller, shape.Candidate) {
	o := p.owners[side]
	home := filepath.Join(o.home, "bashy")
	release, ok, err := (slot.Store{App: "starter", Home: home}).RetainedRelease()
	if err != nil || !ok {
		t.Fatalf("installed release: %v", err)
	}
	svc := shape.Service{App: shape.App{Name: "starter", SourceDir: p.sources[side], Shaping: p.policy(), ReleasePath: release.Path, ReleaseRevision: release.Revision}, Options: shape.ProductionOptions(home)}
	caller := shape.Caller{Principal: o.name, Actor: p.agent(side), RepresentedUser: o.name}
	// The contractor shapes in a clone of the repository that holds the
	// sprint's stories (for dhnt/bashy, its docs/todo), so the change is
	// tracked against that store and submit --story can claim the story.
	c, err := svc.Import(p.ctx, caller, shape.Wish{Request: p.starter.FirstMessage, Story: paidStory, TrackingRoot: filepath.Join(p.repo, "docs", "todo")}, from)
	if err != nil {
		t.Fatal(err)
	}
	// Verification runs here in the test process, so it needs the gate's
	// adapter tree that every owner command gets from gate.command.
	t.Setenv("BASHY_ADAPTERS_ROOT", p.bin)
	t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(p.bin, "cache"))
	c, err = svc.Verify(p.ctx, caller, c.ID)
	if err != nil || c.Verdict == nil || !c.Verdict.Pass {
		evidence := ""
		if c.Verdict != nil && c.Verdict.Evidence != "" {
			if data, rerr := os.ReadFile(c.Verdict.Evidence); rerr == nil {
				evidence = string(data)
				if len(evidence) > 3000 {
					evidence = evidence[len(evidence)-3000:]
				}
			}
		}
		t.Fatalf("verify submitted change: %v %+v\nevidence tail: %s", err, c.Verdict, evidence)
	}
	return svc, caller, c
}

func (p *paidLeg) deliver(t *testing.T) {
	w := p.worker
	onboard := []string{"job", "onboard", "1", "--email", p.owners[w].Email, "--account", p.owners[w].ID, "--deadline", "2099-01-01T00:00:00Z", "--checks", "starter base and change contracts"}
	if p.name != "solo" {
		refusePaid(t, p.invoke("c", onboard...), "selected active contractor")
		refusePaid(t, p.invoke(w, "work", "claim", "1", paidStory, "--as", p.agent(w)), "after job onboard")
	}
	p.run(t, w, "work", "accept", p.invite, "--circle", "work-apps")
	members := p.fixture(t, "c", "member", "ls", "--circle", "work-apps", "--json")
	var roster struct {
		Members []struct{ Email, Circle, Status string }
	}
	if json.Unmarshal([]byte(members), &roster) != nil || len(roster.Members) != 1 || roster.Members[0].Email != p.owners[w].Email || roster.Members[0].Circle != "work-apps" || roster.Members[0].Status != "active" {
		t.Fatal("wrong work circle", members)
	}
	if p.name != "solo" {
		p.run(t, "c", onboard...)
		p.run(t, "c", onboard...)
		refusePaid(t, p.invoke("loser", "work", "claim", "1", paidStory, "--as", p.agent(w)), "selected account")
	}
	if scope := p.fixture(t, "c", "shape", "scope", "ls", "shape", "--app", "starter", "--json"); !strings.Contains(scope, "work-apps") {
		t.Fatal(scope)
	}
	p.run(t, w, "work", "claim", "1", paidStory, "--as", p.agent(w))
	p.candidateDir = filepath.Join(p.scratch, "candidate-work")
	p.git(t, "clone", "--no-hardlinks", p.sources[w], p.candidateDir)
	// Use the same data-selected patch executable as the director.
	writeJSON(t, filepath.Join(p.bin, "harness.json"), map[string]string{"git": gitBin(t), "candidate": p.candidateDir, "patch": filepath.Join(p.starterDir, p.starter.Patch), "receipt": filepath.Join(p.scratch, "patch-receipt")})
	cmd := exec.CommandContext(p.ctx, filepath.Join(p.bin, "harness"), p.starter.FirstMessage)
	cmd.Env = p.command(p.ctx, w).Env
	p.must(t, "contractor stand-in patch", capture(cmd, nil))
	svc, caller, personal := p.importCandidate(t, w, p.candidateDir)
	// shape submit takes a revision from the contractor's approved personal history.
	_, err := svc.Approve(p.ctx, caller, personal.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.run(t, w, "work", "submit", "1", paidStory, "--as", p.agent(w), "--app", "starter", "--rev", personal.Rev, "-m", "Verified starter contracts")
	// Import the actual submitted proposal for the owner's review.
	ref := strings.TrimSpace(p.git(t, "-C", p.sources[w], "for-each-ref", "--format=%(refname:short)", "refs/heads/shape-submit/"))
	if ref == "" || strings.Contains(ref, "\n") {
		t.Fatalf("expected one submitted proposal, got %q", ref)
	}
	delivered := filepath.Join(p.scratch, "delivered")
	p.git(t, "clone", "--no-hardlinks", "--branch", ref, p.sources[w], delivered)
	_, _, candidate := p.importCandidate(t, "c", delivered)
	p.candidate, p.revision = candidate.ID, candidate.Rev
}
func (p *paidLeg) assignee(t *testing.T) {
	raw := p.run(t, p.worker, "work", "status", "1")
	var view struct {
		Stories []struct{ Story, Assignee string }
	}
	if json.Unmarshal([]byte(raw), &view) != nil || len(view.Stories) != 1 || view.Stories[0].Story != paidStory || view.Stories[0].Assignee != p.agent(p.worker) {
		t.Fatal("submitted story has wrong assignee", raw)
	}
}
func (p *paidLeg) earlyClaim(t *testing.T) {
	refusePaid(t, p.invoke(p.worker, "work", "claim-pay", "1", paidStory, "--as", p.agent(p.worker)), "not accepted")
}
func (p *paidLeg) approve(t *testing.T) {
	p.run(t, "a", "review", "1", paidStory, "Verified the submitted starter change")
	p.run(t, "c", "job", "approve", "1", paidStory, "--candidate", p.candidate)
	active, ok, err := (slot.Store{App: "starter", Home: filepath.Join(p.owners["c"].home, "bashy")}).Select()
	if err != nil || !ok || active.Revision != p.revision {
		t.Fatalf("owner did not activate submitted change: %v %+v", err, active)
	}
}
func (p *paidLeg) payment() []string {
	args := []string{"job", "pay", "1", paidStory}
	if p.venue == "freelancer" {
		return append(args, "--milestone", "31")
	}
	return append(args, "--email", p.owners[p.worker].Email)
}
func (p *paidLeg) pendingPay(t *testing.T) {
	p.paymentKey = p.pending(t, p.payment()...)
}
func (p *paidLeg) pay(t *testing.T) {
	p.run(t, p.worker, "work", "claim-pay", "1", paidStory, "--as", p.agent(p.worker))
	p.allow(t, p.paymentKey)
	p.run(t, "c", p.payment()...)
	p.checkSends(t)
}
func (p *paidLeg) checkSends(t *testing.T) {
	t.Helper()
	var releases, payouts int32 = 0, 1
	if p.venue == "freelancer" {
		releases, payouts = 1, 0
	}
	if p.sites.releases.Load() != releases || p.sites.payouts.Load() != payouts {
		t.Fatalf("wrong sends: releases=%d payouts=%d", p.sites.releases.Load(), p.sites.payouts.Load())
	}
}
func (p *paidLeg) replay(t *testing.T) {
	r := p.invoke("c", p.payment()...)
	refusePaid(t, r, "already paid")
	// The owner ledger rejects replay before any second provider call.
	p.checkSends(t)
}
func (p *paidLeg) ledger(t *testing.T) {
	raw := p.fixture(t, "c", "sprint", "budget", "ledger", "1", "--json")
	var v struct {
		Payments []struct {
			Kind, Venue, Story, Who string
			Ref                     string `json:"venue_ref"`
			Price                   int    `json:"price_cents"`
		}
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	venue, ref := "paypal", "BATCH-1"
	if p.venue == "freelancer" {
		venue, ref = "freelancer", "31"
	}
	paid := 0
	for _, r := range v.Payments {
		if r.Kind == "paid" {
			paid++
			if r.Venue != venue || r.Ref != ref || r.Who != p.agent(p.worker) || r.Story != paidStory || r.Price != 671900 {
				t.Fatal("wrong payment", raw)
			}
		}
	}
	if paid != 1 {
		t.Fatal("expected one paid row", raw)
	}
}
func (p *paidLeg) private(t *testing.T) {
	// Commit the finished story through the fixture's normal Git worktree before checking it.
	p.git(t, "-C", p.repo, "add", "--", "docs/todo")
	p.git(t, "-C", p.repo, "commit", "--allow-empty", "-m", "Fixture finished work")
	if files := p.git(t, "-C", p.repo, "ls-tree", "-r", "--name-only", "HEAD", "docs/todo"); !strings.Contains(files, paidStory) {
		t.Fatal("missing committed story", files)
	}
	// Scan the committed blobs, including intermediate snapshots.
	for _, rev := range strings.Fields(p.git(t, "-C", p.repo, "rev-list", "--all")) {
		cmd := exec.CommandContext(p.ctx, gitBin(t), "-C", p.repo, "grep", "-l", "-E", "(^|[^[:alnum:]])(4,?137|8,?913|6,?719|9,?917|7,?913)([.]00|00)?([^[:alnum:]]|$)", rev, "--")
		r := capture(cmd, nil)
		if e, ok := r.err.(*exec.ExitError); !ok || e.ExitCode() != 1 {
			t.Fatalf("private amount scan: want git grep no-match, got %v %s", r.err, r.detail())
		}
	}
}
