package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitShortUsage(t *testing.T) {
	dir := t.TempDir()
	for _, verb := range []string{"grep", "log", "status", "diff", "commit", "ls-remote"} {
		out, diag, code := runBashyEntry(t, dir, nil, "git", verb, "-h")
		if code != 129 || !strings.Contains(out, "git "+verb) {
			t.Errorf("%s: %d %q %q", verb, code, out, diag)
		}
	}
}

func TestGitEngineArguments(t *testing.T) {
	dir := t.TempDir()
	fixtureGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("fixture git %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	fixtureGit("init", "-b", "main")
	fixtureGit("-c", "user.name=Fixture", "-c", "user.email=fixture@example.org",
		"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "first")
	fixtureGit("-c", "user.name=Fixture", "-c", "user.email=fixture@example.org",
		"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "second")
	fixtureGit("-c", "tag.gpgSign=false", "tag", "v1")
	head := fixtureGit("rev-parse", "HEAD")

	// A local file URL keeps both entry points offline and exercises
	// the operand immediately after the switch.
	remote := "file://" + filepath.ToSlash(dir)
	if os.PathSeparator == '\\' {
		remote = "file:///" + filepath.ToSlash(dir)
	}
	for _, tc := range []struct {
		name string
		args []string
		out  string
		code int
	}{
		{"short heads", []string{"ls-remote", "-h", remote, "refs/heads/main"}, head + "\trefs/heads/main\n", 0},
		{"heads", []string{"ls-remote", "--heads", remote, "refs/heads/main"}, head + "\trefs/heads/main\n", 0},
		{"tags", []string{"ls-remote", "--tags", remote}, head + "\trefs/tags/v1\n", 0},
		{"exit-code", []string{"ls-remote", "--exit-code", remote, "refs/heads/missing"}, "", 2},
		{"log", []string{"log", "--format=%H", "-1"}, head + "\n", 0},
	} {
		for _, entry := range []string{"bashy", "bashsharp"} {
			t.Run(entry+"/"+tc.name, func(t *testing.T) {
				args := append([]string{"git"}, tc.args...)
				if entry == "bashsharp" {
					args = append([]string{"--bashsharp", "-c", `git "$@"`, "git"}, tc.args...)
				}
				out, diag, code := runBashyEntry(t, dir, nil, args...)
				if code != tc.code || out != tc.out {
					t.Fatalf("%q: got (%q, %d), want (%q, %d); stderr %q", args, out, code, tc.out, tc.code, diag)
				}
			})
		}
	}
}
