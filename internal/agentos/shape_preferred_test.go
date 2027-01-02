package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/evidence"
	"github.com/qiangli/yoke/pkg/shape/selfbin"
)

type preferredDelegate struct{ agent string }

func (d preferredDelegate) Delegate(_ context.Context, req shape.DelegateRequest) (shape.DelegateResult, error) {
	err := os.WriteFile(filepath.Join(req.Dir, "public", "index.html"), []byte("Hello, Shaping!"), 0600)
	return shape.DelegateResult{Agent: d.agent, Output: "COVERED:\n- Changed greeting"}, err
}

// Item 1: shape wish with no --agent uses the machine's preferred worker;
// with none configured it answers with the exact command that sets one.
func TestShapeWishPreferredWorker(t *testing.T) {
	testPreferredWish(t, "principal")
}

func TestShapeConsoleOwnerUndo(t *testing.T) {
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	testPreferredWish(t, "owner@example.com")
}

func testPreferredWish(t *testing.T, user string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("HOME", home)
	// The one check is plain sh. Without a runner named by the gate, the
	// verifier would look for an installed bashy on PATH and skip the check
	// where there is none. Only where /bin/sh is a real file: a host
	// without it (native Windows) keeps the runner it resolves itself.
	if strings.TrimSpace(os.Getenv("BASHY_SHAPE_RUNNER")) == "" {
		if fi, err := os.Stat("/bin/sh"); err == nil && fi.Mode().IsRegular() {
			t.Setenv("BASHY_SHAPE_RUNNER", "/bin/sh")
		}
	}
	source := filepath.Join(home, "src", "local", "example")
	if err := os.MkdirAll(filepath.Join(source, "public"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "public", "index.html"), []byte("Hello, World!"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(source, "checks"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "checks", "smoke.bsh"), []byte("test -f public/index.html\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "contract.bsh"), []byte("@effects(\"read\")\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainInit(source, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("."); err != nil {
		t.Fatal(err)
	}
	baseline, err := wt.Commit("base", &gogit.CommitOptions{Author: &object.Signature{Name: "Example", Email: "example@example.invalid", When: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("pristine"), baseline)); err != nil {
		t.Fatal(err)
	}
	oldLookup, oldOptions, oldRoot := shapeAppLookup, shapeServiceOptions, shapeTrackingRoot
	oldPref, oldNew := preferredShapingAgent, newShapingDelegate
	defer func() {
		shapeAppLookup, shapeServiceOptions, shapeTrackingRoot = oldLookup, oldOptions, oldRoot
		preferredShapingAgent, newShapingDelegate = oldPref, oldNew
	}()
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "example", SourceDir: source}, nil }
	shapeServiceOptions = func(string) shape.Options { return shape.ProductionOptions(home) }
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }

	preferredShapingAgent = func() string { return "" }
	if _, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "wish", App: "example", Request: "Change the greeting", User: user, Actor: "actor"}); !errors.Is(err, errShapePending) || err == nil || !containsAll(err.Error(), "no shaping agent configured", "bashy shape --agent TOOL:MODEL wish example") {
		t.Fatalf("no-worker wish = %v, want next-step with the exact set command", err)
	}

	var gotAgent string
	preferredShapingAgent = func() string { return "fake:worker" }
	newShapingDelegate = func(agent string) shape.Delegator {
		gotAgent = agent
		return preferredDelegate{agent: agent}
	}
	result, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "wish", App: "example", Request: "Change the greeting", User: user, Actor: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	if gotAgent != "fake:worker" {
		t.Fatalf("delegate agent = %q, want the preferred worker", gotAgent)
	}
	candidate := result.(shape.Candidate)
	if candidate.ID == "" {
		t.Fatalf("no candidate: %+v", candidate)
	}
	if _, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "verify", App: "example", ID: candidate.ID, User: user, Actor: "actor"}); err != nil {
		// The home is removed when the test ends: say now what was saved.
		t.Fatalf("verify: %v\n%s", err, preferredVerifyReport(candidate.ID, user))
	}
	if _, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "approve", App: "example", ID: candidate.ID, User: user, Actor: "actor"}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	status, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "status", App: "example", User: user, Actor: "actor"})
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if st := status.(shape.Status); st.Active != candidate.Rev {
		t.Fatalf("approved candidate not live: active=%q candidate rev=%q", st.Active, candidate.Rev)
	}
	if _, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "undo", App: "example", User: user, Actor: "actor"}); err != nil {
		t.Fatalf("undo: %v", err)
	}
	status, err = executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "status", App: "example", User: user, Actor: "actor"})
	if err != nil {
		t.Fatalf("status after undo: %v", err)
	}
	if st := status.(shape.Status); st.Active == candidate.Rev {
		t.Fatalf("undo did not restore: active still candidate rev %q", st.Active)
	}
}

// preferredVerifyReport tells why a verification failed: the verdict saved
// with the candidate, every check of its evidence record with status and
// output, and the program that ran the checks. A check's exit is recorded as
// its status (pass 0, skip, fail other); a skip's output is the refusal.
func preferredVerifyReport(id, user string) string {
	var b strings.Builder
	configured := strings.TrimSpace(os.Getenv("BASHY_SHAPE_RUNNER"))
	runner := selfbin.Resolve(configured)
	found, lookErr := exec.LookPath(runner)
	fmt.Fprintf(&b, "runner: BASHY_SHAPE_RUNNER=%q resolved=%q found=%q err=%v\nPATH=%s\n", configured, runner, found, lookErr, os.Getenv("PATH"))
	saved, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "show", App: "example", ID: id, User: user, Actor: "actor"})
	c, ok := saved.(shape.Candidate)
	if err != nil || !ok {
		fmt.Fprintf(&b, "saved candidate not readable: %v (%T)\n", err, saved)
		return b.String()
	}
	fmt.Fprintf(&b, "saved candidate: status=%q rev=%q base=%q\n", c.Status, c.Rev, c.BaseRev)
	if c.Verdict == nil {
		b.WriteString("saved verdict: none\n")
		return b.String()
	}
	fmt.Fprintf(&b, "saved verdict: pass=%v detail=%q evidence=%q\n", c.Verdict.Pass, c.Verdict.Detail, c.Verdict.Evidence)
	if c.Verdict.Evidence == "" {
		return b.String()
	}
	raw, err := os.ReadFile(c.Verdict.Evidence)
	if err != nil {
		fmt.Fprintf(&b, "evidence not readable: %v\n", err)
		return b.String()
	}
	var rec evidence.Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		fmt.Fprintf(&b, "evidence not parsed: %v\n%s\n", err, raw)
		return b.String()
	}
	fmt.Fprintf(&b, "evidence: verdict=%q reason=%q uncalled=%v checks=%d\n", rec.Verdict, rec.Reason, rec.Uncalled, len(rec.Checks))
	for _, check := range rec.Checks {
		fmt.Fprintf(&b, "check %s: status=%s output=%q\n", check.Name, check.Status, check.Detail)
	}
	return b.String()
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
