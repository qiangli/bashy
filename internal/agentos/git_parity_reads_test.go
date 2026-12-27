package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Run through Dispatch so a Cobra diagnostic on an otherwise silent nonzero
// exit is visible, and no unsupported form can pass by invoking host Git.
func TestGitParityReadsMatchHost(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "global"))
	t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(t.TempDir(), "system"))
	repo := gitGlobalsRepo(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	host := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
		return string(out)
	}
	check := func(code int, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("host git %q: %v %s", args, err, stderr.String())
		}
		out, diag, rc := runGitDoor(t, repo, args...)
		if rc != code || out != stdout.String() || diag != stderr.String() {
			t.Fatalf("%q: got (%q,%q,%d), host (%q,%q,%d)", args, out, diag, rc, stdout.String(), stderr.String(), code)
		}
		return out
	}

	host("config", "--global", "demo.value", "global")
	host("config", "--local", "demo.value", "local")
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_SYSTEM"), []byte("[demo]\nvalue = system\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"--global", "--system", "--local"} {
		check(0, "config", scope, "--get", "demo.value")
		check(1, "config", scope, "--get", "demo.missing")
	}
	check(1, "config", "--get", "demo.missing")

	host("branch", "base")
	host("checkout", "-qb", "topic")
	write("a.txt", "second\n")
	host("add", "a.txt")
	host("-c", "user.name=Test", "-c", "user.email=t@example.invalid", "commit", "-qm", "topic")
	host("checkout", "-q", "base")
	host("-c", "user.name=Test", "-c", "user.email=t@example.invalid", "merge", "--no-ff", "-qm", "merge", "topic")
	host("update-ref", "refs/remotes/origin/main", "HEAD")
	host("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	check(0, "branch", "--contains", "HEAD")
	check(0, "branch", "-r", "--contains", "HEAD")
	check(0, "branch", "-a", "--contains", "HEAD")
	check(0, "show", "-s", "--format=%cI", "HEAD")
	check(0, "show", "-s", "--format=%H %P %s", "HEAD")

	check(0, "diff")
	if err := os.Mkdir(filepath.Join(repo, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("docs/a.md", "staged\n")
	host("add", "docs/a.md")
	write("docs/a.md", "working copy\n")
	write("a.txt", "another change\n")
	check(0, "status", "--short", "docs")
	check(0, "status", "docs")
	patch := check(0, "diff")
	write("changes.patch", patch)
	host("checkout", "--", "docs/a.md", "a.txt")
	host("apply", "--check", "changes.patch")
	if out, diag, rc := runGitDoor(t, repo, "apply", "changes.patch"); rc != 0 || out != "" || diag != "" {
		t.Fatalf("apply = (%q,%q,%d)", out, diag, rc)
	}
	if got := check(0, "diff"); got != patch || got == "" {
		t.Fatalf("patch did not round-trip: %q", got)
	}
}

func TestGitDefaultLongStatus(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := t.TempDir()
	if out, stderr, code := runGitDoor(t, repo, "init", "-q", "-b", "main"); code != 0 {
		t.Fatalf("init: %d %q %q", code, out, stderr)
	}
	if err := os.WriteFile(filepath.Join(repo, "new file"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := runGitDoor(t, repo, "status")
	want := "On branch main\n\nNo commits yet\n\nUntracked files:\n  (use \"git add <file>...\" to include in what will be committed)\n\tnew file\n\nnothing added to commit but untracked files present (use \"git add\" to track)\n"
	if code != 0 || stderr != "" || out != want {
		t.Fatalf("status: %d %q %q, want %q", code, out, stderr, want)
	}
	if _, err := os.Stat("/usr/bin/git"); err == nil {
		cmd := exec.Command("/usr/bin/git", "status")
		cmd.Dir = repo
		host, err := cmd.CombinedOutput()
		if err != nil || string(host) != out {
			t.Fatalf("host status: %v %q, native %q", err, host, out)
		}
	}
}
