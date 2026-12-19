package agentos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
)

func TestDirectoryApprovedSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_PRINCIPAL", "maker")
	source := filepath.Join(home, "source")
	repo, err := gogit.PlainInit(source, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "index.html")
	if err := os.WriteFile(file, []byte("approved"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("index.html"); err != nil {
		t.Fatal(err)
	}
	rev, err := wt.Commit("active", &gogit.CommitOptions{Author: &object.Signature{Name: "Maker", Email: "maker@example.invalid", When: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("unapproved working edit"), 0600); err != nil {
		t.Fatal(err)
	}
	old := shapeAppLookup
	t.Cleanup(func() { shapeAppLookup = old })
	shapeAppLookup = func(name string) (shape.App, error) { return shape.App{Name: name, SourceDir: source}, nil }
	svc, err := shapePromotionService("club")
	if err != nil {
		t.Fatal(err)
	}
	c := shape.Candidate{ID: "0123456789abcdef", App: "club", Principal: "maker", Status: shape.Ready, Rev: rev.String()}
	dir, err := svc.CandidateDir(c.Principal, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	export := func() (string, error) {
		t.Helper()
		if err := shape.SaveCandidate(dir, c); err != nil {
			t.Fatal(err)
		}
		snap, err := approvedSource(t.Context(), c.App, c.ID)
		if err != nil {
			return "", err
		}
		if snap.Revision != rev.String() || len(snap.Files) != 1 {
			t.Fatalf("wrong snapshot: %+v", snap)
		}
		return string(snap.Files[0].Content), nil
	}
	if _, err := export(); err == nil || !strings.Contains(err.Error(), "approve the candidate") {
		t.Fatalf("ready candidate: %v", err)
	}
	c.Status = shape.Approved
	c.Rev = strings.Repeat("a", 40)
	if _, err := export(); err == nil || !strings.Contains(err.Error(), "no longer active") {
		t.Fatalf("stale approval: %v", err)
	}
	c.Rev = rev.String()
	if got, err := export(); err != nil || got != "approved" {
		t.Fatalf("export: %q, %v", got, err)
	}
}

func TestDirectoryPublicationDataPolicy(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		wantErr bool
	}{{"upstream", true}, {"own", false}, {"unknown", true}} {
		data := []byte(`{"copy":{"data":"` + tc.mode + `"}}`)
		err := checkPublishedData("club", []fleet.SnapshotFile{{Path: "shaped.json", Content: data}})
		if (err != nil) != tc.wantErr || (tc.mode == "upstream" && !strings.Contains(err.Error(), "bashy shape wish club")) {
			t.Errorf("mode %s: %v", tc.mode, err)
		}
	}
}
