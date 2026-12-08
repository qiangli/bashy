package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContributionRequiresSearchOpenAndUse(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	env, err := sandboxEnv(home, root)
	if err != nil {
		t.Fatal(err)
	}
	// Go makes module-cache files read-only by default. This child uses a
	// cache under t.TempDir, which must remain removable during test cleanup.
	env = append(env, "GOFLAGS=-modcacherw")
	if _, err := command(repo, env, "git", "init", "-q"); err != nil {
		t.Fatal(err)
	}
	const token = "CAL-test-only-042"
	fixture := filepath.Join(repo, "calibration.html")
	if err := os.WriteFile(fixture, []byte("<p>"+token+"</p>\n"), 0600); err != nil {
		t.Fatal(err)
	}
	step := func(session *contributionSession, args ...string) {
		t.Helper()
		if _, err := session.execute(append([]string{"bashy"}, args...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	author := contributionSession{repo: repo, env: env, value: token}
	step(&author, "lens", "-t", "md", "calibration.html")
	step(&author, "printf", "%s", token)
	step(&author, "kb", "retro")
	if _, err := author.execute([]string{"bashy", "kb", "add", "--file", "calibration.html"}); err == nil {
		t.Fatal("file-based page input was accepted")
	}
	step(&author, "kb", "add", "--title", "Calibration token", "--description", "Print the calibration token", "--body", token)
	if err := os.Remove(fixture); err != nil {
		t.Fatal(err)
	}
	reader := contributionSession{repo: repo, env: env, value: token, slug: author.slug, reader: true}
	step(&reader, "kb", "show", author.slug)
	if _, err := reader.execute([]string{"bashy", "echo", token}); err == nil {
		t.Fatal("printing accepted without a search hit")
	}
	step(&reader, "kb", "search", "calibration token", "--json")
	step(&reader, "kb", "show", author.slug)
	step(&reader, "echo", "wrong-token")
	if reader.printed {
		t.Fatal("wrong token counted as use")
	}
	step(&reader, "echo", token)
	if !reader.printed {
		t.Fatal("reader's retrieved token did not count as use")
	}
}
