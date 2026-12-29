package agentos

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Documented git flags agents reached for and bashy git refused (umbrella
// todo bfdd5763, from ~/.bashy/wishes/flags.jsonl): commit -F, config --get,
// merge/pull --ff-only, fetch --tags, push --tags. Each behaves as git's
// documentation says.
func TestGitAgentFlags(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin")
	clone := filepath.Join(root, "clone")
	run := func(t *testing.T, cwd string, args ...string) (string, error) {
		t.Helper()
		prev, _ := os.Getwd()
		if cwd != "" {
			if err := os.Chdir(cwd); err != nil {
				t.Fatal(err)
			}
		}
		defer func() { _ = os.Chdir(prev) }()
		cmd := gitCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return buf.String(), err
	}
	must := func(t *testing.T, cwd string, args ...string) string {
		t.Helper()
		out, err := run(t, cwd, args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return out
	}
	who := []string{"--author-name", "T", "--author-email", "t@example.com"}
	must(t, "", "init", origin)
	if err := os.WriteFile(filepath.Join(origin, "a"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, origin, "add", "a")

	// commit -F FILE takes the message from the file; -m with -F is refused.
	msg := filepath.Join(root, "msg.txt")
	if err := os.WriteFile(msg, []byte("message from a file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, origin, append([]string{"commit", "-m", "x", "-F", msg}, who...)...); err == nil {
		t.Fatalf("-m with -F accepted: %s", out)
	}
	must(t, origin, append([]string{"commit", "-F", msg}, who...)...)
	if log := must(t, origin, "log", "-1"); !strings.Contains(log, "message from a file") {
		t.Fatalf("commit -F message missing: %s", log)
	}

	// config --get KEY reads like config KEY.
	must(t, origin, "config", "user.name", "Agent Example")
	if got := strings.TrimSpace(must(t, origin, "config", "--get", "user.name")); got != "Agent Example" {
		t.Fatalf("config --get: %q", got)
	}

	must(t, origin, "tag", "v1")
	must(t, "", "clone", origin, clone)

	// merge --ff-only fast-forwards; with --no-ff it is refused.
	if err := os.WriteFile(filepath.Join(origin, "b"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, origin, "add", "b")
	must(t, origin, append([]string{"commit", "-m", "second"}, who...)...)
	must(t, origin, "tag", "v2")
	if out, err := run(t, clone, "merge", "--ff-only", "--no-ff", "origin/main"); err == nil {
		t.Fatalf("--ff-only with --no-ff accepted: %s", out)
	}

	// pull --ff-only and fetch --tags bring the second commit and tag v2.
	must(t, clone, "pull", "--ff-only")
	must(t, clone, "fetch", "--tags")
	if tags := must(t, clone, "tag"); !strings.Contains(tags, "v2") {
		t.Fatalf("fetch --tags did not bring v2: %q", tags)
	}
	if out, err := run(t, clone, "fetch", "--tags", "--no-tags"); err == nil {
		t.Fatalf("--tags with --no-tags accepted: %s", out)
	}

	// push --tags sends a tag made in the clone to the origin.
	must(t, clone, "tag", "v3")
	must(t, clone, "push", "--tags")
	if tags := must(t, origin, "tag"); !strings.Contains(tags, "v3") {
		t.Fatalf("push --tags did not send v3: %q", tags)
	}
}

// fetch --prune deletes the tracking name of a branch that is gone, and only
// that; --tags with pruning on never deletes a tag that only the clone has.
func TestBashyGitFetchPrune(t *testing.T) {
	root := t.TempDir()
	git := func(dir string, args ...string) (string, error) {
		t.Chdir(dir)
		cmd := gitCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return buf.String(), err
	}
	must := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return out
	}
	origin := filepath.Join(root, "origin")
	must(root, "init", "-b", "main", origin)
	must(origin, "commit", "--allow-empty", "-m", "one", "--author-name", "T", "--author-email", "t@example.com")
	must(origin, "tag", "there")
	for i, args := range [][]string{{"--tags"}, {"-p"}, {"--prune"}, {"--prune", "origin"}, {"--prune", "--tags"}, {"--no-prune"}} {
		must(origin, "branch", "gone")
		clone := filepath.Join(root, fmt.Sprint("clone", i))
		must(root, "clone", origin, clone)
		must(clone, "tag", "mine")
		must(clone, "config", "fetch.prune", "true")
		must(origin, "branch", "-D", "gone")
		must(clone, append([]string{"fetch"}, args...)...)
		refs := must(clone, "for-each-ref")
		if got, want := strings.Contains(refs, "origin/gone"), args[0] == "--no-prune"; got != want {
			t.Errorf("fetch %v: tracking branch kept is %v, want %v\n%s", args, got, want, refs)
		}
		for _, ref := range []string{"refs/tags/mine", "refs/tags/there", "refs/remotes/origin/main"} {
			if !strings.Contains(refs, ref) {
				t.Errorf("fetch %v lost %s\n%s", args, ref, refs)
			}
		}
	}
	// One fetch: the branch stays in FETCH_HEAD beside the tag.
	clone := filepath.Join(root, "clone0")
	must(clone, "fetch", "--tags")
	head, err := os.ReadFile(filepath.Join(clone, ".git", "FETCH_HEAD"))
	if err != nil || !strings.Contains(string(head), "branch 'main' of") || strings.Count(string(head), "tag 'there' of") != 1 {
		t.Errorf("FETCH_HEAD after fetch --tags: %v\n%s", err, head)
	}
	if out, err := git(origin, "fetch", "--prune", "--no-prune"); err == nil {
		t.Errorf("--prune with --no-prune accepted: %s", out)
	}
}

// A folder of another user is refused, and the line in the refusal works.
func TestBashyGitOwnerExceptionLineWorks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GIT_CONFIG_GLOBAL", "")
	os.Unsetenv("GIT_CONFIG_GLOBAL")
	dir := filepath.Join(home, "with space")
	git := func(args ...string) (string, error) {
		cmd := gitCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return buf.String(), err
	}
	if out, err := git("init", "-b", "main", dir); err != nil {
		t.Fatal(out, err)
	}
	t.Chdir(dir)
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "true")
	out, err := git("status", "--porcelain")
	if err == nil || !strings.Contains(out, "bashy git config --global --add safe.directory ") {
		t.Fatalf("another owner's folder: %v\n%s", err, out)
	}
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"/elsewhere", filepath.ToSlash(physical)} {
		if out, err := git("config", "--global", "--add", "safe.directory", folder); err != nil {
			t.Fatal(out, err)
		}
	}
	if out, err := git("status", "--porcelain"); err != nil {
		t.Fatalf("after the exception: %v\n%s", err, out)
	}
	if out, _ := git("config", "--global", "--get-all", "safe.directory"); strings.Count(out, "\n") != 2 {
		t.Errorf("safe.directory = %q, want both folders", out)
	}
	if out, err := git("config", "--global", "--add", "user.name", "x"); err == nil {
		t.Errorf("--add for another key accepted: %s", out)
	}
}
