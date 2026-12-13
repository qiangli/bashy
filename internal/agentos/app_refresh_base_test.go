// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/evidence"
	"github.com/qiangli/yoke/pkg/shape/verify"
	"github.com/qiangli/yoke/pkg/webconsole"
)

type passingCheckRunner struct{}

func (passingCheckRunner) RunCheck(context.Context, verify.CheckRun) (verify.Outcome, error) {
	return verify.Outcome{Status: evidence.StatusPass}, nil
}

// todayTree writes the named files of the shipped Today starter under a new
// directory, as `bashy today install` stages them (app.mod becomes go.mod).
func todayTree(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join("..", "..", "examples", "today", filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(dir, filepath.FromSlash(file))
		if file == "app.mod" {
			dest = filepath.Join(dir, "go.mod")
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A Today registered before the starter shipped contract.bsh and checks/
// kept that base forever: `app add` leaves a registered checkout alone, so
// every verification failed on the missing effect cap. refresh-base moves
// the base to the shipped tree and leaves a principal's revision in place.
func TestAppRefreshBaseRepairsOldTodayRegistration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_APPS_DIR", filepath.Join(home, "registry", "apps"))
	t.Setenv("BASHY_APPS_PATH", "")
	t.Setenv("BASHY_OFFLINE", "1")

	oldShape := []string{"shaped.json", "site.json", "app.mod", "cmd/server/main.go", "cmd/server/index.html", "cmd/server/view.json"}
	shipped := append([]string{"contract.bsh", "checks/go.bsh"}, oldShape...)
	catalog := fleet.WithRoot(filepath.Join(home, "registry"))
	registered := false
	for _, cmd := range fleet.NewAppCmds(catalog, fleet.WithAppValidate(webconsole.ValidateRegisteredApp)) {
		if cmd.Name() != "add" {
			continue
		}
		cmd.SetOut(io.Discard)
		cmd.SetArgs([]string{"today", "--type", "shaped", "--source", todayTree(t, oldShape...)})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		registered = true
	}
	if !registered {
		t.Fatal("missing app add command")
	}

	oldOptions, oldRoot := shapeServiceOptions, shapeTrackingRoot
	defer func() { shapeServiceOptions = oldOptions; shapeTrackingRoot = oldRoot }()
	shapeServiceOptions = func(string) shape.Options {
		opts := shape.ProductionOptions(home)
		opts.Verifier = shape.ProductionVerifier{Home: home, Runner: passingCheckRunner{}}
		return opts
	}
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }

	ctx := context.Background()
	// wish --from takes a whole hand-made tree: the base's files with one edit.
	wishAndVerify := func(heading string, files []string) (shape.Candidate, error) {
		t.Helper()
		input := todayTree(t, files...)
		view := filepath.Join(input, "cmd", "server", "view.json")
		if err := os.WriteFile(view, []byte(`{"heading":"`+heading+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := executeShapeCLI(ctx, shapeCLIRequest{Verb: "wish", App: "today", From: input, User: "alice", Actor: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		c := result.(shape.Candidate)
		verified, err := executeShapeCLI(ctx, shapeCLIRequest{Verb: "verify", App: "today", ID: c.ID, User: "alice", Actor: "alice"})
		v, _ := verified.(shape.Candidate)
		return v, err
	}

	before, err := wishAndVerify("Before the refresh", oldShape)
	if err == nil {
		t.Fatal("a candidate on a base without contract.bsh verified")
	}
	for _, want := range []string{"the base contract declares no effect cap", "bashy-defaults apply", "bashy app refresh-base"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("verify error does not name %q: %v", want, err)
		}
	}
	if before.Verdict == nil || before.Verdict.Pass {
		t.Fatalf("candidate on the old base: %+v", before.Verdict)
	}

	// One principal's shaped revision on the old base: a commit of its own
	// line in the managed checkout.
	app, err := shapeAppLookup("today")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainOpen(app.SourceDir)
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	oldCommit, err := repo.CommitObject(head.Hash())
	if err != nil {
		t.Fatal(err)
	}
	who := object.Signature{Name: "alice", Email: "alice@example.invalid", When: time.Now()}
	obj := repo.Storer.NewEncodedObject()
	if err := (&object.Commit{Author: who, Committer: who, Message: "alice: my morning", TreeHash: oldCommit.TreeHash, ParentHashes: []plumbing.Hash{head.Hash()}}).Encode(obj); err != nil {
		t.Fatal(err)
	}
	revision, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		t.Fatal(err)
	}
	line := plumbing.NewBranchReferenceName("alice-line")
	if err := repo.Storer.SetReference(plumbing.NewHashReference(line, revision)); err != nil {
		t.Fatal(err)
	}

	oldBase, newBase, err := refreshAppBase("today", todayTree(t, shipped...))
	if err != nil {
		t.Fatal(err)
	}
	if oldBase == "" || oldBase == newBase {
		t.Fatalf("base did not move: %q -> %q", oldBase, newBase)
	}
	pristine, err := repo.Reference(plumbing.NewBranchReferenceName("pristine"), true)
	if err != nil || pristine.Hash().String() != newBase {
		t.Fatalf("pristine = %v, want %s: %v", pristine, newBase, err)
	}
	base, err := repo.CommitObject(pristine.Hash())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"contract.bsh", "checks/go.bsh"} {
		if _, err := base.File(file); err != nil {
			t.Errorf("refreshed base lacks %s: %v", file, err)
		}
	}
	// The principal's revision is still the commit it was, on the old base.
	if ref, err := repo.Reference(line, true); err != nil || ref.Hash() != revision {
		t.Fatalf("the principal's line moved: %v, %v; want %s", ref, err, revision)
	}
	kept, err := repo.CommitObject(revision)
	if err != nil {
		t.Fatalf("the principal's revision %s is gone: %v", revision, err)
	}
	if kept.TreeHash != oldCommit.TreeHash || len(kept.ParentHashes) != 1 || kept.ParentHashes[0].String() != oldBase {
		t.Fatalf("the principal's revision was rewritten: %+v", kept)
	}

	// A second refresh from the same tree records nothing.
	if again, same, err := refreshAppBase("today", todayTree(t, shipped...)); err != nil || again != newBase || same != newBase {
		t.Fatalf("second refresh = %q -> %q, %v; want %s unchanged", again, same, err, newBase)
	}

	after, err := wishAndVerify("After the refresh", shipped)
	if err != nil || after.Verdict == nil || !after.Verdict.Pass {
		t.Fatalf("verify after the refresh: %+v, %v", after.Verdict, err)
	}
}

func TestAppRefreshBaseErrorsNameTheNextCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_APPS_DIR", filepath.Join(home, "registry", "apps"))
	t.Setenv("BASHY_APPS_PATH", "")
	_, _, err := refreshAppBase("today", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "bashy app list") {
		t.Fatalf("unregistered app: %v", err)
	}
}
