package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitDiffRevisionForms(t *testing.T) {
	hostBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("host git not installed")
	}
	repo := t.TempDir()
	t.Chdir(repo)

	host := func(args ...string) string {
		t.Helper()
		c := exec.Command(hostBin, args...)
		c.Dir = repo
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("host git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (string, error) {
		t.Helper()
		cmd := gitCmd()
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetErr(&buf)
		cmd.SetArgs(args)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		err := cmd.Execute()
		return buf.String(), err
	}

	host("init", "-q", "-b", "main")
	host("config", "user.name", "Fixture")
	host("config", "user.email", "test@example.invalid")
	write("a.txt", "base-a\n")
	write("b.txt", "base-b\n")
	host("add", ".")
	host("commit", "-q", "-m", "base")

	// With host git installed, every form must match host git output & exit code
	// (no refusal allowed).
	checkMatchesHost := func(name string, args ...string) {
		t.Helper()
		want := host(args...)
		got, err := run(args...)
		if err != nil {
			t.Fatalf("%s: unexpected error with host git installed: %v", name, err)
		}
		if got != want {
			t.Fatalf("%s:\n got:\n%q\nwant:\n%q", name, got, want)
		}
	}

	// Clean tree: diff HEAD matches host git (empty).
	checkMatchesHost("clean diff HEAD", "diff", "HEAD")

	// Build diverged branches main and side for A..B and A...B.
	host("checkout", "-q", "-b", "side")
	write("a.txt", "side-a\n")
	host("add", "a.txt")
	host("commit", "-q", "-m", "side change")

	host("checkout", "-q", "main")
	write("b.txt", "main-b\n")
	host("add", "b.txt")
	host("commit", "-q", "-m", "main change")

	// A..B: served natively, unchanged behavior (check hunks match host git).
	gotAB, err := run("diff", "main..side")
	if err != nil {
		t.Fatalf("diff main..side failed: %v", err)
	}
	for _, want := range []string{"diff --git a/a.txt b/a.txt", "-base-a", "+side-a", "diff --git a/b.txt b/b.txt", "-main-b", "+base-b"} {
		if !strings.Contains(gotAB, want) {
			t.Errorf("diff main..side missing %q in:\n%s", want, gotAB)
		}
	}

	// A...B diverged.
	checkMatchesHost("A...B diverged", "diff", "main...side")

	// Switch to side with dirty tracked change.
	host("checkout", "-q", "side")
	write("a.txt", "unstaged-a\n")

	// HEAD unstaged.
	checkMatchesHost("HEAD unstaged", "diff", "HEAD")

	// HEAD + path (with and without --).
	checkMatchesHost("HEAD + path", "diff", "HEAD", "a.txt")
	checkMatchesHost("HEAD -- path", "diff", "HEAD", "--", "a.txt")

	// Other branch + dirty tree.
	checkMatchesHost("other branch + dirty tree", "diff", "main")

	// HEAD staged.
	host("add", "a.txt")
	checkMatchesHost("HEAD staged", "diff", "HEAD")

	// Without host git on PATH, an unserved form must refuse loudly (never empty).
	t.Setenv("PATH", t.TempDir())
	if out, err := run("diff", "HEAD"); err == nil {
		t.Fatalf("diff HEAD with no host git succeeded silently: %q", out)
	}
}
