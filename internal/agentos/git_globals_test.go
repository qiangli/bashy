package agentos

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/yoke/external/gitscm"
	outgit "github.com/qiangli/yoke/git"
)

func gitGlobalsRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	git := gitscm.Path()
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(git, args...).CombinedOutput()
		if err != nil {
			t.Skipf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", repo)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("-C", repo, "add", "a.txt")
	run("-C", repo, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "-m", "init")
	if err := os.WriteFile(filepath.Join(repo, "new.txt"), []byte("n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

// runGitDoor drives the real front-door dispatch in a subprocess whose cwd
// is NOT the repo, like an agent shell calling `bashy git -C DIR ...`.
func runGitDoor(t *testing.T, cwd string, args ...string) (string, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(os.Args[0], "-test.run=^TestGitPassthroughHelper$")
	cmd.Dir = cwd
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Env = append(os.Environ(),
		gitPassthroughHelper+"=1",
		"BASHY_TEST_GIT_VERB=git",
		"BASHY_TEST_GIT_ARGS="+strings.Join(args, "\x1f"),
	)
	code := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

func TestGitDashCExternalStillWorks(t *testing.T) {
	repo := gitGlobalsRepo(t)
	out, errOut, code := runGitDoor(t, t.TempDir(), "--external", "-C", repo, "status", "--short")
	if code != 0 || !strings.Contains(out, "?? new.txt") {
		t.Fatalf("--external -C: code=%d out=%q stderr=%q", code, out, errOut)
	}
}

func TestGitUnappliableGlobalNamesSelection(t *testing.T) {
	repo := gitGlobalsRepo(t)
	_, errOut, code := runGitDoor(t, repo, "--git-dir=x", "status", "--short")
	if code == 0 || !strings.Contains(errOut, "--git-dir") || !strings.Contains(errOut, "nothing was changed") || strings.Contains(errOut, "--external") {
		t.Fatalf("-c natively: want repository selection error, code=%d stderr=%q", code, errOut)
	}
}

func TestSplitGitGlobals(t *testing.T) {
	cases := []struct {
		in      []string
		rest    []string
		dirs    []string
		wantErr string
	}{
		{[]string{"status"}, []string{"status"}, nil, ""},
		{[]string{"-C", "a", "-C", "b", "log", "-1"}, []string{"log", "-1"}, []string{"a", "b"}, ""},
		{[]string{"--no-pager", "-P", "log"}, []string{"log"}, nil, ""},
		{[]string{"log", "-C", "x"}, []string{"log", "-C", "x"}, nil, ""},
		{[]string{"-C"}, nil, nil, "no directory given"},
		{[]string{"-c", "a=b", "-ck=v", "log", "-1"}, []string{"-c", "a=b", "-ck=v", "log", "-1"}, nil, ""},
		{[]string{"-c"}, nil, nil, "requires a value"},
		{[]string{"--git-dir=/x", "log"}, []string{"--git-dir=/x", "log"}, nil, ""},
		{[]string{"--work-tree", "/x", "-C", "d", "--no-pager", "-c", "a=b", "--git-dir", "g", "add", "f"}, []string{"--work-tree=/x", "-c", "a=b", "--git-dir=g", "add", "f"}, []string{"d"}, ""},
		{[]string{"--git-dir"}, nil, nil, "no directory given"},
		{[]string{"--namespace=n", "log"}, nil, nil, "--namespace"},
		{[]string{"--version"}, []string{"--version"}, nil, ""},
	}
	for _, tc := range cases {
		dirs, rest, err := splitGitGlobals(tc.in)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%q: want error %q, got %v", tc.in, tc.wantErr, err)
			}
			continue
		}
		if err != nil || strings.Join(rest, "\x00") != strings.Join(tc.rest, "\x00") || strings.Join(dirs, "\x00") != strings.Join(tc.dirs, "\x00") {
			t.Errorf("%q: dirs=%q rest=%q err=%v; want dirs=%q rest=%q", tc.in, dirs, rest, err, tc.dirs, tc.rest)
		}
	}
}

// -C is not a git-private chdir: it is rewritten to the one mechanism every
// verb shares, `awd DIR -- bashy git ...` (the end-to-end path re-execs the
// binary, so it is verified on the built bashy, not here).
func TestGitDashCRewritesToAwd(t *testing.T) {
	cases := []struct {
		dirs, rest, want []string
	}{
		{[]string{"/r"}, []string{"log", "-1"}, []string{"/r", "--", "SELF", "git", "log", "-1"}},
		{[]string{"/p", "r"}, []string{"status", "--short"}, []string{"/p", "--", "SELF", "git", "-C", "r", "status", "--short"}},
	}
	for _, tc := range cases {
		got := gitAwdArgs("SELF", tc.dirs, tc.rest)
		if strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") {
			t.Errorf("dirs=%q rest=%q: got %q want %q", tc.dirs, tc.rest, got, tc.want)
		}
	}
}

func TestHasGitConfigOverride(t *testing.T) {
	for in, want := range map[string]bool{"-c": true, "-ck=v": true, "log": false, "--version": false} {
		if got := hasGitConfigOverride([]string{in}); got != want {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}

func TestGitConfigOverrideAndInitQuiet(t *testing.T) {
	dir := t.TempDir()
	res, err := outgit.ExecOrExternal(context.Background(), dir, []string{"init", "-q", "."}, false)
	if err != nil || res.ExitCode != 0 || res.Stdout != "" {
		t.Fatalf("init -q: res=%+v err=%v", res, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{{"add", "a"}, {"-c", "user.name=d3", "-c", "user.email=d3@local", "commit", "-q", "-m", "first"}, {"log", "--oneline"}} {
		res, err = outgit.ExecOrExternal(context.Background(), dir, argv, false)
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("%v: res=%+v err=%v", argv, res, err)
		}
	}
	if !strings.Contains(res.Stdout, "first") {
		t.Fatalf("log: %q", res.Stdout)
	}
}

func TestGitAlternateWorktreeAddDoor(t *testing.T) {
	repo := gitGlobalsRepo(t)
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "a.txt"), []byte("elsewhere\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "index"))
	for _, args := range [][]string{{"read-tree", "HEAD"}, {"--work-tree=" + other, "add", "--", "a.txt"}} {
		if _, stderr, code := runGitDoor(t, repo, args...); code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
	}
	hash, stderr, code := runGitDoor(t, repo, "rev-parse", "--verify", ":a.txt")
	if code != 0 {
		t.Fatal(stderr)
	}
	contents, stderr, code := runGitDoor(t, repo, "cat-file", "blob", strings.TrimSpace(hash))
	if code != 0 || contents != "elsewhere\n" {
		t.Fatal(code, contents, stderr)
	}
}

func TestGitDirAndWorkTreeDoor(t *testing.T) {
	repo := gitGlobalsRepo(t)
	admin, other := filepath.Join(repo, ".git"), t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "a.txt"), []byte("elsewhere\n"), 0644); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(t.TempDir(), "index")
	t.Setenv("GIT_INDEX_FILE", index)
	for _, args := range [][]string{{"--git-dir", admin, "read-tree", "HEAD"}, {"--git-dir=" + admin, "--work-tree", other, "add", "--", "a.txt"}} {
		if _, stderr, code := runGitDoor(t, other, args...); code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
	}
	tree, stderr, code := runGitDoor(t, repo, "write-tree")
	if code != 0 {
		t.Fatal(stderr)
	}
	contents, stderr, code := runGitDoor(t, other, "--git-dir="+admin, "cat-file", "blob", strings.TrimSpace(tree)+":a.txt")
	if code != 0 || contents != "elsewhere\n" {
		t.Fatal(code, contents, stderr)
	}
	if _, stderr, code := runGitDoor(t, other, "--git-dir="+admin, "--work-tree="+other, "commit", "-m", "x"); code == 0 || stderr == "" {
		t.Fatalf("a verb the engine cannot place must refuse: %d %q", code, stderr)
	}
}

func TestGitNativeReadsOnly(t *testing.T) {
	repo := gitGlobalsRepo(t)
	git := gitscm.Path()
	if err := exec.Command(git, "-C", repo, "add", "new.txt").Run(); err != nil {
		t.Fatal(err)
	}
	trap := t.TempDir()
	marker := filepath.Join(trap, "called")
	t.Setenv("MARKER", marker)
	name, body := "git", "#!/bin/sh\necho called >\"$MARKER\"\nexit 42\n"
	if runtime.GOOS == "windows" {
		name, body = "git.cmd", "@echo off\r\necho called > \"%MARKER%\"\r\nexit /b 42\r\n"
	}
	if err := os.WriteFile(filepath.Join(trap, name), []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{{"ls-remote", "."}, {"log", "--format=%h %s"}, {"log", "--format=%s", "--no-merges"}, {"log", "--pretty=format:%H"}, {"diff", "--cached", "--name-only"}, {"diff", "HEAD"}, {"diff", "--", "a.txt"}} {
		want, err := exec.Command(git, append([]string{"-C", repo}, argv...)...).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Run(argv[0], func(t *testing.T) {
			t.Setenv("PATH", trap)
			got, msg, code := runGitDoor(t, repo, argv...)
			if code != 0 || got != string(want) {
				t.Errorf("%q: %d %q %q want %q", argv, code, got, msg, want)
			}
		})
	}
	t.Setenv("PATH", trap)
	for _, argv := range [][]string{{"log", "--format=%s", "--no-merges", "--simplify-merges"}, {"ls-remote", "--upload-pack=other", "."}, {"diff", "--cached", "--name-only", "--word-diff"}} {
		_, msg, code := runGitDoor(t, repo, argv...)
		if code == 0 || !strings.Contains(msg, "nothing was changed") {
			t.Errorf("%q: %d %s", argv, code, msg)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("started git")
	}
}
