package agentos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	ygit "github.com/qiangli/yoke/git"
)

// The gateway's git-read helpers decide before the engine runs and shape
// what comes back. These tests hold that line: a caller GIT_* message with
// the next step, a refusal that names the harm, and output that is bounded,
// control-free and said aloud when cut.

func TestGatewayGitEnvRefusal(t *testing.T) {
	if got := gatewayGitEnvRefusal(map[string]string{"PATH": "/usr/bin"}); got != "" {
		t.Errorf("plain env refused: %q", got)
	}
	for _, key := range []string{"GIT_DIR", "git_dir", "GIT_CONFIG_COUNT", "GIT_EXTERNAL_DIFF", "GIT_PAGER"} {
		got := gatewayGitEnvRefusal(map[string]string{key: "x"})
		if got == "" || !strings.Contains(got, key) || !strings.Contains(got, "at the machine") {
			t.Errorf("%s: got %q", key, got)
		}
	}
}

func TestGatewayGitReadRefusal(t *testing.T) {
	p := &gatewayPlan{}
	for _, flag := range []string{"--ext-diff", "--output=file", "--no-index", "--config-env=K", "@file", "-z", "-bz", "-zb"} {
		argv := []string{"git", "diff", "HEAD", flag}
		_, got := p.gitReadContext(t.Context(), argv, "")
		if got == "" || !strings.Contains(got, "at the machine") {
			t.Errorf("%s %v: want refusal with next step, got %q", flag, argv, got)
		}
	}
	for _, arg := range []string{"-C", "push"} {
		_, got := p.gitReadContext(t.Context(), []string{"git", arg}, "")
		for _, want := range []string{arg, "status", "diff", "log", "show", "at the machine"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s missing %s: %q", arg, want, got)
			}
		}
	}
}

const gitTestToken = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"

func TestGatewayGitReadOutputBounds(t *testing.T) {
	in := "one\x1b\r\n\ttwo\x07\n" + gitTestToken + "\n" + strings.Repeat("a", gitReadOutputLimit+100)
	stdout, stderr := gatewayGitReadOutput(in, in)
	for _, out := range []string{stdout, stderr} {
		if !strings.HasPrefix(out, "one\n\ttwo\n") || strings.Contains(out, gitTestToken) {
			t.Errorf("unexpected prefix %.70q", out)
		}
		if len(out) < gitReadOutputLimit || len(out) > gitReadOutputLimit+140 || !strings.Contains(out, "remaining output omitted") || !strings.Contains(out, "Run git at the machine") {
			t.Errorf("cut at %d: %.140q", len(out), out[max(0, len(out)-140):])
		}
	}
}

func TestServeGitReadTimeout(t *testing.T) {
	root := t.TempDir()
	ctx := context.WithValue(context.Background(), gatewayGitConfineKey{}, gatewayGitRead{root: root})
	var child context.Context
	serveGitRead(ctx, func(c context.Context) (string, string, int) {
		child = c
		deadline, ok := c.Deadline()
		if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > gitReadTimeLimit || gatewayGitConfineRoot(c) != root {
			t.Fatalf("read context %v", c)
		}
		return "", "", 0
	})
	if child.Err() != context.Canceled {
		t.Fatal("child still live after return")
	}
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	_, _, code := serveGitRead(short, func(c context.Context) (string, string, int) {
		select {
		case <-c.Done():
			if c.Err() != context.DeadlineExceeded {
				t.Error(c.Err())
			}
		case <-time.After(time.Second):
			t.Error("deadline ignored")
		}
		return "", "", 124
	})
	if code != 124 {
		t.Errorf("exit %d", code)
	}
}

func TestGatewayGitChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	ctx, connect := mcpOutpostGatewayServer(t, "")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defaults := filepath.Join(os.Getenv("BASHY_HOME"), "defaults")
	if err := os.MkdirAll(defaults, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaults, "gateway-groups.yaml"), []byte(fmt.Sprintf("workspaces: [%q]\n", root)), 0600); err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(t.TempDir(), "child")
	script := `#!/bin/sh
[ "$BASHY_GIT_CONFINED" = "$PWD" ] && [ -z "$GIT_DIR" ] || exit 42
printf '%s\033\nsecond\n' "$*"
printf '%s\007\n' '` + gitTestToken + `' >&2
`
	if err := os.WriteFile(self, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", self)
	t.Setenv("GIT_DIR", "ambient")
	if !slices.Contains(gatewayChildEnv(nil), "GIT_DIR=ambient") {
		t.Error("other children lost host Git environment")
	}
	plan, err := loadGatewayPlan()
	if err != nil {
		t.Fatal(err)
	}
	if group, _ := plan.classify([]string{"git", "status"}); group != "never" {
		t.Fatalf("unconfined classification: %s", group)
	}
	for i, tc := range []struct{ args, dir, refusal string }{
		{"status", root, ""}, {"diff", root, ""}, {"log", root, ""}, {"show", root, ""},
		{"status -z", root, "Omit -z"}, {"diff HEAD --ext-diff", root, "--ext-diff"}, {"-C . log", root, "-C"}, {"push", root, "push"}, {"merge color", root, `bashy sprint comment N "OK, merge run REPO#ID"`}, {"status", t.TempDir(), "outside an allowed workspace"},
	} {
		key := fmt.Sprintf("git-%d", i)
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), "run_tool", map[string]any{"name": "git", "args": strings.Fields(tc.args), "dir": tc.dir})
		out := mcpVerbDecode(t, res)
		if tc.refusal != "" {
			if out.ExitCode != 126 || out.Stdout != "" || !strings.Contains(out.Stderr, tc.refusal) {
				t.Errorf("%s: %+v", tc.args, out)
			}
		} else if out.ExitCode != 0 || out.Stdout != "git "+tc.args+"\nsecond\n" || out.Stderr == "" || strings.ContainsAny(out.Stderr, "\a") || strings.Contains(out.Stderr, gitTestToken) {
			t.Errorf("%s: %+v", tc.args, out)
		}
	}
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"git-env", "git-env"}), "run_tool", map[string]any{"name": "git", "args": []string{"status"}, "dir": root, "env": map[string]string{"GIT_DIR": "x"}})
	if out := mcpVerbDecode(t, res); out.ExitCode != 126 || !strings.Contains(out.Stderr, "GIT_DIR") {
		t.Errorf("caller environment: %+v", out)
	}
	if err := os.WriteFile(filepath.Join(defaults, "gateway-groups.yaml"), []byte(fmt.Sprintf("workspaces: [%q]\nnames:\n  allow: [git]\n", root)), 0600); err != nil {
		t.Fatal(err)
	}
	res = mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"git-override", "git-override"}), "run_tool", map[string]any{"name": "git", "args": []string{"branch"}, "dir": root})
	if out := mcpVerbDecode(t, res); out.ExitCode == 126 {
		t.Errorf("name rule was overridden: %+v", out)
	}
	res = mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"merge-override", "merge-override"}), "run_tool", map[string]any{"name": "git", "args": []string{"merge", "color"}, "dir": root})
	if out := mcpVerbDecode(t, res); out.ExitCode != 126 || strings.TrimSpace(out.Stderr) != gatewayGitMergeAdvice {
		t.Errorf("remote merge: %+v", out)
	}
	var output strings.Builder
	if code := dispatchGateway(ctx, []string{"plan", "--", "git", "merge", "color"}, &output, &output); code != 126 || strings.TrimSpace(output.String()) != gatewayGitMergeAdvice {
		t.Errorf("pull merge: %d %s", code, output.String())
	}
}

func TestConfinedGitCaptureBounded(t *testing.T) {
	if os.Getenv("BASHY_TEST_CAPTURE_CHILD") == "1" {
		payload := strings.Repeat("x", gitReadOutputLimit+8192)
		fmt.Fprint(os.Stdout, payload)
		fmt.Fprint(os.Stderr, payload)
		return
	}
	t.Setenv("BASHY_TEST_CAPTURE_CHILD", "1")
	ctx := context.WithValue(t.Context(), gatewayGitConfineKey{}, gatewayGitRead{root: t.TempDir()})
	out, errout, code := mcpVerbExec(ctx, []string{os.Args[0], "-test.run=^TestConfinedGitCaptureBounded$"}, "", "")
	if code != 0 || len(out) != gitReadOutputLimit+4096 || len(errout) != gitReadOutputLimit+4096 {
		t.Fatalf("capture: exit %d, lengths %d %d", code, len(out), len(errout))
	}
}

func TestGatewayPullGitAdvice(t *testing.T) {
	for _, verb := range []string{"status", "diff", "log", "show", "merge"} {
		var output strings.Builder
		code := dispatchGateway(t.Context(), []string{"plan", "--", "git", verb}, &output, &output)
		want := "outpost restart"
		if verb == "merge" {
			want = `bashy sprint comment N "OK, merge run REPO#ID"`
		}
		if code != 126 || !strings.Contains(output.String(), want) {
			t.Errorf("%s: %d %s", verb, code, output.String())
		}
	}
}

func gatewayDateChild() {
	i := slices.Index(os.Args, "--")
	if i < 0 || len(os.Args) <= i+2 {
		os.Exit(2)
	}
	dir, _ := os.Getwd()
	res, err := ygit.Exec(context.Background(), dir, os.Args[i+2:])
	if err != nil || res == nil {
		fmt.Fprintln(os.Stderr, "git read failed")
		os.Exit(1)
	}
	fmt.Print(res.Stdout)
	fmt.Fprint(os.Stderr, res.Stderr)
	gatewayChildDone()
	os.Exit(res.ExitCode)
}

// gatewayChildDone lets a measured test read what the child used.
var gatewayChildDone = func() {}

func TestGatewayDateChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	ctx, connect := mcpOutpostGatewayServer(t, "")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defaults := filepath.Join(os.Getenv("BASHY_HOME"), "defaults")
	if err := os.MkdirAll(defaults, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaults, "gateway-groups.yaml"), []byte(fmt.Sprintf("workspaces: [%q]\n", root)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "-q", "--allow-empty", "-m", "first"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %s %v", out, err)
		}
	}
	self := filepath.Join(t.TempDir(), "child")
	script := fmt.Sprintf("#!/bin/sh\nexport BASHY_TEST_DATE_CHILD=1\nexec %s -test.run=^TestGatewayDateChildHelper$ -- \"$@\"\n", shellQuote(os.Args[0]))
	if err := os.WriteFile(self, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", self)
	for i, flag := range []string{"--after=yesterday", "--before=2099-01-01", "--after=unreadable", "--before=unreadable"} {
		key := fmt.Sprintf("date-%d", i)
		out := mcpVerbDecode(t, mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), "run_tool", map[string]any{"name": "git", "args": []string{"log", flag}, "dir": root}))
		if strings.HasSuffix(flag, "unreadable") {
			if out.ExitCode != 1 || !strings.Contains(out.Stderr, "use --since=2026-12-30 or --since=yesterday") {
				t.Errorf("%s: %+v", flag, out)
			}
		} else if out.ExitCode != 0 || !strings.Contains(out.Stdout, "first") {
			t.Errorf("%s: %+v", flag, out)
		}
	}
}

func TestGatewayGitMovingForms(t *testing.T) {
	for _, args := range [][]string{
		{"--no-pager", "merge", "color"}, {"-c", "core.pager=cat", "merge", "color"}, {"-C", ".", "merge", "color"},
		{"pull"}, {"rebase", "topic"}, {"cherry-pick", "HEAD"}, {"reset", "--hard", "HEAD"}, {"am", "patch"}, {"update-ref", "refs/heads/main", "HEAD"}, {"branch", "-f", "main", "HEAD"}, {"push", ".", "HEAD:main"},
	} {
		argv := append([]string{"git"}, args...)
		if !gatewayGitMerge(argv) {
			t.Errorf("not gated: %q", args)
		}
		var output strings.Builder
		code := dispatchGateway(t.Context(), append([]string{"plan", "--"}, argv...), &output, &output)
		if code != 126 || strings.TrimSpace(output.String()) != gatewayGitMergeAdvice {
			t.Errorf("plan %q: %d %s", args, code, output.String())
		}
	}
	for _, args := range [][]string{{"status"}, {"-C", ".", "log"}, {"branch", "--list"}, {"branch", "--list", "feature*"}, {"push", "--dry-run", ".", "main"}} {
		if gatewayGitMerge(append([]string{"git"}, args...)) {
			t.Errorf("unexpected gate: %q", args)
		}
	}
}
