package agentos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/qiangli/yoke/pkg/shape"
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
		t.Fatalf("verify: %v", err)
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

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
