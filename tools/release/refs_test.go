package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
)

func TestEvidenceNoteAndAtomicPush(t *testing.T) {
	requireGit(t)
	local, remote := t.TempDir(), t.TempDir()
	git(t, remote, "init", "--bare")
	git(t, local, "init")
	git(t, local, "config", "user.name", "Fixture")
	git(t, local, "config", "user.email", "fixture@example.invalid")
	git(t, local, "commit", "--allow-empty", "-m", "one")
	first := git(t, local, "rev-parse", "HEAD")
	git(t, local, "notes", "--ref="+evidenceNotes, "add", "-m", "older receipt", first)
	git(t, local, "commit", "--allow-empty", "-m", "two")
	sha := git(t, local, "rev-parse", "HEAD")
	git(t, local, "remote", "add", "origin", remote)
	repo, err := gogit.PlainOpen(local)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("{\"evidence\":true}\n")
	note, err := evidenceNote(repo, sha, body)
	if err != nil {
		t.Fatal(err)
	}
	if got := git(t, local, "notes", "--ref="+evidenceNotes, "show", sha); got != strings.TrimSpace(string(body)) {
		t.Fatal(got)
	}
	if got := git(t, local, "notes", "--ref="+evidenceNotes, "show", first); got != "older receipt" {
		t.Fatal(got)
	}
	if again, err := evidenceNote(repo, sha, body); err != nil || again != note {
		t.Fatalf("retry %s: %v", again, err)
	}
	if _, err = evidenceNote(repo, sha, []byte("different")); err == nil {
		t.Fatal("overwrote note")
	}

	tag := "refs/tags/v1.0.0-dev"
	specs := []string{note.String() + ":" + evidenceNotes, sha + ":" + tag}
	// Real receive-pack explicitly advertises whether it can transact multiple refs.
	git(t, remote, "config", "receive.advertiseAtomic", "false")
	if err = pushAtomic(repo, "file", specs); err == nil || !strings.Contains(err.Error(), "atomic") {
		t.Fatalf("unsupported atomic push: %v", err)
	}
	if got := git(t, remote, "for-each-ref"); got != "" {
		t.Fatalf("partial push: %s", got)
	}
	git(t, remote, "config", "receive.advertiseAtomic", "true")
	if err = pushAtomic(repo, "file", specs); err != nil {
		t.Fatal(err)
	}
	if got := git(t, remote, "rev-parse", tag); got != sha {
		t.Fatal(got)
	}
	if got := git(t, remote, "notes", "--ref="+evidenceNotes, "show", sha); got != strings.TrimSpace(string(body)) {
		t.Fatal(got)
	}
	if err = pushAtomic(repo, "file", specs); err != nil {
		t.Fatalf("retry: %v", err)
	}

	git(t, local, "commit", "--allow-empty", "-m", "three")
	newSHA := git(t, local, "rev-parse", "HEAD")
	qa := "refs/qa/v1.0.0/linux"
	if err = pushAtomic(repo, "file", []string{newSHA + ":" + qa, newSHA + ":" + tag}); err == nil {
		t.Fatal("replaced existing tag")
	}
	cmd := exec.Command("git", "--git-dir", filepath.Clean(remote), "show-ref", "--verify", "--quiet", qa)
	if err := cmd.Run(); err == nil {
		t.Fatal("partial QA ref after rejected tag")
	}
}
