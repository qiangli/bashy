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
		name   string
		refuse bool
	}{
		{"guard", true},
		{"effects", false},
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
			if tc.refuse {
				err = guardDecorator(context.Background(), call, arg)
			} else {
				err = effectsDecorator(os.Stderr)(context.Background(), call, arg)
			}
			_, markErr := os.Stat(mark)
			if tc.refuse {
				if err != nil || runErr != nil || res == nil || res.ExitCode == 0 || !os.IsNotExist(markErr) || !strings.Contains(res.Stderr, "hook") {
					t.Fatalf("guard: result=%+v err=%v runErr=%v mark=%v", res, err, runErr, markErr)
				}
			} else if err != nil || runErr != nil || res == nil || res.ExitCode != 0 || markErr != nil {
				t.Fatalf("effects: result=%+v err=%v runErr=%v mark=%v", res, err, runErr, markErr)
			}
		})
	}
	for _, tc := range []struct {
		name, decorator string
		refuse          bool
	}{
		{"guarded shell", "@guard", true},
		{"declared shell", "@effects", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(mark)
			script := tc.decorator + "(\"read,write,exec,net,cred\")\nfunction commitit() { git commit --allow-empty -m shell; }\ncommitit\n"
			err, _, stderr := runDecorated(t, context.Background(), syntax.LangBashPP, script, nil)
			_, markErr := os.Stat(mark)
			if tc.refuse {
				if err == nil || !os.IsNotExist(markErr) || !strings.Contains(stderr.String(), "hook") {
					t.Fatalf("guarded shell: err=%v mark=%v stderr=%q", err, markErr, stderr.String())
				}
			} else if err != nil || markErr != nil {
				t.Fatalf("declared shell: err=%v mark=%v stderr=%q", err, markErr, stderr.String())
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
}
