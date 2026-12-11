package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/todo"
)

func TestSiteMCPScopeMatrix(t *testing.T) {
	calls := stubSiteShape(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shaped.json"), []byte(`{"scopes":{"approve":{"circles":["contractor"],"emails":["member@example.com"]},"shape":{"circles":["contractor"],"groups":["support"]},"edit":{"circles":["company"],"groups":["support"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "site", SourceDir: dir}, nil }
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))
	for _, tc := range []struct {
		name, tier, circle, groups            string
		wish, shape, approve, preview, tamper bool
	}{
		{name: "owner", tier: "owner", wish: true, shape: true, approve: true, preview: true},
		{name: "member approve", tier: "member", circle: "contractor", groups: "approvers", wish: true, shape: true, approve: true, preview: true},
		{name: "member shape", tier: "member", circle: "contractor", groups: "support,extra", wish: true, shape: true, preview: true},
		{name: "member edit", tier: "member", circle: "company", groups: "support", wish: true, preview: true},
		{name: "member no scope", tier: "member", circle: "contractor", groups: "other", wish: true},
		{name: "account with matching audience", tier: "account", circle: "contractor", groups: "support"},
		{name: "anonymous"},
		{name: "tampered audience", tier: "member", circle: "company", groups: "support", tamper: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := "shaper@example.com"
			if tc.tier == "member" && tc.approve {
				user = "cloud:member@example.com"
			}
			if tc.tier == "owner" {
				user = "owner@example.com"
			}
			cs := connect(func(h http.Header) {
				if tc.tier != "" {
					stampAudience(h, siteTestKey, tc.tier, user, "", tc.circle, tc.groups)
				}
				if tc.tamper {
					h.Set("X-Outpost-Circle", "contractor")
				}
			})
			for _, tool := range []string{"shape_wish", "shape_pull", "shape_push", "shape_verify", "shape_preview", "shape_approve", "shape_undo"} {
				args := map[string]any{"id": "candidate"}
				want := tc.shape
				if tool == "shape_wish" {
					args = map[string]any{"request": "Change the heading"}
					want = tc.wish
				}
				if tool == "shape_approve" || tool == "shape_undo" {
					want = tc.approve
				}
				if tool == "shape_preview" {
					want = tc.preview
				}
				if tool == "shape_push" {
					args = map[string]any{"base_revision": "base", "patch": "diff"}
				}
				if tool == "shape_undo" || tool == "shape_pull" {
					args = nil
				}
				before := len(*calls)
				_, refusal := callSite(t, cs, tool, args)
				if (refusal == "") != want {
					t.Fatalf("%s refusal=%s want allowed=%v", tool, refusal, want)
				}
				if !want {
					if tc.name == "member shape" && (tool == "shape_approve" || tool == "shape_undo") &&
						(!strings.Contains(refusal, "approve scope required") || !strings.Contains(refusal, "bashy shape scope set approve --app site --circle C --group G")) {
						t.Fatalf("%s refusal lacks the cause or fix: %q", tool, refusal)
					}
					if tc.name == "member no scope" && tool == "shape_preview" &&
						(!strings.Contains(refusal, "edit scope required") || !strings.Contains(refusal, "bashy shape scope set edit --app site --circle C --group G")) {
						t.Fatalf("%s refusal lacks the cause or fix: %q", tool, refusal)
					}
					if len(*calls) != before {
						t.Fatal("refused tool executed")
					}
					continue
				}
				r := (*calls)[before]
				if tool == "shape_push" && (r.Verb != "push" || r.BaseRevision != "base" || r.Patch != "diff") || tool == "shape_pull" && r.Verb != "pull" {
					t.Fatalf("%s dispatch = %+v", tool, r)
				}
				// The config's owner acts on the host owner line.
				line := user
				if tc.tier == "owner" {
					line = siteTestHostOwner
				}
				if r.Owner != siteTestHostOwner || r.Caller == nil || r.Caller.Principal != line || r.Caller.Circle != tc.circle || r.Caller.Tier != tc.tier || r.Caller.Email != strings.TrimPrefix(user, "cloud:") {
					t.Fatalf("lost trusted caller: %+v", r)
				}
				if tc.groups != "" && !slices.Equal(r.Caller.Groups, strings.Split(tc.groups, ",")) {
					t.Fatalf("lost groups: %+v", r.Caller)
				}
			}
		})
	}
}

func TestSiteMCPUnscopedWishUsesOwnerQueue(t *testing.T) {
	home, source := t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	t.Setenv("BASHY_TODO_DIR", t.TempDir())
	t.Chdir(home)
	oldLookup, oldOptions, oldRoot, oldActor := shapeAppLookup, shapeServiceOptions, shapeTrackingRoot, shapeAuthoredActor
	t.Cleanup(func() {
		shapeAppLookup, shapeServiceOptions, shapeTrackingRoot, shapeAuthoredActor = oldLookup, oldOptions, oldRoot, oldActor
	})
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "site", SourceDir: source}, nil }
	shapeServiceOptions = func(string) shape.Options { return shape.Options{Home: home} }
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }
	shapeAuthoredActor = func(string) (string, error) { return "owner-agent", nil }
	stubShapingAgent(t)
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))
	cs := connect(func(h http.Header) {
		stampAudience(h, siteTestKey, "member", "member@example.com", "", "company", "support")
	})
	out, refusal := callSite(t, cs, "shape_wish", map[string]any{"request": "Change the header", "page": "/about"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	data, err := json.Marshal(out["result"])
	if err != nil {
		t.Fatal(err)
	}
	var candidate shape.Candidate
	if err = json.Unmarshal(data, &candidate); err != nil {
		t.Fatal(err)
	}
	if candidate.Kind != shape.KindRequest || candidate.Status != shape.Requested || candidate.Principal != "member@example.com" || candidate.RepresentedUser != "member@example.com" || candidate.ActivationPrincipal != "" || candidate.Workspace != "" || candidate.Actor != "" {
		t.Fatalf("request=%+v", candidate)
	}
	store := todo.AppStore(home, "site") // the app's own issue list
	items, err := store.List()
	if err != nil || len(items) != 1 || items[0].Kind != "feature" || items[0].Origin != "feedback:shape" {
		t.Fatalf("owner feedback todos = %v, %v", items, err)
	}
	if tier, ref := feedbackMetadata(items[0]); tier != "member" || ref != candidate.ID {
		t.Fatalf("wish metadata = %q, %q", tier, ref)
	}
	// Opening the owner queue through the core proves the real adapter retained
	// the owner identity. An independent member queue must remain absent.
	svc := shape.Service{App: shape.App{Name: "site"}, Options: shape.Options{Home: home}}
	ownerDir, err := svc.CandidateDir(siteTestHostOwner, candidate.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The member's reply is filtered; the owner's stored record keeps the
	// owner and host identities.
	stored, err := os.ReadFile(filepath.Join(ownerDir, "candidate.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record shape.Candidate
	if err = json.Unmarshal(stored, &record); err != nil {
		t.Fatal(err)
	}
	if record.ActivationPrincipal != siteTestHostOwner || record.Actor != "owner-agent" {
		t.Fatalf("stored request=%+v", record)
	}
	memberDir, err := svc.CandidateDir("member@example.com", candidate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(memberDir); !os.IsNotExist(err) {
		t.Fatalf("member queue exists: %v", err)
	}
}

func TestSiteMCPMemberRequiresConfiguredOwner(t *testing.T) {
	calls := stubSiteShape(t)
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "matrix", "agent.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	delete(cfg, "oauth2_email")
	data, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cs := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))(func(h http.Header) { stamp(h, siteTestKey, "member", "member@example.com", "") })
	_, refusal := callSite(t, cs, "shape_wish", map[string]any{"request": "Change the heading"})
	if !strings.Contains(refusal, "owner identity is not configured") || len(*calls) != 0 {
		t.Fatalf("missing owner: refusal=%q calls=%+v", refusal, *calls)
	}
}

type sitePatchVerifier struct{ calls []shape.VerifyRequest }

func (v *sitePatchVerifier) Verify(_ context.Context, r shape.VerifyRequest) (shape.Verdict, error) {
	v.calls = append(v.calls, r)
	return shape.Verdict{Pass: true}, nil
}

func TestSiteMCPMemberSourceTransfer(t *testing.T) {
	home, source := t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	stubSiteShape(t)
	siteShapeExecute = executeShapeCLI
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "site", SourceDir: source}, nil }
	verifier := &sitePatchVerifier{}
	oldOptions := shapeServiceOptions
	t.Cleanup(func() { shapeServiceOptions = oldOptions })
	shapeServiceOptions = func(string) shape.Options { return shape.Options{Home: home, Verifier: verifier} }
	repo, err := gogit.PlainInit(source, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"page": "old\n", "shaped.json": `{"scopes":{"shape":{"groups":["support"]}}}`} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add(name); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := wt.Commit("base", &gogit.CommitOptions{Author: &object.Signature{Name: "owner", Email: "owner@example.test", When: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", true)
	cs := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))(func(h http.Header) {
		stampAudience(h, siteTestKey, "member", "member@example.com", "", "contractor", "support")
	})
	const owner = siteTestHostOwner
	prior := state.AutoDecision{Time: time.Now().Add(-time.Hour), App: "site", Problem: "todo:private-ticket", Candidate: "0123456789abcdef",
		Principal: owner, Line: owner, Agent: "prior-agent", Rev: hash.String(),
		Event: "activation", Result: "activated", Why: "Keep the heading readable"}
	if err := state.LogAuto(home, prior); err != nil {
		t.Fatal(err)
	}
	later := prior
	later.Time = prior.Time.Add(time.Minute)
	later.Problem, later.Candidate, later.Rev = "todo:later", "fedcba9876543210", "later"
	if err := state.LogAuto(home, later); err != nil {
		t.Fatal(err)
	}
	pulled, refusal := callSite(t, cs, "shape_pull", nil)
	if refusal != "" {
		t.Fatal(refusal)
	}
	var snapshot shape.SourceSnapshot
	raw, err := json.Marshal(pulled["result"])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != hash.String() || len(snapshot.Files) != 2 || snapshot.Files[0].Path != "page" || string(snapshot.Files[0].Content) != "old\n" {
		t.Fatalf("pull = %+v", snapshot)
	}
	if snapshot.Ledger == nil || snapshot.Ledger.Base != snapshot.Revision || len(snapshot.Ledger.Problems) != 2 {
		t.Fatalf("ledger for pulled revision = %+v", snapshot.Ledger)
	}
	laterProblem, activeProblem := snapshot.Ledger.Problems[0], snapshot.Ledger.Problems[1]
	for _, problem := range snapshot.Ledger.Problems {
		if !strings.HasPrefix(problem.Key, "p-") {
			t.Fatalf("member problem key = %q", problem.Key)
		}
	}
	if !strings.Contains(activeProblem.Summary, "active at "+snapshot.Revision[:12]) || len(laterProblem.Attempts) != 1 {
		t.Fatalf("problems at pulled revision = %+v", snapshot.Ledger.Problems)
	}
	attempt := laterProblem.Attempts[0]
	if attempt.Standing != shape.StandingLater || attempt.Principal != "" || attempt.Line != "" || attempt.Why != prior.Why || attempt.Agent != prior.Agent {
		t.Fatalf("member attempt = %+v", attempt)
	}

	svc := shape.Service{App: shape.App{Name: "site", Owner: owner, SourceDir: source}, Options: shape.Options{Home: home}}
	const patch = "--- a/page\n+++ b/page\n@@ -1 +1 @@\n-old\n+new\n"
	for _, tc := range []struct{ name, request, why, expect, agent string }{
		{name: "legacy", request: "Import member patch"},
		{name: "with reasons", request: "Clarify the heading", why: "Clarify the heading\nThe old wording was ambiguous.", expect: "Readers can identify the page", agent: "contractor-agent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{"base_revision": snapshot.Revision, "patch": patch}
			if tc.why != "" {
				args["why"], args["expect"], args["agent"] = tc.why, tc.expect, tc.agent
			}
			before := len(verifier.calls)
			pushed, refusal := callSite(t, cs, "shape_push", args)
			if refusal != "" {
				t.Fatal(refusal)
			}
			c, ok := pushed["result"].(map[string]any)
			if !ok || c["status"] != shape.Verified || c["principal"] != "member@example.com" || c["activation_principal"] != nil ||
				c["base_rev"] != snapshot.Revision || len(verifier.calls) != before+1 || verifier.calls[before].Principal != owner || verifier.calls[before].CandidateRev != c["rev"] {
				t.Fatalf("push = %v, verifier = %+v", c, verifier.calls)
			}
			id, _ := c["id"].(string)
			candidate, err := svc.Show(context.Background(), shape.Caller{Principal: owner}, id)
			if err != nil || candidate.Request != tc.request || candidate.Why != tc.why || candidate.Expect != tc.expect || candidate.Agent != tc.agent || candidate.Actor != "site-owner-agent" {
				t.Fatalf("candidate = %+v, err = %v", candidate, err)
			}
			lines, err := state.ReadAutoLog(home)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, line := range lines {
				if line.Candidate != id {
					continue
				}
				seen[line.Event] = true
				if line.Principal != "member@example.com" || line.Line != owner || line.Agent != tc.agent || line.Why != tc.why || line.Expect != tc.expect {
					t.Fatalf("decision = %+v", line)
				}
			}
			if !seen["trigger"] || !seen["verdict"] {
				t.Fatalf("missing decisions: %v", seen)
			}
		})
	}
	args := map[string]any{"base_revision": "stale", "patch": patch}
	if _, refusal := callSite(t, cs, "shape_push", args); !strings.Contains(refusal, "base stale") || !strings.Contains(refusal, "active "+snapshot.Revision) || len(verifier.calls) != 2 {
		t.Fatalf("stale push: refusal=%q verifier calls=%d", refusal, len(verifier.calls))
	}
}

// A caller who is not the owner gets the member view of a candidate: no host
// path, board item, host actor or owner identity; the owner still gets all.
func TestSiteMCPMemberReplyHasNoHostFields(t *testing.T) {
	stubSiteShape(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shaped.json"), []byte(`{"scopes":{"shape":{"groups":["support"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "site", SourceDir: dir}, nil }
	host := filepath.Join(t.TempDir(), "host")
	siteShapeExecute = func(_ context.Context, r shapeCLIRequest) (any, error) {
		c := shape.Candidate{ID: "0123456789abcdef", App: "site", Principal: r.User, Status: shape.Verified, Rev: "rev1",
			Workspace: filepath.Join(host, "work"), TrackingRoot: filepath.Join(host, "todo"), TrackingItem: "T-42",
			ArtifactPath: filepath.Join(host, "artifact"), Actor: r.Actor, ActivationPrincipal: "owner@example.com",
			Identity: "agent-identity", Receipt: "agent-receipt",
			Verdict: &shape.Verdict{Pass: true, Evidence: filepath.Join(host, "src", ".evidence", "rev1.json")}}
		if r.Verb == "preview" {
			return map[string]any{"app": r.App, "principal": r.User, "candidate": c, "url": "http://127.0.0.1:1/shape/site/preview/" + c.ID + "/"}, nil
		}
		return c, nil
	}
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))
	leaks := []string{host, "T-42", "site-owner-agent", "owner@example.com", "agent-identity", "agent-receipt"}
	for _, tier := range []string{"member", "owner"} {
		cs := connect(func(h http.Header) {
			stampAudience(h, siteTestKey, tier, tier+"@example.net", "", "company", "support")
		})
		for tool, args := range map[string]map[string]any{
			"shape_wish":    {"request": "Change the heading"},
			"shape_verify":  {"id": "0123456789abcdef"},
			"shape_preview": {"id": "0123456789abcdef"},
		} {
			out, refusal := callSite(t, cs, tool, args)
			if refusal != "" {
				t.Fatalf("%s %s: %s", tier, tool, refusal)
			}
			data, _ := json.Marshal(out["result"])
			for _, leak := range leaks {
				if got := strings.Contains(string(data), leak); got != (tier == "owner") {
					t.Errorf("%s %s: reply contains %q = %v: %s", tier, tool, leak, got, data)
				}
			}
			candidate := out["result"].(map[string]any)
			if tool == "shape_preview" {
				if candidate["url"] == "" {
					t.Errorf("%s preview lost its url", tier)
				}
				candidate = candidate["candidate"].(map[string]any)
			}
			if candidate["id"] != "0123456789abcdef" || candidate["rev"] != "rev1" || candidate["status"] != shape.Verified {
				t.Errorf("%s %s: candidate = %v", tier, tool, candidate)
			}
			if tier == "member" && candidate["verdict"].(map[string]any)["evidence"] != "shape-evidence:rev1" {
				t.Errorf("member %s: verdict = %v", tool, candidate["verdict"])
			}
		}
	}
}

// A member's push reply carries no owner identity, and a failed verification
// tells a member its detail without the host's paths; the owner sees both.
func TestSiteMCPMemberPushAndFailedVerifyHaveNoHostFields(t *testing.T) {
	stubSiteShape(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shaped.json"), []byte(`{"scopes":{"shape":{"groups":["support"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "site", SourceDir: dir}, nil }
	host := filepath.Join(t.TempDir(), "host")
	work := filepath.Join(host, "work")
	siteShapeExecute = func(_ context.Context, r shapeCLIRequest) (any, error) {
		if r.Verb == "push" {
			return map[string]string{"id": "0123456789abcdef", "status": shape.Verified, "principal": r.User,
				"activation_principal": "owner@example.com", "base_rev": "rev0", "rev": "rev1"}, nil
		}
		c := shape.Candidate{ID: "0123456789abcdef", App: "site", Principal: r.User, Status: shape.Ready, Rev: "rev1", Workspace: work,
			Verdict: &shape.Verdict{Pass: false, Detail: "check failed in " + filepath.Join(work, "checks", "a.bsh")}}
		return c, fmt.Errorf("shape: verification failed: %s", c.Verdict.Detail)
	}
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))
	for _, tier := range []string{"member", "owner"} {
		cs := connect(func(h http.Header) {
			stampAudience(h, siteTestKey, tier, tier+"@example.net", "", "company", "support")
		})
		out, refusal := callSite(t, cs, "shape_push", map[string]any{"base_revision": "rev0", "patch": "x"})
		if refusal != "" {
			t.Fatalf("%s push: %s", tier, refusal)
		}
		data, _ := json.Marshal(out["result"])
		if got := strings.Contains(string(data), "owner@example.com"); got != (tier == "owner") {
			t.Errorf("%s push reply contains owner identity = %v: %s", tier, got, data)
		}
		_, refusal = callSite(t, cs, "shape_verify", map[string]any{"id": "0123456789abcdef"})
		if !strings.Contains(refusal, "verification failed") || !strings.Contains(refusal, "a.bsh") {
			t.Fatalf("%s verify refusal lost its meaning: %q", tier, refusal)
		}
		if got := strings.Contains(refusal, host); got != (tier == "owner") {
			t.Errorf("%s verify refusal contains host path = %v: %q", tier, got, refusal)
		}
	}
}

// TestSiteShapeTargetsTheHostOwnerLine: the console serves an owner-hosted
// app from the host owner's line, so shaping through the site MCP targets it.
// Only outpost's verified owner named by the config acts as that owner; a
// member's candidate activates on the owner's line, and an owner-tier caller
// the config does not name keeps its own identity (Sprint 824 S11).
func TestSiteShapeTargetsTheHostOwnerLine(t *testing.T) {
	calls := stubSiteShape(t)
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false) // host owner line: siteTestHostOwner
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))
	for _, tc := range []struct{ tier, user, wantUser string }{
		{"owner", "owner@example.com", siteTestHostOwner},
		{"member", "m@example.net", "m@example.net"},
		{"owner", "other@example.net", "other@example.net"},
	} {
		cs := connect(func(h http.Header) {
			stampAudience(h, siteTestKey, tc.tier, tc.user, "", "company", "support")
		})
		*calls = nil
		if _, refusal := callSite(t, cs, "shape_wish", map[string]any{"request": "Change the heading"}); refusal != "" {
			t.Fatalf("%s %s: %s", tc.tier, tc.user, refusal)
		}
		if len(*calls) != 1 {
			t.Fatalf("%s %s: %d shape calls", tc.tier, tc.user, len(*calls))
		}
		r := (*calls)[0]
		if r.Owner != siteTestHostOwner || r.User != tc.wantUser || r.Caller.Principal != tc.wantUser || r.Caller.Email != tc.user {
			t.Errorf("%s %s: owner=%q user=%q caller=%q email=%q; want owner %s, user %q", tc.tier, tc.user, r.Owner, r.User, r.Caller.Principal, r.Caller.Email, siteTestHostOwner, tc.wantUser)
		}
	}
}

// TestSiteShapeHostOwnerRule: the caller maps to the host owner only when the
// config names it (admin_users, else the paired owner), and a profile page
// with a bound owner keeps that owner's line.
func TestSiteShapeHostOwnerRule(t *testing.T) {
	calls := stubSiteShape(t)
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))
	wish := func(user string) shapeCLIRequest {
		t.Helper()
		cs := connect(func(h http.Header) { stampAudience(h, siteTestKey, "owner", user, "", "", "") })
		*calls = nil
		if _, refusal := callSite(t, cs, "shape_wish", map[string]any{"request": "Change the heading"}); refusal != "" || len(*calls) != 1 {
			t.Fatalf("%s: %q, %d calls", user, refusal, len(*calls))
		}
		return (*calls)[0]
	}
	// admin_users is the authority when present; oauth2_email no longer is.
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "matrix", "agent.json")
	raw, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var conf map[string]any
	if err := json.Unmarshal(raw, &conf); err != nil {
		t.Fatal(err)
	}
	conf["admin_users"] = []string{"Admin@Example.com"}
	raw, _ = json.Marshal(conf)
	if err := os.WriteFile(cfg, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := wish("admin@example.com"); r.User != siteTestHostOwner || r.Owner != siteTestHostOwner {
		t.Errorf("admin: user=%q owner=%q, want the host owner line", r.User, r.Owner)
	}
	if r := wish("owner@example.com"); r.User != "owner@example.com" {
		t.Errorf("oauth2_email beside admin_users: user=%q, want its own identity", r.User)
	}
	// A profile page's bound owner keeps its own line.
	old := siteAppOwner
	siteAppOwner = func(string) string { return "registered@example.com" }
	t.Cleanup(func() { siteAppOwner = old })
	if r := wish("admin@example.com"); r.User != "admin@example.com" || r.Owner == siteTestHostOwner {
		t.Errorf("registered owner: user=%q owner=%q, want no host mapping", r.User, r.Owner)
	}
}

// TestSiteShapeSelfServedKeepsOwnerLine (Sprint 832, 9b3d9d30): an app that
// serves itself behind its outpost entry (the shapeable website, which serves
// its --principal line) keeps the owner's own line; only a console-served app
// moves to the host owner line.
func TestSiteShapeSelfServedKeepsOwnerLine(t *testing.T) {
	calls := stubSiteShape(t)
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	siteSelfServed(t)
	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", "", true))
	for _, tc := range []struct{ tier, user string }{
		{"owner", "owner@example.com"},
		{"member", "c@example.invalid"},
	} {
		cs := connect(func(h http.Header) { stampAudience(h, siteTestKey, tc.tier, tc.user, "", "company", "support") })
		*calls = nil
		if _, refusal := callSite(t, cs, "shape_wish", map[string]any{"request": "Change the heading"}); refusal != "" || len(*calls) != 1 {
			t.Fatalf("%s: %q, %d calls", tc.user, refusal, len(*calls))
		}
		if r := (*calls)[0]; r.Owner != "owner@example.com" || r.User != tc.user || r.Caller.Principal != tc.user {
			t.Errorf("%s %s: owner=%q user=%q caller=%q; want the owner's own line", tc.tier, tc.user, r.Owner, r.User, r.Caller.Principal)
		}
	}
}

// TestOutpostConsoleServed: the console-served signal is how outpost routes
// the app, as the hosted starters and the website example register it.
func TestOutpostConsoleServed(t *testing.T) {
	var c mcpOutpostConfig
	if err := json.Unmarshal([]byte(`{"apps":[
		{"name":"apps","host":"127.0.0.1","port":24000},
		{"name":"club","host":"127.0.0.1","port":22749,"base_path":"/club"},
		{"name":"shop","host":"127.0.0.1","port":24000,"base_path":"/shop"},
		{"name":"site-shaping","host":"127.0.0.1","port":18080},
		{"name":"other","host":"127.0.0.1","port":22749,"base_path":"/elsewhere"}]}`), &c); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"club", true},          // outpost apps add club --url http://127.0.0.1:22749/club
		{"shop", true},          // the console on a non-default port, as its own "apps" entry
		{"site-shaping", false}, // outpost apps add site-shaping --port 18080 (its own server)
		{"other", false},        // the console's port, but not the app's mount
		{"unpublished", true},   // not published: only the console shows it
	} {
		if got := c.consoleServed(tc.name, tc.name); got != tc.want {
			t.Errorf("consoleServed(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}
