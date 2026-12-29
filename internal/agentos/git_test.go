package agentos

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Capture the argv at the Cobra handler boundary independently of which
// git verbs the pinned yoke version implements.
func TestGitHandlerArgv(t *testing.T) {
	const remote = "file:///repo"
	for _, want := range [][]string{
		{"ls-remote", "--heads", remote, "refs/heads/main"},
		{"ls-remote", "--tags", remote},
		{"ls-remote", "--exit-code", remote, "refs/heads/missing"},
		{"log", "--format=%H", "-1"},
	} {
		t.Run(strings.Join(want[:2], " "), func(t *testing.T) {
			root := gitCmd()
			target, _, err := root.Find(want)
			if err != nil {
				t.Fatal(err)
			}
			target.RunE = func(cmd *cobra.Command, args []string) error {
				if cmd != root {
					args = append([]string{cmd.Name()}, args...)
				}
				if !slices.Equal(args, want) {
					t.Errorf("git handler received %q, want %q", args, want)
				}
				return nil
			}
			root.SetArgs(want)
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestGitCommandWiring exercises the cobra wiring end-to-end against
// an on-disk tempdir repo. The library logic is covered in
// coreutils/git; this test catches drift between the
// cobra flags / arg shapes and the library API.
func TestGitCommandWiring(t *testing.T) {
	dir := t.TempDir()

	// Construct the top-level command once; reuse for each invocation.
	// We need a fresh tree per invocation because cobra mutates the
	// captured-flag closures, but for these tests we use distinct
	// subtrees so no state leaks.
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

	// init
	out, err := run(t, "init", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Fatalf(".git missing after init: %v", err)
	}

	// Write a file directly; the `add` subcommand resolves paths
	// relative to cwd, so we cd into the tempdir for the rest.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatalf("write a.txt: %v", err)
	}

	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	// add a.txt
	if out, err := run(t, "add", "a.txt"); err != nil || out != "" {
		t.Fatalf("add: err=%v, output=%q; want silent success", err, out)
	}

	// status — should not be clean
	out, err = run(t, "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Changes to be committed") {
		t.Errorf("expected staged-changes header, got:\n%s", out)
	}

	// commit (author flags so we don't need host git config)
	if out, err := run(t,
		"commit",
		"-m", "first",
		"--author-name", "T U",
		"--author-email", "tu@example.com",
	); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}

	// status — clean
	out, err = run(t, "status")
	if err != nil {
		t.Fatalf("status post-commit: %v\n%s", err, out)
	}
	if !strings.Contains(out, "clean") {
		t.Errorf("expected clean message, got:\n%s", out)
	}

	// log
	out, err = run(t, "log", "-n", "5")
	if err != nil {
		t.Fatalf("log: %v\n%s", err, out)
	}
	if !strings.Contains(out, "first") {
		t.Errorf("log missing commit message, got:\n%s", out)
	}

	// branch (list)
	out, err = run(t, "branch")
	if err != nil {
		t.Fatalf("branch list: %v\n%s", err, out)
	}
	if !strings.Contains(out, "* ") {
		t.Errorf("branch list missing current marker, got:\n%s", out)
	}

	// checkout -b feature
	if out, err := run(t, "checkout", "-b", "feature"); err != nil {
		t.Fatalf("checkout -b: %v\n%s", err, out)
	}

	// show HEAD
	out, err = run(t, "show")
	if err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	}
	if !strings.Contains(out, "commit ") || !strings.Contains(out, "Author: T U") {
		t.Errorf("show output malformed:\n%s", out)
	}

	// remote (empty)
	out, err = run(t, "remote")
	if err != nil {
		t.Fatalf("remote: %v\n%s", err, out)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("expected empty remote list, got:\n%s", out)
	}

	// diff (no changes)
	out, err = run(t, "diff")
	if err != nil {
		t.Fatalf("diff: %v\n%s", err, out)
	}
	if out != "" {
		t.Errorf("expected empty diff for clean tree, got %q", out)
	}
}

// TestGitCommitWorkerForms is the regression for story 4c60ebe8: the
// commit forms agents actually type in weave worker scripts
// (commit -q / -qm / --quiet, --allow-empty, --no-verify, and the
// -c identity prefix) must not die on unknown flags — they must
// behave like host git, including refusing an empty commit that
// does not pass --allow-empty.
func TestGitCommitWorkerForms(t *testing.T) {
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
	author := []string{"--author-name", "T U", "--author-email", "tu@example.com"}
	withAuthor := func(args ...string) []string { return append(args, author...) }

	if out, err := run(t, "init", dir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatalf("write a.txt: %v", err)
	}
	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
	if out, err := run(t, "add", "a.txt"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}

	// -qm cluster: quiet means no result line on stdout.
	if out, err := run(t, withAuthor("commit", "-qm", "first")...); err != nil {
		t.Fatalf("commit -qm: %v\n%s", err, out)
	} else if strings.TrimSpace(out) != "" {
		t.Errorf("commit -qm output = %q, want quiet", out)
	}
	// --allow-empty on the now-clean tree; --no-verify accepted.
	if out, err := run(t, withAuthor("commit", "--allow-empty", "--no-verify", "-m", "empty one")...); err != nil {
		t.Fatalf("commit --allow-empty --no-verify: %v\n%s", err, out)
	}
	// The full -c worker form (engine door) also lands.
	if out, err := run(t, "-c", "user.email=w@example.invalid", "-c", "user.name=worker",
		"commit", "-q", "--allow-empty", "-m", "via -c"); err != nil {
		t.Fatalf("-c commit -q --allow-empty: %v\n%s", err, out)
	} else if strings.TrimSpace(out) != "" {
		t.Errorf("-c commit -q output = %q, want quiet", out)
	}
	// The -c identity must be the commit's author, not dropped.
	if out, err := run(t, "show"); err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	} else if !strings.Contains(out, "Author: worker <w@example.invalid>") {
		t.Errorf("-c identity not honored as author:\n%s", out)
	}
	before, err := run(t, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "-c", "user.name=", "commit", "--allow-empty", "-m", "empty name"); err == nil {
		t.Fatalf("empty -c user.name committed: %s", out)
	}
	if after, err := run(t, "rev-parse", "HEAD"); err != nil || after != before {
		t.Fatalf("empty name moved HEAD: %q -> %q (%v)", before, after, err)
	}
	// A non-identity -c key fails loudly, never silently dropped.
	if out, err := run(t, "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "must refuse -c"); err == nil {
		t.Fatalf("commit with unsupported -c key succeeded:\n%s", out)
	} else if !strings.Contains(err.Error(), "commit.gpgsign") {
		t.Errorf("unsupported -c error = %v, want it to name the key", err)
	}
	// Without --allow-empty a clean-tree commit still refuses.
	if out, err := run(t, withAuthor("commit", "-m", "must refuse")...); err == nil {
		t.Fatalf("clean-tree commit without --allow-empty succeeded:\n%s", out)
	}
	// --quiet long form.
	if out, err := run(t, withAuthor("commit", "--quiet", "--allow-empty", "-m", "long quiet")...); err != nil {
		t.Fatalf("commit --quiet --allow-empty: %v\n%s", err, out)
	} else if strings.TrimSpace(out) != "" {
		t.Errorf("commit --quiet output = %q, want quiet", out)
	}

	out, err := run(t, "log", "--oneline")
	if err != nil {
		t.Fatalf("log --oneline: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], "long quiet") || !strings.Contains(lines[3], "first") {
		t.Errorf("log = %q, want 4 commits newest-first ending at 'first'", out)
	}
}

// TestGitQuietWorkerForms is the regression for story 39669b0d: the
// cobra-typed checkout/push/pull/fetch verbs must serve the -q forms
// scripts actually use (ycode/scripts/ci-remote.sh: `fetch -q`,
// `checkout -q --detach <rev>`), quiet meaning no result line.
// --detach is honored for revision args (the existing detached-HEAD
// path) and refused loudly for branch names, where native detach is
// not implemented — never silently switch attached instead.
func TestGitQuietWorkerForms(t *testing.T) {
	rootDir := t.TempDir()
	origin := filepath.Join(rootDir, "origin")
	clone := filepath.Join(rootDir, "clone")
	run := func(t *testing.T, cwd string, args ...string) (string, error) {
		t.Helper()
		prev, err := os.Getwd()
		if err != nil {
			t.Fatalf("getwd: %v", err)
		}
		if cwd != "" {
			if err := os.Chdir(cwd); err != nil {
				t.Fatalf("chdir %s: %v", cwd, err)
			}
		}
		defer func() { _ = os.Chdir(prev) }()
		root := gitCmd()
		buf := &bytes.Buffer{}
		root.SetOut(buf)
		root.SetErr(buf)
		root.SetArgs(args)
		err = root.Execute()
		return buf.String(), err
	}
	quietOK := func(t *testing.T, what string, out string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v\n%s", what, err, out)
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("%s output = %q, want quiet", what, out)
		}
	}
	commitFile := func(t *testing.T, cwd, name, body, msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cwd, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if out, err := run(t, cwd, "add", "-A"); err != nil {
			t.Fatalf("add -A: %v\n%s", err, out)
		}
		if out, err := run(t, cwd, "commit", "-qm", msg, "--author-name", "T", "--author-email", "t@e"); err != nil {
			t.Fatalf("commit %q: %v\n%s", msg, err, out)
		}
	}

	if out, err := run(t, "", "init", origin); err != nil {
		t.Fatalf("init origin: %v\n%s", err, out)
	}
	commitFile(t, origin, "README.md", "seed\n", "seed")
	if out, err := run(t, "", "clone", origin, clone); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	branchOut, err := run(t, clone, "branch")
	if err != nil {
		t.Fatalf("branch: %v\n%s", err, branchOut)
	}
	base := ""
	for _, line := range strings.Split(branchOut, "\n") {
		if strings.HasPrefix(line, "* ") {
			base = strings.TrimSpace(strings.TrimPrefix(line, "* "))
		}
	}
	if base == "" {
		t.Fatalf("no current branch in clone:\n%s", branchOut)
	}

	// checkout -q: branch switch succeeds silently; without -q the
	// result line still prints (quiet is the only change).
	out, err := run(t, clone, "checkout", "-q", "-b", "qtest")
	quietOK(t, "checkout -q -b qtest", out, err)
	out, err = run(t, clone, "checkout", base)
	if err != nil {
		t.Fatalf("checkout %s: %v\n%s", base, err, out)
	}
	if !strings.Contains(out, "Switched to branch") {
		t.Errorf("non-quiet checkout output = %q, want result line", out)
	}
	out, err = run(t, clone, "checkout", "--quiet", "qtest")
	quietOK(t, "checkout --quiet qtest", out, err)

	// The surveyed ci-remote form: -q --detach at a revision.
	sha, err := run(t, clone, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v\n%s", err, sha)
	}
	out, err = run(t, clone, "checkout", "-q", "--detach", strings.TrimSpace(sha))
	quietOK(t, "checkout -q --detach <sha>", out, err)
	out, err = run(t, clone, "checkout", "-q", "--detach", base)
	quietOK(t, "checkout --detach at a branch", out, err)
	out, err = run(t, clone, "branch", "--show-current")
	quietOK(t, "no current branch after checkout --detach", out, err)
	out, err = run(t, clone, "checkout", "-q", "qtest")
	quietOK(t, "checkout -q qtest (reattach)", out, err)

	// push -q publishes the new branch to the local origin silently.
	commitFile(t, clone, "q.txt", "q\n", "q work")
	out, err = run(t, clone, "push", "-q", "origin", "qtest")
	quietOK(t, "push -q origin qtest", out, err)
	out, err = run(t, origin, "branch")
	if err != nil {
		t.Fatalf("origin branch: %v\n%s", err, out)
	}
	if !strings.Contains(out, "qtest") {
		t.Fatalf("push -q did not publish qtest to origin:\n%s", out)
	}

	// fetch -q, then pull -q fast-forwards silently.
	if out, err := run(t, origin, "checkout", "-q", "qtest"); err != nil {
		t.Fatalf("origin checkout qtest: %v\n%s", err, out)
	}
	commitFile(t, origin, "q2.txt", "q2\n", "q2 work")
	out, err = run(t, clone, "fetch", "-q", "origin")
	quietOK(t, "fetch -q origin", out, err)
	out, err = run(t, clone, "pull", "-q", "origin", "qtest")
	quietOK(t, "pull -q origin qtest", out, err)
	if body, err := os.ReadFile(filepath.Join(clone, "q2.txt")); err != nil || string(body) != "q2\n" {
		t.Fatalf("pull -q did not integrate q2.txt: body=%q err=%v", body, err)
	}
}

// TestGitAddRequiresPathOrAllFlag verifies that `bashy git add` with
// no args and no -A errors out cleanly instead of silently doing
// nothing.
func TestGitAddRequiresPathOrAllFlag(t *testing.T) {
	dir := t.TempDir()
	root := gitCmd()
	buf := &bytes.Buffer{}
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs([]string{"init", dir})
	if err := root.Execute(); err != nil {
		t.Fatalf("init: %v\n%s", err, buf.String())
	}

	prev, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	root = gitCmd()
	buf.Reset()
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs([]string{"add"})
	if err := root.Execute(); err == nil {
		t.Errorf("expected error for bare 'add', got nil")
	}
}

// TestGitParityVerbsWiring exercises the cobra wiring of the parity
// verbs (merge, merge-base, rev-list, config, tag, reset, rm,
// ls-files, blame, grep, diff <rev> <rev>, show --no-patch). The
// behavior itself is covered in coreutils/git; this catches
// flag/arg drift.
func TestGitParityVerbsWiring(t *testing.T) {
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

	if out, err := run(t, "init", dir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	prev, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	commit := func(t *testing.T, file, content, msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
		if out, err := run(t, "add", file); err != nil {
			t.Fatalf("add: %v\n%s", err, out)
		}
		if out, err := run(t, "commit", "-m", msg, "--author-name", "T", "--author-email", "t@e"); err != nil {
			t.Fatalf("commit: %v\n%s", err, out)
		}
	}
	commit(t, "a.txt", "line1\n", "first")
	commit(t, "a.txt", "line1\nline2\n", "second")

	// config set + get
	if out, err := run(t, "config", "user.name", "Wire Test"); err != nil {
		t.Fatalf("config set: %v\n%s", err, out)
	}
	out, err := run(t, "config", "user.name")
	if err != nil || !strings.Contains(out, "Wire Test") {
		t.Errorf("config get: %v\n%s", err, out)
	}

	// tag create + list + delete
	if out, err := run(t, "tag", "v1.0.0"); err != nil {
		t.Fatalf("tag: %v\n%s", err, out)
	}
	out, err = run(t, "tag")
	if err != nil || !strings.Contains(out, "v1.0.0") {
		t.Errorf("tag list: %v\n%s", err, out)
	}
	if out, err := run(t, "tag", "-d", "v1.0.0"); err != nil {
		t.Fatalf("tag -d: %v\n%s", err, out)
	}

	// merge fast-forward via a feature branch
	if out, err := run(t, "checkout", "-b", "feature"); err != nil {
		t.Fatalf("checkout -b: %v\n%s", err, out)
	}
	commit(t, "feat.txt", "feature\n", "feature work")
	if out, err := run(t, "checkout", "master"); err != nil {
		// go-git default branch is master; fall back to main
		if out2, err2 := run(t, "checkout", "main"); err2 != nil {
			t.Fatalf("checkout default branch: %v %v\n%s%s", err, err2, out, out2)
		}
	}
	out, err = run(t, "merge", "feature")
	if err != nil || !strings.Contains(out, "Fast-forward") {
		t.Fatalf("merge: %v\n%s", err, out)
	}

	// merge-base + rev-list --count
	out, err = run(t, "merge-base", "HEAD", "feature")
	if err != nil || len(strings.TrimSpace(out)) != 40 {
		t.Errorf("merge-base: %v\n%s", err, out)
	}
	out, err = run(t, "rev-list", "--count", "HEAD")
	if err != nil || strings.TrimSpace(out) != "3" {
		t.Errorf("rev-list --count HEAD: %v\n%s", err, out)
	}

	// ls-files
	out, err = run(t, "ls-files")
	if err != nil || !strings.Contains(out, "a.txt") || !strings.Contains(out, "feat.txt") {
		t.Errorf("ls-files: %v\n%s", err, out)
	}

	// blame: host git's format is not reproduced natively, so it fails
	// loudly and names the refused form rather than print a lookalike.
	if _, err = run(t, "blame", "-L", "2,2", "a.txt"); err == nil || !strings.Contains(err.Error(), "nothing was changed") || strings.Contains(err.Error(), "--external") {
		t.Errorf("blame: want a native refusal, got %v", err)
	}

	// grep hit and miss (miss exits non-zero, like git grep); line
	// numbers only with -n, as in host git
	out, err = run(t, "grep", "-n", "line2")
	if err != nil || !strings.Contains(out, "a.txt:2:line2") {
		t.Errorf("grep: %v\n%s", err, out)
	}
	if _, err = run(t, "grep", "no-such-string-anywhere"); err == nil {
		t.Errorf("grep miss: expected non-zero")
	}

	// diff between revisions emits a real patch
	out, err = run(t, "diff", "HEAD~2", "HEAD")
	if err != nil || !strings.Contains(out, "+line2") {
		t.Errorf("diff revs: %v\n%s", err, out)
	}

	// show includes the patch; --no-patch suppresses it
	out, err = run(t, "show", "HEAD~1")
	if err != nil || !strings.Contains(out, "+line2") {
		t.Errorf("show with patch: %v\n%s", err, out)
	}
	out, err = run(t, "show", "--no-patch", "HEAD~1")
	if err != nil || strings.Contains(out, "+line2") {
		t.Errorf("show --no-patch: %v\n%s", err, out)
	}

	// rm --cached keeps the file on disk
	if out, err := run(t, "rm", "--cached", "feat.txt"); err != nil || out != "rm 'feat.txt'\n" {
		t.Fatalf("rm --cached: err=%v, output=%q; want git's own line", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "feat.txt")); err != nil {
		t.Errorf("rm --cached deleted the file: %v", err)
	}

	// reset --hard back to the tip (also re-tracks nothing; just wiring)
	out, err = run(t, "reset", "--hard", "HEAD")
	if err != nil || !strings.Contains(out, "HEAD is now at") {
		t.Errorf("reset --hard: %v\n%s", err, out)
	}
}

// TestGitUnimplementedVerbsError verifies the post-S252.6 dispatch contract:
// verbs the native engine cannot serve fail with a workaround hint (and an
// --external pointer), verbs it serves but rejects for the given form surface
// the engine's own loud refusal, and genuinely unknown verbs get a pointer
// to --help. Native-by-default: no host binary is consulted without the flag.
func TestGitUnimplementedVerbsError(t *testing.T) {
	// Engine dispatch is real: bare `stash` would snapshot a dirty repo,
	// so run everything from an empty non-repo directory (never the
	// checkout under test, never anywhere DetectDotGit can escape to
	// a repo — t.TempDir() has no repo parents).
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	if err := os.Chdir(empty); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(prev) }()
	run := func(args ...string) (string, error) {
		root := gitCmd()
		buf := &bytes.Buffer{}
		root.SetOut(buf)
		root.SetErr(buf)
		// Cobra interprets nil as os.Args[1:]. Bare git has an empty argv.
		root.SetArgs(append([]string{}, args...))
		err := root.Execute()
		return buf.String(), err
	}

	for verb, wantHint := range map[string]string{
		"rebase": "merge <base>",
		"stash":  "push/pop/apply/list/drop/show/clear run natively",
	} {
		_, err := run(verb)
		if err == nil {
			t.Fatalf("%s: expected error", verb)
		}
		if !strings.Contains(err.Error(), "not served") || !strings.Contains(err.Error(), wantHint) {
			t.Errorf("%s: error missing not-served note or hint %q:\n%v", verb, wantHint, err)
		}
	}

	// Engine-dispatched but rejected for the form: `stash drop` reaches
	// the engine (no repo touched) and comes back loud with the hint.
	if _, err := run("stash", "drop"); err == nil || !strings.Contains(err.Error(), "push/pop/apply/list/drop/show/clear run natively") {
		t.Errorf("stash drop: %v", err)
	}

	// `clean` with no mode flag refuses like host git (fatal 128), even
	// with no repository involved.
	if out, err := run("clean"); err == nil || !strings.Contains(err.Error(), "exit status 128") || !strings.Contains(out, "requireForce") {
		t.Errorf("clean: out=%q err=%v", out, err)
	}

	// Flags meant for the unimplemented verb don't derail the message.
	if _, err := run("rebase", "-i", "main"); err == nil || !strings.Contains(err.Error(), "not served") {
		t.Errorf("rebase -i: %v", err)
	}

	// Truly unknown verbs carry the engine's refusal too.
	if _, err := run("frobnicate"); err == nil || !strings.Contains(err.Error(), "nothing was changed") || strings.Contains(err.Error(), "--external") {
		t.Errorf("frobnicate: %v", err)
	}

	// Bare `bashy git` prints help, no error.
	out, err := run()
	if err != nil || !strings.Contains(out, "self-contained git client") {
		t.Errorf("bare git: err=%v out:\n%s", err, out)
	}
}

func TestGitBootstrapRemoteWorkflow(t *testing.T) {
	rootDir := t.TempDir()
	origin := filepath.Join(rootDir, "origin")
	clone := filepath.Join(rootDir, "clone")

	run := func(t *testing.T, cwd string, args ...string) (string, error) {
		t.Helper()
		prev, err := os.Getwd()
		if err != nil {
			t.Fatalf("getwd: %v", err)
		}
		if cwd != "" {
			if err := os.Chdir(cwd); err != nil {
				t.Fatalf("chdir %s: %v", cwd, err)
			}
		}
		defer func() { _ = os.Chdir(prev) }()

		cmd := gitCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetArgs(args)
		err = cmd.Execute()
		return buf.String(), err
	}
	commitFile := func(t *testing.T, cwd, name, body, msg string) {
		t.Helper()
		full := filepath.Join(cwd, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if out, err := run(t, cwd, "add", "-A"); err != nil {
			t.Fatalf("add -A: %v\n%s", err, out)
		}
		if out, err := run(t, cwd, "commit", "-m", msg, "--author-name", "T", "--author-email", "t@e"); err != nil {
			t.Fatalf("commit %q: %v\n%s", msg, err, out)
		}
	}

	if out, err := run(t, "", "init", origin); err != nil {
		t.Fatalf("init origin: %v\n%s", err, out)
	}
	commitFile(t, origin, "README.md", "main\n", "main seed")
	if out, err := run(t, origin, "checkout", "-b", "topic"); err != nil {
		t.Fatalf("checkout -b topic: %v\n%s", err, out)
	}
	commitFile(t, origin, "topic.txt", "topic\n", "topic seed")

	shallowClone := filepath.Join(rootDir, "shallow")
	out, err := run(t, "", "clone", "--quiet", "--depth", "1", origin, shallowClone)
	if err == nil || !strings.Contains(err.Error(), "shallow") {
		t.Fatalf("local shallow clone should report transport shallow limitation, err=%v out=%s", err, out)
	}

	out, err = run(t, "", "clone", "--quiet", "--branch", "topic", "--single-branch", origin, clone)
	if err != nil {
		t.Fatalf("clone topic: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Cloned into") {
		t.Fatalf("clone output missing success message:\n%s", out)
	}
	out, err = run(t, clone, "branch")
	if err != nil {
		t.Fatalf("branch in clone: %v\n%s", err, out)
	}
	if !strings.Contains(out, "* topic") {
		t.Fatalf("clone did not check out topic branch:\n%s", out)
	}
	sha, err := run(t, clone, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v\n%s", err, sha)
	}
	out, err = run(t, clone, "checkout", strings.TrimSpace(sha))
	if err != nil {
		t.Fatalf("checkout detached SHA: %v\n%s", err, out)
	}
	if !strings.Contains(out, "HEAD is now at "+sha[:7]) {
		t.Fatalf("checkout SHA should report where HEAD is:\n%s", out)
	}
	out, err = run(t, clone, "checkout", "-B", "topic-reset")
	if err != nil {
		t.Fatalf("checkout -B: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Switched to a new branch 'topic-reset'") {
		t.Fatalf("checkout -B output:\n%s", out)
	}

	if out, err := run(t, origin, "checkout", "-B", "later"); err != nil {
		t.Fatalf("checkout -B later: %v\n%s", err, out)
	}
	commitFile(t, origin, "later.txt", "later\n", "later seed")
	out, err = run(t, clone, "fetch", "--no-tags", "origin", "later:later")
	if err != nil {
		t.Fatalf("fetch refspec: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Fetched from origin") && !strings.Contains(out, "Already up to date") {
		t.Fatalf("fetch output missing success message:\n%s", out)
	}
	out, err = run(t, clone, "branch")
	if err != nil {
		t.Fatalf("branch after fetch: %v\n%s", err, out)
	}
	if !strings.Contains(out, "later") {
		t.Fatalf("fetched refspec did not create local later branch:\n%s", out)
	}
	out, err = run(t, clone, "checkout", "later")
	if err != nil {
		t.Fatalf("checkout fetched branch: %v\n%s", err, out)
	}
	if body, err := os.ReadFile(filepath.Join(clone, "later.txt")); err != nil || string(body) != "later\n" {
		t.Fatalf("fetched branch worktree mismatch body=%q err=%v", body, err)
	}
}

func TestSplitGitExternal(t *testing.T) {
	cases := []struct {
		name     string
		argv     []string
		external bool
		rest     []string
		wantErr  string
	}{
		{"no flag defaults internal", []string{"status", "--short"}, false, []string{"status", "--short"}, ""},
		{"bare flag selects external", []string{"--external", "log", "--oneline"}, true, []string{"log", "--oneline"}, ""},
		{"flag after verb", []string{"log", "--external", "--oneline"}, true, []string{"log", "--oneline"}, ""},
		{"explicit true", []string{"--external=true", "status"}, true, []string{"status"}, ""},
		{"explicit false stays internal", []string{"--external=false", "status"}, false, []string{"status"}, ""},
		{"last occurrence wins", []string{"--external", "--external=false", "status"}, false, []string{"status"}, ""},
		{"path after separator stays literal", []string{"ls-files", "--", "--external"}, false, []string{"ls-files", "--", "--external"}, ""},
		{"other dashes untouched", []string{"-C", "/tmp", "status"}, false, []string{"-C", "/tmp", "status"}, ""},
		{"bad value fails loudly", []string{"--external=maybe", "status"}, false, nil, "--external"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			external, rest, err := splitGitExternal(tc.argv)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("argv %q: expected error naming %q, got %v", tc.argv, tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("argv %q: unexpected error: %v", tc.argv, err)
			}
			if external != tc.external {
				t.Fatalf("argv %q: external=%v, want %v", tc.argv, external, tc.external)
			}
			if len(rest) != len(tc.rest) {
				t.Fatalf("argv %q: rest=%q, want %q", tc.argv, rest, tc.rest)
			}
			for i := range rest {
				if rest[i] != tc.rest[i] {
					t.Fatalf("argv %q: rest=%q, want %q", tc.argv, rest, tc.rest)
				}
			}
		})
	}
}

func TestGitStatusShortPassthrough(t *testing.T) {
	// `status --short` must reach the engine's porcelain form, not die
	// on flag parsing: the shell shims bare `git status --short` here.
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(prev) }()
	run := func(args ...string) (string, error) {
		root := gitCmd()
		buf := &bytes.Buffer{}
		root.SetOut(buf)
		root.SetErr(buf)
		root.SetArgs(args)
		err := root.Execute()
		return buf.String(), err
	}
	if _, err := run("init"); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--short", "-s", "--porcelain"} {
		out, err := run("status", flag)
		if err != nil {
			t.Fatalf("status %s: %v", flag, err)
		}
		if !strings.Contains(out, "?? new.txt") {
			t.Fatalf("status %s: expected porcelain untracked line, got %q", flag, out)
		}
	}
}

func TestGitCachedDiffAndExternalFallback(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH (needed to check patch application and host fallback)")
	}
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
	run := func(args ...string) (string, error) {
		root := gitCmd()
		buf := &bytes.Buffer{}
		root.SetOut(buf)
		root.SetErr(buf)
		root.SetArgs(args)
		err := root.Execute()
		return buf.String(), err
	}
	if out, err := run("init"); err != nil {
		t.Fatalf("init: %v, %s", err, out)
	}
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run("add", "a.txt"); err != nil || out != "" {
		t.Fatalf("add: err=%v, output=%q", err, out)
	}
	if out, err := run("commit", "-m", "base", "--author-name", "T", "--author-email", "t@e"); err != nil {
		t.Fatalf("commit: %v, %s", err, out)
	}
	if out, err := run("log", "--author=T"); err != nil || !strings.Contains(out, "base") {
		t.Fatalf("native author filter: err=%v, output=%q", err, out)
	}
	if _, err := run("log", "--follow", "--", "a.txt"); err == nil || !strings.Contains(err.Error(), "nothing was changed") || strings.Contains(err.Error(), "--external") {
		t.Fatalf("native log unsupported flag: %v", err)
	}
	if out, err := run("log", "--external=true", "--follow", "--", "a.txt"); err != nil || !strings.Contains(out, "base") {
		t.Fatalf("host log fallback: err=%v, output=%q", err, out)
	}
	if err := os.WriteFile(file, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run("add", "a.txt"); err != nil || out != "" {
		t.Fatalf("add changed file: err=%v, output=%q", err, out)
	}
	patch, err := run("diff", "--cached", "--binary")
	if err != nil || !strings.Contains(patch, "diff --git a/a.txt b/a.txt") || !strings.Contains(patch, "+new") {
		t.Fatalf("diff --cached --binary: err=%v, patch=%q", err, patch)
	}
	staged, err := run("diff", "--staged")
	if err != nil || staged != patch {
		t.Fatalf("diff --staged: err=%v, patch=%q; want %q", err, staged, patch)
	}
	if out, err := exec.Command("git", "reset", "--mixed", "HEAD").CombinedOutput(); err != nil {
		t.Fatalf("host git reset: %v, %s", err, out)
	}
	apply := exec.Command("git", "apply", "--cached", "-")
	apply.Stdin = strings.NewReader(patch)
	if out, err := apply.CombinedOutput(); err != nil {
		t.Fatalf("host git could not apply staged patch: %v, %s\n%s", err, out, patch)
	}
	if out, err := exec.Command("git", "diff", "--cached").Output(); err != nil || !strings.Contains(string(out), "+new") {
		t.Fatalf("applied patch missing from index: err=%v, patch=%s", err, out)
	}

	if out, err := run("diff", "--cached", "--numstat"); err != nil || out != "1\t1\ta.txt\n" {
		t.Fatalf("native numstat: %v %q", err, out)
	}
	// An unsupported native form must require explicit delegation.
	if out, err := run("diff", "--cached", "--word-diff=plain"); err == nil || !strings.Contains(err.Error(), "nothing was changed") || strings.Contains(err.Error(), "--external") {
		t.Fatalf("native refusal: err=%v, output=%q", err, out)
	}
	if out, err := run("diff", "--external=true", "--cached", "--word-diff=plain"); err != nil || !strings.Contains(out, "a.txt") || strings.Contains(out, "unknown flag") {
		t.Fatalf("host fallback: err=%v, output=%q", err, out)
	}
	if out, err := run("--external=true", "diff", "--cached", "--word-diff=plain"); err != nil || !strings.Contains(out, "a.txt") {
		t.Fatalf("host fallback with door flag first: err=%v, output=%q", err, out)
	}
	// Without host git on PATH, an unserved flag must refuse loudly (exit 128,
	// never "unknown flag" or empty success).
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if out, err := run("diff", "--cached", "--word-diff=plain"); err == nil || strings.Contains(err.Error(), "unknown flag") {
		t.Fatalf("no host git refusal: err=%v, out=%q", err, out)
	}
	t.Setenv("PATH", origPath)
}

func TestGitCheckoutFileMatchesHostGit(t *testing.T) {
	repo := gitGlobalsRepo(t)
	host := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	host("branch", "a.txt")
	head := host("symbolic-ref", "HEAD")
	write("staged\n")
	host("add", "a.txt")
	write("unstaged\n")
	want := host("checkout", "--", "a.txt")
	file := filepath.Join(repo, "a.txt")
	expected, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write("unstaged\n")
	out, stderr, code := runGitDoor(t, repo, "checkout", "--", "a.txt")
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("checkout = %d %q %q, want silent success", code, out, stderr)
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, expected) {
		t.Fatalf("file = %q, %v, want %q", got, err, expected)
	}
	if host("symbolic-ref", "HEAD") != head || host("show", ":a.txt") != "staged\n" {
		t.Fatal("checkout -- a.txt changed HEAD or the index")
	}
}

func TestGitSwitchCommitDestination(t *testing.T) {
	repo := gitGlobalsRepo(t)
	host := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %q: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	original := host("symbolic-ref", "HEAD")
	base := host("rev-parse", "HEAD")
	if out, diag, rc := runGitDoor(t, repo, "switch", "-c", "review/X"); rc != 0 {
		t.Fatalf("switch -c: %d %q %q", rc, out, diag)
	}
	host("-c", "user.name=Test", "-c", "user.email=t@example.invalid", "commit", "-qm", "on topic", "--allow-empty")
	if host("symbolic-ref", "HEAD") != "refs/heads/review/X" || host("rev-parse", original) != base || host("rev-parse", "HEAD") == base {
		t.Fatal("next commit did not land exclusively on the new branch")
	}
	if out, diag, rc := runGitDoor(t, repo, "switch", "-C", "review/reset"); rc != 0 {
		t.Fatalf("switch -C: %d %q %q", rc, out, diag)
	}
	for _, args := range [][]string{{"switch", "-c", "review/X"}, {"switch", "--unsupported"}} {
		if _, diag, rc := runGitDoor(t, repo, args...); rc == 0 || diag == "" || host("symbolic-ref", "HEAD") != "refs/heads/review/reset" {
			t.Fatalf("%q did not refuse safely: %d %q", args, rc, diag)
		}
	}
}

func TestGitCommitRepeatedMessagePaths(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"init", "."}, {"config", "user.name", "Fixture"}, {"config", "user.email", "test@example.invalid"},
		{"add", "a"}, {"commit", "-q", "-m", "one, two", "-m", "three", "--", "a"},
	} {
		if args[0] == "add" {
			if err := os.WriteFile("a", []byte("ok"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := gitCmd()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("git", "log", "-1", "--format=%B").Output()
	if err != nil || strings.TrimSpace(string(out)) != "one, two\n\nthree" {
		t.Fatalf("message %q, %v", out, err)
	}
}

func TestGitCommitAmendNoEdit(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("a", []byte("one\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "."}, {"config", "user.name", "Fixture"}, {"config", "user.email", "test@example.invalid"},
		{"add", "a"}, {"commit", "-q", "-m", "original subject\n\noriginal body"},
	} {
		cmd := gitCmd()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if err := os.WriteFile("b", []byte("two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "b"}, {"commit", "-q", "--amend", "--no-edit"},
	} {
		cmd := gitCmd()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	msg, err := exec.Command("git", "log", "-1", "--format=%B").Output()
	if err != nil || strings.TrimSpace(string(msg)) != "original subject\n\noriginal body" {
		t.Fatalf("amended message = %q (err=%v), want original preserved", msg, err)
	}
	count, err := exec.Command("git", "rev-list", "--count", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(count)) != "1" {
		t.Fatalf("commit count = %q (err=%v), want 1", count, err)
	}
	// --no-edit without --amend and without a message is refused.
	cmd := gitCmd()
	cmd.SetArgs([]string{"commit", "--no-edit", "--allow-empty"})
	if err := cmd.Execute(); err == nil {
		t.Fatalf("expected error for --no-edit without --amend or message")
	}
	// --no-edit with -m succeeds (no-op, uses -m), matching host git.
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"commit", "-q", "--allow-empty", "--no-edit", "-m", "msg X"}, "msg X"},
		{[]string{"commit", "-q", "--allow-empty", "--amend", "--no-edit", "-m", "msg Y"}, "msg Y"},
	} {
		c := gitCmd()
		c.SetArgs(tc.args)
		if err := c.Execute(); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		got, err := exec.Command("git", "log", "-1", "--format=%B").Output()
		if err != nil || strings.TrimSpace(string(got)) != tc.want {
			t.Fatalf("%v: message = %q (err=%v), want %q", tc.args, got, err, tc.want)
		}
	}
}

// The front door and the argv engine share one checkout, which keeps local
// work or refuses and changes nothing (umbrella todo 676ed25e).
func TestGitCheckoutKeepsLocalWork(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("host git not found")
	}
	host := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	put := func(t *testing.T, dir, name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	state := func(t *testing.T, dir string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "f"))
		if err != nil {
			t.Fatal(err)
		}
		head, err := os.ReadFile(filepath.Join(dir, ".git", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}
		return string(head) + host(t, dir, "show-ref", "--head") + host(t, dir, "ls-files", "--stage") + host(t, dir, "status", "--porcelain") + string(data)
	}
	for _, tc := range []struct {
		args string
		code int // 0: same result as host git; otherwise refused with this code
	}{
		{"checkout -b x", 0},
		{"checkout -B x", 0},
		{"checkout -B side", 0},
		{"checkout -b x same", 0},
		{"checkout -B side same", 0},
		{"checkout same", 0},
		{"checkout -q same", 0},
		{"checkout -b side", 128},
		{"checkout side", 1},
		{"checkout side~0", 1},
		{"checkout -b x side", 1},
		{"checkout -B x side", 1},
	} {
		t.Run(tc.args, func(t *testing.T) {
			seed := func() string {
				dir := t.TempDir()
				host(t, dir, "init", "-q", "-b", "main")
				put(t, dir, "f", "one\n")
				host(t, dir, "add", "f")
				host(t, dir, "commit", "-qm", "c1", "--date", "2026-01-01T00:00:00Z")
				host(t, dir, "branch", "same")
				host(t, dir, "checkout", "-q", "-b", "side")
				put(t, dir, "f", "two\n")
				host(t, dir, "commit", "-qam", "c2", "--date", "2026-01-01T00:00:00Z")
				host(t, dir, "checkout", "-q", "main")
				put(t, dir, "f", "one\nmine\n")
				host(t, dir, "add", "f")
				return dir
			}
			t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
			own := seed()
			want := state(t, own)
			if tc.code == 0 {
				ref := seed()
				host(t, ref, strings.Fields(tc.args)...)
				want = state(t, ref)
			}
			t.Chdir(own)
			root, out := gitCmd(), &bytes.Buffer{}
			root.SetOut(out)
			root.SetErr(out)
			root.SetArgs(strings.Fields(tc.args))
			err := root.Execute()
			var exit *gitExitError
			switch {
			case tc.code == 0 && err != nil:
				t.Fatalf("%v\n%s", err, out)
			case tc.code != 0 && (!errors.As(err, &exit) || exit.code != tc.code):
				t.Fatalf("err = %v, want exit %d\n%s", err, tc.code, out)
			}
			if got := state(t, own); got != want {
				t.Errorf("left:\n%s\nwant:\n%s", got, want)
			}
		})
	}
	t.Run("clone without a checkout", func(t *testing.T) {
		src, dst := t.TempDir(), filepath.Join(t.TempDir(), "c")
		host(t, src, "init", "-q", "-b", "main")
		put(t, src, "f", "one\n")
		host(t, src, "add", "f")
		host(t, src, "commit", "-qm", "c1")
		host(t, src, "clone", "-q", "--no-checkout", src, dst)
		t.Chdir(dst)
		root := gitCmd()
		root.SetArgs([]string{"checkout", "-q", "-b", "x"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		if got := host(t, dst, "status", "--porcelain"); got != "" {
			t.Errorf("status = %q, want clean", got)
		}
	})
}

func TestGitCommitVerificationAndSigningFlags(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) {
		t.Helper()
		cmd := gitCmd()
		cmd.SetArgs(args)
		if e := cmd.Execute(); e != nil {
			t.Fatal(args, e)
		}
	}
	run("init", ".")
	run("config", "user.name", "test")
	run("config", "user.email", "test@example.com")
	run("config", "commit.gpgSign", "true")
	if e := os.MkdirAll(filepath.Join(".git", "hooks"), 0755); e != nil {
		t.Fatal(e)
	}
	for _, hook := range []string{"pre-commit", "commit-msg"} {
		if e := os.WriteFile(filepath.Join(".git", "hooks", hook), []byte("#!/bin/sh\nexit 1\n"), 0755); e != nil {
			t.Fatal(e)
		}
	}
	for _, flag := range []string{"--no-verify", "-n"} {
		run("commit", flag, "--no-gpg-sign", "--allow-empty", "-m", "verified")
	}
}

func TestGitUserHooksMatchGit(t *testing.T) {
	if _, err := os.Stat("/usr/bin/git"); err != nil {
		t.Skip("requires /usr/bin/git")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	host := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("/usr/bin/git", args...)
		cmd.Dir = dir
		if data, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%v: %v %s", args, e, data)
		}
	}
	hooks := t.TempDir()
	host(hooks, "config", "--global", "user.name", "A")
	host(hooks, "config", "--global", "user.email", "a@b")
	host(hooks, "config", "--global", "core.hooksPath", hooks)
	for _, name := range []string{"post-checkout", "pre-push", "post-merge"} {
		if e := os.WriteFile(filepath.Join(hooks, name), []byte("#!/bin/sh\necho ${0##*/} >> trace\n"), 0755); e != nil {
			t.Fatal(e)
		}
	}
	var want string
	for _, native := range []bool{false, true} {
		root := t.TempDir()
		src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
		host(root, "init", "-qb", "main", src)
		host(src, "commit", "-qm", "initial", "--allow-empty")
		run := func(dir string, args ...string) {
			t.Helper()
			if !native {
				host(dir, args...)
				return
			}
			t.Chdir(dir)
			cmd := gitCmd()
			cmd.SetArgs(args)
			if e := cmd.Execute(); e != nil {
				t.Fatalf("%v: %v", args, e)
			}
		}
		run(root, "clone", "-q", src, dst)
		run(dst, "checkout", "-b", "topic")
		run(dst, "push", "origin", "topic")
		run(dst, "switch", "main")
		host(src, "commit", "-qm", "advance", "--allow-empty")
		run(dst, "pull", "origin", "main")
		data, e := os.ReadFile(filepath.Join(dst, "trace"))
		if e != nil {
			t.Fatal(e)
		}
		if !native {
			want = string(data)
		} else if string(data) != want {
			t.Fatalf("got %q want %q", data, want)
		}
	}
}
