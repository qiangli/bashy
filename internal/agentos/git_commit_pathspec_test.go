package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGitCommitPathspec is the regression for todo 76e40db3: `git commit
// -F - -- A B C D` was refused with "accepts at most 1 arg(s)". Per
// git-commit(1) the listed paths are committed and nothing else; a change
// staged for another path stays staged.
func TestGitCommitPathspec(t *testing.T) {
	dir := t.TempDir()
	run := func(t *testing.T, args ...string) (string, error) {
		t.Helper()
		root := gitCmd()
		buf := &bytes.Buffer{}
		root.SetOut(buf)
		root.SetErr(buf)
		root.SetArgs(args)
		err := root.Execute()
		return buf.String(), err
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	author := []string{"--author-name", "T U", "--author-email", "tu@example.com"}
	commit := func(args ...string) []string { return append(append([]string{"commit"}, author...), args...) }

	if out, err := run(t, "init", dir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
	names := []string{"a.txt", "b.txt", "c.txt", "d.txt", "other.txt"}
	for _, name := range names {
		write(name, "one\n")
	}
	if out, err := run(t, append([]string{"add"}, names...)...); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if out, err := run(t, commit("-qm", "base")...); err != nil {
		t.Fatalf("base commit: %v\n%s", err, out)
	}
	for _, name := range names {
		write(name, "two\n")
	}
	if out, err := run(t, "add", "other.txt"); err != nil {
		t.Fatalf("add other.txt: %v\n%s", err, out)
	}

	// The form from the todo: message on stdin, four paths after --.
	msg := filepath.Join(t.TempDir(), "msg")
	if err := os.WriteFile(msg, []byte("four paths\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(msg)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = in
	out, err := run(t, commit("-q", "-F", "-", "--", "a.txt", "b.txt", "c.txt")...)
	os.Stdin = old
	in.Close()
	if err != nil {
		t.Fatalf("commit -F - -- a b c: %v\n%s", err, out)
	}
	// Paths with no --, after -m.
	if out, err := run(t, commit("-q", "-m", "one more", "d.txt")...); err != nil {
		t.Fatalf("commit -m MSG d.txt: %v\n%s", err, out)
	}

	out, err = run(t, "status", "--porcelain")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if out != "M  other.txt\n" {
		t.Errorf("status after the two commits = %q, want only other.txt, still staged", out)
	}
	out, err = run(t, "log", "--oneline")
	if err != nil {
		t.Fatalf("log: %v\n%s", err, out)
	}
	if !strings.Contains(out, "four paths") || !strings.Contains(out, "one more") || strings.Count(strings.TrimSpace(out), "\n") != 2 {
		t.Errorf("log = %q, want base, four paths, one more", out)
	}

	// A path git does not know is refused, and says which one.
	if out, err := run(t, commit("-m", "nope", "--", "missing.txt")...); err == nil || !strings.Contains(out, "pathspec 'missing.txt' did not match") {
		t.Errorf("unknown path: err=%v out=%q, want a refusal naming missing.txt", err, out)
	}
	// Two words before -- cannot both be the message.
	if out, err := run(t, commit("one", "two", "--", "a.txt")...); err == nil || !strings.Contains(err.Error(), "-m MESSAGE -- PATH") {
		t.Errorf("two messages: err=%v out=%q, want an error that shows the form to use", err, out)
	}
}
