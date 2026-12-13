package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// A merged pull request makes the release candidate a merge commit; dist
// must still read its committer time (rc.55 failed on `git show` there).
func TestHeadCommitTimeOnMergeCommit(t *testing.T) {
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	commit := func(name string, when time.Time, parents ...plumbing.Hash) plumbing.Hash {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add(name); err != nil {
			t.Fatal(err)
		}
		sig := &object.Signature{Name: "t", Email: "t@example.com", When: when}
		h, err := wt.Commit(name, &gogit.CommitOptions{Author: sig, Committer: sig, Parents: parents})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	zone := time.FixedZone("", -8*3600)
	base := commit("a", time.Date(2026, 12, 13, 8, 0, 0, 0, zone))
	side := commit("b", time.Date(2026, 12, 13, 8, 5, 0, 0, zone), base)
	want := time.Date(2026, 12, 13, 8, 30, 0, 0, zone)
	commit("m", want, side, base)
	got, err := headCommitTime(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(want) {
		t.Fatalf("headCommitTime = %s, want %s", got, want)
	}
	head, _ := repo.Head()
	if c, _ := repo.CommitObject(head.Hash()); c.NumParents() != 2 {
		t.Fatalf("fixture HEAD has %d parents, want a merge", c.NumParents())
	}
}
