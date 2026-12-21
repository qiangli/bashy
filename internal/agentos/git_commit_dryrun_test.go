package agentos

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Umbrella todos 15e80f9e (commit --dry-run refused as an unknown flag) and
// 8f54451a (GIT_AUTHOR_* ignored; the missing-identity error named no fix).
// Each form behaves as git-commit(1) documents, checked against host git.
func TestGitCommitDryRunAndIdentity(t *testing.T) {
	hostBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("host git not on PATH; the comparison needs it")
	}
	// No identity anywhere: an empty home and no system config.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "")
	}

	repo := t.TempDir()
	t.Chdir(repo)
	run := func(args ...string) (string, error) {
		cmd := gitCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetArgs(args)
		// The dispatcher sets the exit status of a silent git error; cobra's
		// own "Error:" line is not part of what bashy git prints.
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		err := cmd.Execute()
		return buf.String(), err
	}
	host := func(args ...string) (string, int) {
		c := exec.Command(hostBin, args...)
		c.Dir = repo
		out, err := c.CombinedOutput()
		code := 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("host git %v: %v", args, err)
		}
		return string(out), code
	}
	exitOf := func(err error) int {
		var ge *gitExitError
		if errors.As(err, &ge) {
			return ge.code
		}
		if err != nil {
			return -1
		}
		return 0
	}
	head := func() string { out, _ := host("rev-parse", "-q", "--verify", "HEAD"); return out }
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sameAsHost := func(when string, args ...string) {
		t.Helper()
		before := head()
		want, wantCode := host(args...)
		got, err := run(args...)
		if got != want || exitOf(err) != wantCode {
			t.Errorf("%s: git %v\n got (exit %d):\n%s\nwant (exit %d):\n%s", when, args, exitOf(err), got, wantCode, want)
		}
		if head() != before {
			t.Errorf("%s: --dry-run moved HEAD", when)
		}
	}

	if out, c := host("init", "-q", "-b", "main"); c != 0 {
		t.Fatalf("init: %s", out)
	}
	write("a", "a\n")
	if _, err := run("add", "a"); err != nil {
		t.Fatal(err)
	}

	// --dry-run: nothing is committed, output and exit match host git.
	sameAsHost("staged, no commits yet", "commit", "--dry-run", "-m", "x")

	// No identity: the error names the cause and a command that fixes it.
	out, err := run("commit", "-m", "first")
	if err == nil {
		t.Fatalf("commit with no identity succeeded: %s", out)
	}
	for _, want := range []string{"no author identity", "bashy git config --global user.name", "--author-name"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing-identity error lacks %q: %v", want, err)
		}
	}

	// GIT_AUTHOR_NAME / GIT_AUTHOR_EMAIL give the identity, and outrank -c user.*.
	t.Setenv("GIT_AUTHOR_NAME", "Env Author")
	t.Setenv("GIT_AUTHOR_EMAIL", "env@example.test")
	if out, err := run("commit", "-q", "-c", "user.name=Config", "-c", "user.email=config@example.test", "-m", "first"); err != nil {
		t.Fatalf("commit with GIT_AUTHOR_*: %v\n%s", err, out)
	}
	if got, _ := host("log", "-1", "--format=%an <%ae>"); strings.TrimSpace(got) != "Env Author <env@example.test>" {
		t.Errorf("author = %q, want the GIT_AUTHOR_* identity", strings.TrimSpace(got))
	}
	// The explicit flags still win over the environment.
	write("a", "a2\n")
	if _, err := run("add", "a"); err != nil {
		t.Fatal(err)
	}
	if out, err := run("commit", "-q", "--author-name", "Flag", "--author-email", "flag@example.test", "-m", "second"); err != nil {
		t.Fatalf("commit with --author-*: %v\n%s", err, out)
	}
	if got, _ := host("log", "-1", "--format=%an <%ae>"); strings.TrimSpace(got) != "Flag <flag@example.test>" {
		t.Errorf("author = %q, want the --author-* identity", strings.TrimSpace(got))
	}

	sameAsHost("clean tree", "commit", "--dry-run", "-m", "x")
	sameAsHost("clean tree, --allow-empty", "commit", "--dry-run", "--allow-empty", "-m", "x")
	write("b", "b\n")
	sameAsHost("untracked only", "commit", "--dry-run", "-m", "x")
	write("a", "a3\n")
	sameAsHost("unstaged change", "commit", "--dry-run", "-m", "x")
	if _, err := run("add", "a"); err != nil {
		t.Fatal(err)
	}
	sameAsHost("staged change and untracked", "commit", "--dry-run", "-m", "x")

	// From a subdirectory the whole tree is still reported, paths relative.
	if err := os.Mkdir(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("sub/c", "c\n")
	t.Chdir(filepath.Join(repo, "sub"))
	wantSub := func() (string, int) {
		c := exec.Command(hostBin, "commit", "--dry-run", "-m", "x")
		out, err := c.CombinedOutput()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return string(out), ee.ExitCode()
		}
		return string(out), 0
	}
	want, wantCode := wantSub()
	if got, err := run("commit", "--dry-run", "-m", "x"); got != want || exitOf(err) != wantCode {
		t.Errorf("from a subdirectory:\n got (exit %d):\n%s\nwant (exit %d):\n%s", exitOf(err), got, wantCode, want)
	}
	t.Chdir(repo)

	// -a and paths: declined with a way forward, and nothing committed.
	before := head()
	if _, err := run("commit", "--dry-run", "-a", "-m", "x"); err == nil || !strings.Contains(err.Error(), "bashy git add") {
		t.Errorf("commit --dry-run -a: want a refusal that names the fix, got %v", err)
	}
	if head() != before {
		t.Error("commit --dry-run -a moved HEAD")
	}
}
