package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Every git command finds the repository above the folder it runs in and
// takes its paths from that folder. Each form runs once with host git and once
// with bashy git, on the same repository.
func TestGitFromASubfolderMatchesHostGit(t *testing.T) {
	host, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no host git on PATH")
	}
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1", "HOME": t.TempDir(),
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
	} {
		t.Setenv(k, v)
	}
	git := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(host, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("host git %q: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(t *testing.T, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	newRepo := func(t *testing.T) string {
		top := filepath.Join(t.TempDir(), "w")
		origin := top + "-origin"
		git(t, ".", "init", "-q", "--bare", "-b", "main", origin)
		git(t, ".", "init", "-q", "-b", "main", top)
		git(t, top, "config", "user.name", "t")
		git(t, top, "config", "user.email", "t@t")
		for _, f := range []string{"f", "d/f", "d/clean", "d/e/g"} {
			write(t, filepath.Join(top, f), "one\n")
		}
		git(t, top, "add", ".")
		git(t, top, "commit", "-qm", "one")
		git(t, top, "branch", "side")
		git(t, top, "remote", "add", "origin", origin)
		git(t, top, "push", "-q", "-u", "origin", "main")
		git(t, top, "tag", "old")
		write(t, filepath.Join(top, "f"), "changed\n")
		write(t, filepath.Join(top, "d/f"), "changed\n")
		write(t, filepath.Join(top, "d/new"), "new\n")
		write(t, filepath.Join(top, "new"), "new\n")
		return top
	}
	state := func(t *testing.T, top string) string {
		// Git 2.48 and later also record origin/HEAD on a fetch.
		log := strings.ReplaceAll(git(t, top, "log", "--all", "--format=%s %D %T"), ", origin/HEAD", "")
		return git(t, top, "status", "--porcelain") + git(t, top, "ls-files", "-s") + log + git(t, top, "config", "--local", "--get-regexp", "^x|^user")
	}
	bashyGit := func(t *testing.T, dir string, args []string) (string, error) {
		t.Helper()
		t.Chdir(dir)
		cmd := gitCmd()
		out := &bytes.Buffer{}
		cmd.SetOut(out)
		cmd.SetErr(out)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}
	for _, line := range []string{
		"add f", "add ./f", "add new", "add ../f", "add e", "add .", "add -A", "add -A .", "add ..",
		"rm clean", "rm ../d/clean", "rm --cached f", "rm -f f", "rm -r e",
		"commit -am all", "reset", "reset --hard", "reset --hard old", "reset --mixed HEAD", "reset --soft HEAD",
		"tag new", "tag -a new -m note", "tag -d old", "config x.y z",
		"merge side", "push", "push origin side", "pull", "fetch", "status", "diff old main",
	} {
		t.Run(line, func(t *testing.T) {
			args := strings.Fields(line)
			want, got := newRepo(t), newRepo(t)
			git(t, filepath.Join(want, "d"), args...)
			if out, err := bashyGit(t, filepath.Join(got, "d"), args); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			w, g := state(t, want), state(t, got)
			if w != g {
				t.Errorf("got:\n%s\nwant:\n%s", g, w)
			}
		})
	}

	// What host git refuses is refused, and nothing changes.
	for _, line := range []string{"rm f", "rm ../f", "add ../../out", "add nope", "rm nope"} {
		t.Run("refused "+line, func(t *testing.T) {
			top := newRepo(t)
			write(t, filepath.Join(top, "..", "out"), "outside\n")
			before := state(t, top)
			if out, err := bashyGit(t, filepath.Join(top, "d"), strings.Fields(line)); err == nil {
				t.Errorf("not refused: %s", out)
			}
			if after := state(t, top); after != before {
				t.Errorf("changed:\n%s", after)
			}
		})
	}

	t.Run("outside a repository", func(t *testing.T) {
		if _, err := bashyGit(t, t.TempDir(), []string{"add", "x"}); err == nil || !strings.Contains(err.Error(), "not a git repository") {
			t.Fatalf("err = %v", err)
		}
	})
}
