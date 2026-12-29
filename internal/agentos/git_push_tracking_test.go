package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/external/gitscm"
)

func TestGitPushSetUpstream(t *testing.T) {
	git, err := exec.LookPath(gitscm.Path())
	if err != nil {
		t.Skip("requires git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	type state struct {
		code           int
		refs, tracking string
	}
	for _, tc := range []struct {
		branch, args, setup string
		dashC               bool
	}{
		{"main", "-u origin main", "", false},
		{"main", "--set-upstream origin main", "", false},
		{"main", "origin main -u", "", false},
		{"main", "-u origin HEAD", "", false},
		{"topic/one", "-u origin topic/one", "", true},
		{"topic/one", "-u origin HEAD", "published", true},
		{"main", "-u origin", "tracked", false},
		{"main", "-u", "tracked", false},
		{"main", "-u origin", "missing", false},
		{"main", "-u", "missing", false},
		{"main", "-u origin", "simple", false},
		{"main", "-u", "simple", false},
		{"topic/one", "-u", "sole", false},
		{"topic/one", "-u fork", "sole", false},
		{"main", "-u", "auto", false},
		{"main", "-u origin", "current", false},
		{"main", "-u fork", "other", false},
	} {
		t.Run(tc.args+"/"+tc.setup, func(t *testing.T) {
			run := func(native bool) state {
				repo, remote := t.TempDir(), t.TempDir()
				host := func(dir string, args ...string) string {
					t.Helper()
					cmd := exec.Command(git, args...)
					cmd.Dir = dir
					out, err := cmd.Output()
					if err != nil {
						t.Fatalf("git %v: %v", args, err)
					}
					return string(out)
				}
				host(remote, "init", "-q", "--bare")
				host(repo, "init", "-q", "-b", tc.branch)
				host(repo, "-c", "user.name=T", "-c", "user.email=t@example.invalid", "commit", "-qm", "base", "--allow-empty")
				name := "origin"
				if tc.setup == "sole" {
					name = "fork"
				}
				host(repo, "remote", "add", name, remote)
				switch tc.setup {
				case "tracked", "other":
					host(repo, "config", "branch."+tc.branch+".remote", name)
					host(repo, "config", "branch."+tc.branch+".merge", "refs/heads/"+tc.branch)
					if tc.setup == "other" {
						remote = t.TempDir()
						host(remote, "init", "-q", "--bare")
						host(repo, "remote", "add", "fork", remote)
					}
				case "simple", "current":
					host(repo, "config", "push.default", tc.setup)
				case "auto":
					host(repo, "config", "push.autoSetupRemote", "true")
				case "published":
					host(repo, "push", "origin", "HEAD")
				}
				marker := filepath.Join(repo, ".git", "hook-ran")
				refuse := tc.setup == "sole" || tc.setup == "simple" || tc.setup == "missing"
				if refuse {
					hook := filepath.Join(repo, ".git", "hooks", "pre-push")
					if err := os.MkdirAll(filepath.Dir(hook), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(hook, []byte("#!/bin/sh\necho invoked >.git/hook-ran\n"), 0755); err != nil {
						t.Fatal(err)
					}
				}
				args := append([]string{"push"}, strings.Fields(tc.args)...)
				cwd := repo
				if tc.dashC {
					cwd = t.TempDir()
					args = append([]string{"-C", repo}, args...)
				}
				var code int
				if native {
					// The test binary lacks the awd shell builtin. Execute the resolved
					// command in its target directory through the same Git dispatch.
					old := gitAwdRun
					defer func() { gitAwdRun = old }()
					gitAwdRun = func(argv []string) int {
						_, msg, status := runGitDoor(t, argv[0], argv[4:]...)
						if status != 0 {
							t.Log(msg)
						}
						return status
					}
					t.Chdir(cwd)
					var msg string
					code, msg = runGitFrontDoor(t, args)
					if refuse && !strings.Contains(msg, "bashy git push -u "+name+" "+tc.branch) {
						t.Errorf("missing upstream advice: %q", msg)
					}
				} else {
					cmd := exec.Command(git, args...)
					cmd.Dir = cwd
					if out, err := cmd.CombinedOutput(); err != nil && (!refuse || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 128) {
						t.Fatalf("%v: %s", err, out)
					}
					code = cmd.ProcessState.ExitCode()
				}
				if refuse {
					if code != 128 {
						t.Errorf("expected refusal, exit %d", code)
					}
					if _, err := os.Stat(marker); !os.IsNotExist(err) {
						t.Error("pre-push ran before refusal")
					}
				}
				var tracking []string
				for line := range strings.SplitSeq(host(repo, "config", "--local", "--list"), "\n") {
					if strings.HasPrefix(line, "branch.") {
						tracking = append(tracking, line)
					}
				}
				return state{
					code:     code,
					refs:     host(remote, "for-each-ref", "--format=%(refname) %(objectname)"),
					tracking: strings.Join(tracking, "\n"),
				}
			}
			want, got := run(false), run(true)
			if got != want {
				t.Errorf("got %+v, git %+v", got, want)
			}
		})
	}
}
