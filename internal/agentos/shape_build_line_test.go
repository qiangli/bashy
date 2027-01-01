package agentos

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/qiangli/yoke/pkg/shape"
	shapeverify "github.com/qiangli/yoke/pkg/shape/verify"
)

type shapeBuildRecorder struct{}

func (shapeBuildRecorder) Verify(_ context.Context, req shape.VerifyRequest) (shape.Verdict, error) {
	added, err := shapeverify.AddedBuild(req.CandidateDir, req.BaseRev, req.CandidateRev)
	return shape.Verdict{Pass: true, Evidence: "evidence", BuildAdded: added}, err
}

// show and approve say a first build command in words, escaped and cut, and
// approve refuses while no verification record names it.
func TestShapeCLIShowsAddedBuildCommand(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "local", "example")
	input := t.TempDir()
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "index.html"), []byte("base"), 0o600); err != nil {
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
	if _, err := wt.Add("index.html"); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("base", &gogit.CommitOptions{Author: &object.Signature{Name: "Example", Email: "example@example.invalid", When: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	pkg := `{"scripts":{"build":"echo \u001b[2K ` + strings.Repeat("x", 300) + `"}}`
	for name, body := range map[string]string{"index.html": "changed", "package.json": pkg} {
		if err := os.WriteFile(filepath.Join(input, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldLookup, oldOptions, oldRoot := shapeAppLookup, shapeServiceOptions, shapeTrackingRoot
	defer func() { shapeAppLookup, shapeServiceOptions, shapeTrackingRoot = oldLookup, oldOptions, oldRoot }()
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "example", SourceDir: source}, nil }
	shapeServiceOptions = func(string) shape.Options {
		o := shape.ProductionOptions(home)
		o.Verifier = shapeBuildRecorder{}
		return o
	}
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }
	result, err := executeShapeCLI(context.Background(), shapeCLIRequest{Verb: "wish", App: "example", From: input, User: "principal", Actor: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	id := result.(shape.Candidate).ID

	run := func(verb string) (string, error) {
		cmd := bashyShapeCmd()
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs([]string{verb, "example", id, "--user", "principal"})
		err := cmd.Execute()
		return errOut.String(), err
	}
	said, err := run("show")
	if err != nil || !strings.Contains(said, "no verification record") {
		t.Fatalf("show unverified: %q %v", said, err)
	}
	if _, err = run("approve"); err == nil || !strings.Contains(err.Error(), "bashy shape verify example "+id) {
		t.Fatalf("approve unverified: %v", err)
	}
	if _, err = run("verify"); err != nil {
		t.Fatal(err)
	}
	said, err = run("show")
	line := strings.TrimSuffix(said, "\n")
	if err != nil || !strings.HasPrefix(line, `This change adds a build command: echo \x1b[2K xxx`) ||
		!strings.HasSuffix(line, " … (cut)") || len([]rune(line)) > 200 || strings.ContainsRune(line, 0x1b) {
		t.Fatalf("show: %q %v", said, err)
	}
	if note := shapeBuildNote(map[string]any{"build_line": line}); note != line {
		t.Fatalf("remote result: %q", note)
	}
	said, err = run("approve")
	if !strings.Contains(said, line) {
		t.Fatalf("approve: %q %v", said, err)
	}
}
