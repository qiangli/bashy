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
		{"status -z", root, "Omit -z"}, {"diff HEAD --ext-diff", root, "--ext-diff"}, {"-C . log", root, "-C"}, {"diff --output=x HEAD", root, "--output=x writes a file"}, {"push --dry-run", root, gatewayGitMergeAdvice}, {"push", root, gatewayGitMergeAdvice}, {"merge color", root, gatewayGitMergeAdvice}, {"status", t.TempDir(), "outside an allowed workspace"},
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
	// The name rule does not open more than the read forms: the option list
	// and the caller's environment still decide.
	for i, tc := range []struct {
		args, refusal string
		env           map[string]string
	}{
		{"diff --output=x HEAD", "--output=x writes a file", nil}, {"show --textconv", "--textconv", nil}, {"-C .. status", "-C", nil},
		{"branch --format=%(refname) newbr", gatewayGitMergeAdvice, nil}, {"status", "GIT_SSH_COMMAND", map[string]string{"GIT_SSH_COMMAND": "x"}},
	} {
		key := fmt.Sprintf("git-override-%d", i)
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), "run_tool", map[string]any{"name": "git", "args": strings.Fields(tc.args), "dir": root, "env": tc.env})
		if out := mcpVerbDecode(t, res); out.ExitCode != 126 || out.Stdout != "" || !strings.Contains(out.Stderr, tc.refusal) {
			t.Errorf("name rule, %s: %+v", tc.args, out)
		}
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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	repo := func(config string) string {
		dir := t.TempDir()
		for _, sub := range []string{"objects", "refs/heads"} {
			if err := os.MkdirAll(filepath.Join(dir, ".git", sub), 0700); err != nil {
				t.Fatal(err)
			}
		}
		for name, body := range map[string]string{"HEAD": "ref: refs/heads/main\n", "config": "[core]\n\trepositoryformatversion = 0\n" + config} {
			if err := os.WriteFile(filepath.Join(dir, ".git", name), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	const away = "[remote \"origin\"]\n\turl = https://example.org/repo.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n[remote \"box\"]\n\turl = git@example.org:team/repo.git\n"
	dir := repo(away + "[remote \"near\"]\n\turl = ../other\n[remote \"file\"]\n\turl = file:///tmp/repo\n[remote \"both\"]\n\turl = https://example.org/repo.git\n\tpushurl = /tmp/repo\n[remote \"odd\"]\n\turl = quilltest://example.org/repo\n")
	tests := []struct {
		args    string
		request bool
	}{
		// Pure listings.
		{"branch", false}, {"branch -a", false}, {"branch --all", false}, {"branch -r", false}, {"branch --remotes", false},
		{"branch -v", false}, {"branch -vv", false}, {"branch --verbose", false}, {"branch --show-current", false},
		{"branch --list", false}, {"branch -l", false}, {"branch --list feature*", false}, {"branch -l feature*", false},
		{"branch --contains", false}, {"branch --contains HEAD", false}, {"branch --no-contains=HEAD", false}, {"branch --merged", false},
		{"branch --no-merged HEAD", false}, {"branch --points-at HEAD", false}, {"branch --format=%(refname)", false},
		{"branch --sort -committerdate", false}, {"branch --sort=refname", false}, {"branch --list --format %(refname) feature*", false},
		{"tag", false}, {"tag -l", false}, {"tag --list v*", false}, {"tag --contains HEAD", false}, {"tag --sort=refname", false},
		{"branch topic", true}, {"branch -f main HEAD", true}, {"branch -d topic", true}, {"branch -D topic", true}, {"branch -m old new", true},
		{"branch -M old new", true}, {"branch -c old new", true}, {"branch -C old new", true}, {"branch --delete topic", true},
		{"branch --move old new", true}, {"branch --copy old new", true}, {"branch --set-upstream-to origin/main", true},
		{"branch --unset-upstream", true}, {"branch --edit-description", true}, {"branch --unknown", true}, {"branch --list --unknown", true},
		{"branch --format=%(refname) newbr", true}, {"branch --sort=refname newbr HEAD", true}, {"branch --format %(refname) newbr", true},
		{"branch --format --list newbr", true}, {"branch -v newbr", true}, {"branch --show-current newbr", true}, {"branch --list=x", true},
		{"tag v1", true}, {"tag --sort=refname v1", true}, {"tag -a v1", true}, {"tag -d v1", true}, {"tag -v", true}, {"tag --list -d v1", true},

		// Reads go through the option list of the lowered read.
		{"status", false}, {"diff", false}, {"log", false}, {"show", false}, {"diff --cached", false}, {"log --oneline -3", false},
		{"stash list", false}, {"stash list --oneline", false}, {"stash list -3", false}, {"stash show", false}, {"stash show --stat", false},
		{"stash show -p", false}, {"stash show --patch stash@{0}", false},
		{"reflog", false}, {"reflog show", false}, {"reflog show --oneline", false}, {"reflog show main", false},
		{"worktree list", false}, {"worktree list --porcelain", false}, {"worktree list -v", false}, {"worktree list --porcelain -z", false},
		{"remote", false}, {"remote -v", false}, {"remote --verbose", false},
		{"diff --output=/tmp/x HEAD", true}, {"log --output=/tmp/x -1", true}, {"show --output=/tmp/x HEAD", true}, {"diff --ext-diff", true},
		{"show --textconv", true}, {"diff --external --output=/tmp/x", true}, {"diff --no-index a b", true}, {"status -z", true}, {"log -p", true},
		{"stash", true}, {"stash list --output=x", true}, {"stash list --ext-diff", true}, {"stash list -p", true}, {"stash show --textconv", true},
		{"stash show --output=x", true}, {"stash push", true}, {"stash pop", true}, {"stash drop", true}, {"stash clear", true},
		{"reflog show --output=x", true}, {"reflog expire --all", true}, {"reflog delete HEAD", true}, {"reflog main", true},
		{"worktree list --expire now", true}, {"worktree list --unknown", true}, {"worktree prune", true}, {"worktree remove x", true}, {"worktree", true},
		{"remote remove origin", true}, {"remote get-url origin", true}, {"remote -v show", true},

		// Anything else is a request: other subcommands and every option before the subcommand.
		{"merge topic", true}, {"pull", true}, {"rebase topic", true}, {"cherry-pick HEAD", true}, {"reset --hard HEAD", true},
		{"am patch", true}, {"update-ref refs/heads/main HEAD", true}, {"config core.sshCommand x", true}, {"rev-parse HEAD", true},
		{"-c alias.x=merge x topic", true}, {"-C . merge topic", true}, {"--no-pager merge topic", true}, {"--git-dir .git merge topic", true},
		{"-p merge topic", true}, {"--unknown branch", true}, {"-c core.pager=cat log", true}, {"-ccore.fsmonitor=x status", true},
		{"--config-env=alias.x=X x", true}, {"-C . log", true}, {"--no-pager log", true}, {"-P log", true}, {"--no-pager push origin main", true},
		{"-C . push origin main", true}, {"-C . fetch origin", true}, {"--git-dir .git fetch origin", true}, {"--work-tree=. push origin main", true},
		{"-c remote.origin.url=/tmp/repo push origin main", true},

		// Push: one configured remote on another computer and one branch; --dry-run takes the same checks.
		// An address typed in the command is a request, also the address of a configured remote.
		{"push origin main", false}, {"push box main", false}, {"push -u origin main", false}, {"push --set-upstream origin main", false},
		{"push --dry-run origin main", false}, {"push -n origin main", false}, {"push https://example.org/repo main", true},
		{"push ssh://git@example.org/repo main", true}, {"push git://example.org/repo main", true}, {"push git@example.org:team/repo.git main", true},
		{"push https://example.org/repo.git main", true}, {"push host:path main", true}, {"push -n https://example.org/repo main", true},
		{"push . HEAD:main", true}, {"push ../repo HEAD:main", true}, {"push /tmp/repo HEAD:main", true}, {"push file:///tmp/repo HEAD:main", true},
		{"push FILE:///tmp/repo main", true}, {"push file:/tmp/repo main", true}, {"push C:/repo main", true}, {"push ext::sh main", true},
		{"push quilltest://example.org/repo main", true}, {"push hg://example.org/repo main", true}, {"push -n quilltest://example.org/repo main", true},
		{"push --dry-run ext::sh main", true}, {"push --dry-run . main", true}, {"push -n near main", true},
		{"push near main", true}, {"push file main", true}, {"push both main", true}, {"push odd main", true}, {"push unknown main", true},
		{"push", true}, {"push origin", true}, {"push origin main topic", true}, {"push --dry-run", true},
		{"push --force origin main", true}, {"push -f origin main", true}, {"push --force-with-lease origin main", true}, {"push --tags origin main", true},
		{"push --all origin main", true}, {"push --delete origin main", true}, {"push --no-verify origin main", true},
		{"push --receive-pack=x origin main", true}, {"push --repo=near", true}, {"push --exec x origin", true}, {"push -- origin main", true},

		// Fetch: one configured remote on another computer, no refspec, no tags.
		{"fetch origin", false}, {"fetch box", false}, {"fetch --no-tags origin", false}, {"fetch --quiet origin", false},
		{"fetch --verbose origin", false}, {"fetch --dry-run origin", false},
		{"fetch", true}, {"fetch near", true}, {"fetch file", true}, {"fetch odd", true}, {"fetch unknown", true}, {"fetch .", true},
		{"fetch origin tag v1", true}, {"fetch --tags origin", true}, {"fetch -t origin", true}, {"fetch origin main", true},
		{"fetch --dry-run origin main", true}, {"fetch origin main:refs/remotes/origin/main", true}, {"fetch origin main:main", true},
		{"fetch origin +refs/heads/*:refs/heads/*", true}, {"fetch . topic:main", true}, {"fetch origin main:refs/tags/v1", true},
		{"fetch https://example.org/repo.git", true}, {"fetch https://example.org/repo.git main", true}, {"fetch ext::sh", true},
		{"fetch quilltest://example.org/repo", true}, {"fetch --all", true}, {"fetch --multiple origin box", true},
		{"fetch --prune origin", true}, {"fetch --force origin", true}, {"fetch -f origin", true}, {"fetch --upload-pack=x origin", true},
		{"fetch --update-head-ok origin", true}, {"fetch --refmap=x origin", true}, {"fetch --unknown", true}, {"fetch -- origin", true},
	}
	for _, tc := range tests {
		argv := append([]string{"git"}, strings.Fields(tc.args)...)
		if got := gatewayGitMerge(dir, argv); got != tc.request {
			t.Errorf("%s: request=%v, want %v", tc.args, got, tc.request)
		}
	}

	// What the configuration says decides, and what cannot be read is a request.
	bare := []string{"git", "fetch"}
	named := []string{"git", "push", "origin", "main"}
	dry := []string{"git", "push", "--dry-run", "origin", "main"}
	fetch := []string{"git", "fetch", "origin"}
	origin := func(more string) string { return away + "[remote \"origin\"]\n\t" + more + "\n" }
	for _, tc := range []struct {
		name, config, global, env, legacy string
		argv                              []string
		request                           bool
	}{
		{name: "push away", config: away, argv: named},
		{name: "rewritten here", config: away + "[url \"/tmp/repo/\"]\n\tinsteadOf = https://example.org/\n", argv: named, request: true},
		{name: "push rewritten here", config: away, global: "[url \"file:///tmp/\"]\n\tpushInsteadOf = https://example.org/\n", argv: named, request: true},
		{name: "rewritten to a helper", config: away, global: "[url \"quilltest://example.org/\"]\n\tinsteadOf = https://example.org/\n", argv: named, request: true},
		{name: "fetch rewritten to a helper", config: away + "[url \"ext::sh \"]\n\tinsteadOf = https://example.org/\n", argv: fetch, request: true},
		{name: "rewritten away", config: away, global: "[url \"git@example.org:\"]\n\tinsteadOf = https://example.org/\n", argv: named},
		{name: "global remote here", global: "[remote \"origin\"]\n\tpushurl = ../other\n", config: away, argv: named, request: true},
		{name: "include", config: away + "[include]\n\tpath = more\n", argv: named, request: true},
		{name: "global include", config: away, global: "[includeIf \"gitdir:/\"]\n\tpath = more\n", argv: named, request: true},
		{name: "worktree file", config: away + "[extensions]\n\tworktreeConfig = true\n", argv: named, request: true},
		{name: "helper", config: origin("vcs = x"), argv: named, request: true},
		{name: "receiving program", config: origin("receivepack = /tmp/x"), argv: named, request: true},
		{name: "receiving program, dry run", config: origin("receivepack = /tmp/x"), argv: dry, request: true},
		{name: "helper, dry run", config: origin("vcs = x"), argv: dry, request: true},
		{name: "environment directory", config: away, env: "GIT_DIR", argv: named, request: true},
		{name: "environment value", config: away, env: "GIT_CONFIG_COUNT", argv: named, request: true},
		// The person's own way of signing in is not refused.
		{name: "own sign-in", config: away, global: "[core]\n\tsshCommand = ssh -i ~/.ssh/work\n\taskPass = /usr/bin/ask\n\tgitProxy = /usr/bin/proxy\n[credential]\n\thelper = osxkeychain\n", argv: named},
		{name: "own sign-in, fetch", config: away, global: "[core]\n\tsshCommand = ssh -i ~/.ssh/work\n[credential]\n\thelper = osxkeychain\n", argv: fetch},
		{name: "fetch away", config: away, argv: fetch},
		{name: "fetch default", config: away, argv: bare},
		{name: "fetch default of a branch", config: away + "[branch \"main\"]\n\tremote = box\n", argv: bare},
		{name: "fetch default is a path", config: away + "[branch \"main\"]\n\tremote = ../other\n", argv: bare, request: true},
		{name: "fetch default with one remote here", config: away + "[remote \"near\"]\n\turl = ../other\n", argv: bare, request: true},
		{name: "fetch default without origin", config: "[remote \"box\"]\n\turl = git@example.org:team/repo.git\n", argv: bare, request: true},
		{name: "fetch mirror", config: "[remote \"origin\"]\n\turl = https://example.org/repo.git\n\tfetch = +refs/heads/*:refs/heads/*\n", argv: fetch, request: true},
		{name: "fetch tags by refspec", config: origin("fetch = +refs/tags/*:refs/tags/*"), argv: fetch, request: true},
		{name: "fetch include", config: away + "[include]\n\tpath = more\n", argv: fetch, request: true},
		{name: "fetch helper", config: origin("vcs = x"), argv: fetch, request: true},
		{name: "fetch sending program", config: origin("uploadpack = /tmp/x"), argv: fetch, request: true},
		{name: "fetch prunes", config: origin("prune = true"), argv: fetch},
		{name: "fetch prunes tags", config: origin("pruneTags = true"), argv: fetch, request: true},
		{name: "fetch prunes everywhere", config: away, global: "[fetch]\n\tprune = true\n", argv: fetch},
		{name: "fetch default prunes everywhere", config: away, global: "[fetch]\n\tprune = true\n", argv: bare},
		{name: "fetch prunes tags everywhere", config: away + "[fetch]\n\tpruneTags = true\n", argv: fetch, request: true},
		{name: "fetch tag option", config: origin("tagOpt = --tags"), argv: fetch, request: true},
		{name: "fetch unknown scheme", config: "[remote \"origin\"]\n\turl = quilltest://example.org/repo\n", argv: fetch, request: true},
		{name: "fetch old remote file", config: away, legacy: "remotes/legacy", argv: fetch, request: true},
		{name: "fetch old branch file", config: away, legacy: "branches/legacy", argv: fetch, request: true},
		{name: "push old remote file", config: away, legacy: "remotes/origin", argv: named, request: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(tc.global), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.env != "" {
				t.Setenv(tc.env, "1")
			}
			dir := repo(tc.config)
			if tc.legacy != "" {
				path := filepath.Join(dir, ".git", tc.legacy)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("URL: https://example.org/repo.git\nPull: refs/heads/topic:refs/heads/topic\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if got := gatewayGitMerge(dir, tc.argv); got != tc.request {
				t.Errorf("request=%v, want %v", got, tc.request)
			}
		})
	}
	if !gatewayGitMerge(t.TempDir(), named) || !gatewayGitMerge(t.TempDir(), fetch) {
		t.Error("outside a repository the destination is not readable")
	}
}
