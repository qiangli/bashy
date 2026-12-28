package agentos

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	outgit "github.com/qiangli/yoke/git"
)

func TestGitHooksUnderGuardAndEffects(t *testing.T) {
	if _, err := os.Stat("/usr/bin/git"); err != nil {
		t.Skip("requires host git for parity setup")
	}
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.invalid"}, {"commit", "--allow-empty", "-qm", "base"}} {
		cmd := exec.Command("/usr/bin/git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("host git %v: %v: %s", args, err, out)
		}
	}
	mark := filepath.Join(t.TempDir(), "hook-mark")
	hooks := filepath.Join(root, ".git", "hooks")
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\necho reached >> '"+mark+"'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
	}{
		{"guard"},
		{"effects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(mark)
			var res *outgit.ExecResult
			var runErr error
			call := &nativeDecoratorCall{Name: "commitit", Next: func(ctx context.Context) {
				res, runErr = gitExecOrExternal(ctx, root, []string{"commit", "--allow-empty", "-m", "test"}, false)
			}}
			arg := []interp.DecoratorArg{{Value: "read,write,exec,net,cred"}}
			var err error
			if tc.name == "guard" {
				err = guardDecorator(context.Background(), call, arg)
			} else {
				err = effectsDecorator(os.Stderr)(context.Background(), call, arg)
			}
			_, markErr := os.Stat(mark)
			if err != nil || runErr != nil || res == nil || res.ExitCode != 0 || markErr != nil {
				t.Fatalf("%s: result=%+v err=%v runErr=%v mark=%v", tc.name, res, err, runErr, markErr)
			}
		})
	}
	for _, tc := range []struct {
		name, decorator string
	}{
		{"guarded shell", "@guard"},
		{"declared shell", "@effects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(mark)
			script := tc.decorator + "(\"read,write,exec,net,cred\")\nfunction commitit() { git commit --allow-empty -m shell; }\ncommitit\n"
			err, _, stderr := runDecorated(t, context.Background(), syntax.LangBashPP, script, nil)
			_, markErr := os.Stat(mark)
			if err != nil || markErr != nil {
				t.Fatalf("%s: err=%v mark=%v stderr=%q", tc.name, err, markErr, stderr.String())
			}
		})
	}
	_ = os.Remove(mark)
	t.Setenv(outgit.HostFallbackEnv, "")
	_, _, err := splitGitExternal([]string{gitNeverExternal, "commit", "--allow-empty", "-m", "held"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := gitExecOrExternal(context.Background(), root, []string{"commit", "--allow-empty", "-m", "held"}, false)
	if err != nil || res == nil || res.ExitCode == 0 || !strings.Contains(res.Stderr, "hook") {
		t.Fatalf("writes-only git call: result=%+v err=%v", res, err)
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatalf("writes-only call ran hook: %v", err)
	}
	if res, err := gitExecOrExternal(context.Background(), root, []string{"status", "--short"}, true); err != nil || res == nil || res.ExitCode != 0 {
		t.Fatalf("--external front door: result=%+v err=%v", res, err)
	}
}

// A post-index-change hook exposes the regression: a guarded status used to
// return 126 before Git could run. Exercise each entry door with the same repo.
func TestGitHookCallMatrix(t *testing.T) {
	for _, tc := range []struct {
		name, command, wrapper string
	}{
		{"status guard", "git status --short", "@guard"},
		{"add guard", "git add work.txt", "@guard"},
		{"commit guard", "git commit --allow-empty -m checked", "@guard"},
		{"merge guard", "git merge side", "@guard"},
		{"host git guard", "/usr/bin/git status --short", "@guard"},
		{"host external flag", "git --external status --short", "@guard"},
		{"git-dir guard", "git --git-dir=.git status --short", "@guard"},
		{"env git guard", "env git status --short", "@guard"},
		{"status effects", "git status --short", "@effects"},
		{"commit effects", "git commit --allow-empty -m checked", "@effects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.invalid"}, {"commit", "--allow-empty", "-qm", "base"}, {"branch", "side"}} {
				cmd := exec.Command("/usr/bin/git", args...)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("setup git %v: %v: %s", args, err, out)
				}
			}
			if strings.HasPrefix(tc.name, "merge") {
				for _, args := range [][]string{{"checkout", "-q", "side"}, {"commit", "--allow-empty", "-qm", "side"}, {"checkout", "-q", "main"}, {"commit", "--allow-empty", "-qm", "main"}} {
					cmd := exec.Command("/usr/bin/git", args...)
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("setup merge %v: %v: %s", args, err, out)
					}
				}
			}
			if err := os.WriteFile(filepath.Join(root, "work.txt"), []byte("work\n"), 0644); err != nil {
				t.Fatal(err)
			}
			mark := filepath.Join(root, "hook-mark")
			for _, hook := range []string{"post-index-change", "pre-commit", "pre-merge-commit"} {
				body := "#!/bin/sh\necho " + hook + " >> '" + mark + "'\n"
				if err := os.WriteFile(filepath.Join(root, ".git", "hooks", hook), []byte(body), 0755); err != nil {
					t.Fatal(err)
				}
			}
			script := tc.wrapper + "(\"read,write,exec,net,cred\")\nfunction callGit() { " + tc.command + "; }\ncallGit\n"
			err, _, stderr := runDecorated(t, context.Background(), syntax.LangBashPP, script, nil)
			if tc.name == "host external flag" {
				if err == nil || !strings.Contains(err.Error(), "129") || !strings.Contains(stderr.String(), "unknown option") {
					t.Fatalf("host git --external: %v; stderr=%q", err, stderr.String())
				}
				return
			}
			if err != nil {
				t.Fatalf("%s: %v; stderr=%q", tc.command, err, stderr.String())
			}
			if strings.HasPrefix(tc.name, "commit") || strings.HasPrefix(tc.name, "merge") || strings.HasPrefix(tc.name, "add") {
				if data, err := os.ReadFile(mark); err != nil || len(data) == 0 {
					t.Fatalf("hook did not run: %v, %q", err, data)
				}
			}
		})
	}
}
