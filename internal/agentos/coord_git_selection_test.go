package agentos

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	outgit "github.com/qiangli/yoke/git"
)

func TestGitClaimSelectedPaths(t *testing.T) {
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
	t.Setenv("GIT_INDEX_FILE", "")
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	one, two := filepath.Join(parent, "one"), filepath.Join(parent, "two")
	for _, p := range []string{filepath.Join(one, ".git"), filepath.Join(two, ".git"), filepath.Join(one, "sub")} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(parent, "gitlink")
	if err := os.Symlink(filepath.Join(two, ".git"), link); err != nil {
		t.Fatal(err)
	}
	gitfile := filepath.Join(one, "sub", ".git")
	if err := os.WriteFile(gitfile, []byte("gitdir: "+filepath.Join(two, ".git")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		cwd  string
		args []string
		repo string
		tree string
	}{
		{"plain", one, []string{"add", "a"}, one, ""},
		{"option", one, []string{"--git-dir=" + filepath.Join(two, ".git"), "update-ref", "refs/heads/x", "HEAD"}, two, ""},
		{"link", one, []string{"--git-dir=" + link, "add", "a"}, two, ""},
		{"gitfile", one, []string{"--git-dir=" + gitfile, "add", "a"}, two, ""},
		{"worktree", one, []string{"--git-dir=" + filepath.Join(one, ".git"), "--work-tree=" + two, "reset", "--hard"}, one, two},
		{"chdir", one, []string{"-C", two, "--git-dir=.git", "read-tree", "HEAD"}, two, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, tree, _ := gitClaimPaths(tc.cwd, tc.args)
			if repo != tc.repo || tree != tc.tree {
				t.Fatalf("repo=%q tree=%q; want %q, %q", repo, tree, tc.repo, tc.tree)
			}
		})
	}
	t.Setenv("GIT_DIR", filepath.Join(two, ".git"))
	t.Setenv("GIT_WORK_TREE", one)
	t.Setenv("GIT_INDEX_FILE", "sub/index")
	repo, tree, index := gitClaimPaths(one, []string{"add", "a"})
	if repo != two || tree != one || index != filepath.Join(one, "sub", "index") {
		t.Fatalf("environment: repo=%q tree=%q index=%q", repo, tree, index)
	}
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
	t.Setenv("GIT_INDEX_FILE", "index")
	repo, tree, index = gitClaimPaths(one, []string{"--git-dir=" + filepath.Join(one, ".git"), "--work-tree=" + two, "add", "a"})
	if repo != one || tree != two || index != filepath.Join(two, "index") {
		t.Fatalf("explicit worktree index: repo=%q tree=%q index=%q", repo, tree, index)
	}
}

func TestGitWriteClassificationAndEverydayCalls(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"update-ref", "refs/heads/x", "HEAD"}, false},
		{[]string{"symbolic-ref", "HEAD"}, false},
		{[]string{"symbolic-ref", "HEAD", "refs/heads/x"}, false},
		{[]string{"symbolic-ref", "-d", "refs/heads/x"}, false},
		{[]string{"add", "."}, false},
		{[]string{"read-tree", "HEAD"}, false},
		{[]string{"write-tree"}, false},
		{[]string{"-C", "other", "--git-dir=.git", "add", "."}, false},
		{[]string{"reset", "--hard"}, true},
		{[]string{"reset", "HEAD"}, false},
		{[]string{"checkout", "x"}, false},
		{[]string{"clean", "-fd"}, false},
	} {
		if got := isGitWrite(tc.args); got != tc.want {
			t.Errorf("%v: write=%v, want %v", tc.args, got, tc.want)
		}
	}
	// These forty ordinary forms were reads or already claimed before this
	// change. They retain their classification and each selects one project.
	reads := [][]string{
		{"status"}, {"status", "--short"}, {"log"}, {"log", "-1"},
		{"diff"}, {"diff", "--cached"}, {"show", "HEAD"}, {"rev-parse", "HEAD"},
		{"rev-list", "HEAD"}, {"ls-files"}, {"ls-files", "--stage"}, {"ls-tree", "HEAD"},
		{"merge-base", "HEAD", "HEAD"}, {"blame", "a"}, {"grep", "needle"}, {"cat-file", "-t", "HEAD"},
		{"for-each-ref"}, {"show-ref"}, {"describe"}, {"diff-tree", "HEAD"},
		{"diff-index", "HEAD"}, {"diff-files"}, {"check-ignore", "a"}, {"cherry", "main"},
		{"version"}, {"symbolic-ref", "HEAD"}, {"branch", "--show-current"}, {"tag", "-l"},
		{"worktree", "list"}, {"stash", "list"}, {"config", "--get", "core.bare"}, {"remote", "-v"},
	}
	writes := [][]string{{"commit", "-m", "x"}, {"push"}, {"merge", "x"}, {"rebase", "x"}, {"cherry-pick", "x"}, {"revert", "x"}, {"am", "x"}, {"reset", "--hard"}}
	if len(reads)+len(writes) != 40 {
		t.Fatal("everyday call table must contain forty forms")
	}
	for _, args := range reads {
		if isGitWrite(args) {
			t.Errorf("read asks for a claim: %v", args)
		}
	}
	for _, args := range writes {
		if !isGitWrite(args) {
			t.Errorf("existing write lost its claim: %v", args)
		}
	}
}

func TestGitClaimAsksForWrittenProjects(t *testing.T) {
	setupIsolatedCoord(t)
	t.Setenv("AGENT", "codex")
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
	t.Setenv("GIT_INDEX_FILE", "")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	one := gitDoorProject(t, filepath.Join(base, "one"))
	two := gitDoorProject(t, filepath.Join(base, "two"))
	for _, root := range []string{one, two} {
		if err := os.Mkdir(filepath.Join(root, ".git"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(one)
	prior := coordEnforceFn
	var asked [][]string
	coordEnforceFn = func(roots []string, _ string) error {
		asked = append(asked, append([]string(nil), roots...))
		return nil
	}
	t.Cleanup(func() { coordEnforceFn = prior })
	check := func(args []string, want ...string) {
		t.Helper()
		asked = nil
		if code := coordGuard(args); code != 0 {
			t.Fatalf("%v: guard exit %d", args, code)
		}
		if len(asked) != len(want) {
			t.Fatalf("%v: asked %v, want %v", args, asked, want)
		}
		for i := range want {
			if len(asked[i]) == 0 || asked[i][0] != want[i] {
				t.Fatalf("%v: asked %v, want %v", args, asked, want)
			}
		}
	}
	check([]string{"add", "a"})
	check([]string{"symbolic-ref", "HEAD"})
	check([]string{"--git-dir=" + filepath.Join(two, ".git"), "symbolic-ref", "HEAD", "refs/heads/new"})
	check([]string{"--git-dir=" + filepath.Join(two, ".git"), "update-ref", "refs/heads/x", "HEAD"})
	t.Setenv("GIT_DIR", filepath.Join(two, ".git"))
	check([]string{"read-tree", "HEAD"})
	t.Setenv("GIT_DIR", "")
	check([]string{"--git-dir=" + filepath.Join(one, ".git"), "--work-tree=" + two, "reset", "--hard"}, one, two)
	t.Setenv("GIT_DIR", filepath.Join(one, ".git"))
	t.Setenv("GIT_WORK_TREE", two)
	check([]string{"checkout", "main"})
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
	for _, argv := range [][]string{{"branch", "new"}, {"tag", "new"}, {"switch", "main"}, {"restore", "x"}} {
		check(argv)
	}
	t.Setenv("GIT_INDEX_FILE", filepath.Join(two, ".git", "index"))
	check([]string{"add", "a"}, two)
	check([]string{"read-tree", "HEAD"}, two)
	check([]string{"commit", "-m", "test"}, one, two)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(base, "private-index"))
	check([]string{"add", "a"})
	check([]string{"read-tree", "HEAD"})
	check([]string{"write-tree"})
	if err := os.Mkdir(filepath.Join(one, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(one, "sub"))
	t.Setenv("GIT_INDEX_FILE", "../../private-index")
	check([]string{"add", "a"})
}

func TestForeignIndexProjectMatchesGit(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("/usr/bin/git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v: %s", args[0], err, out)
		}
		return string(out)
	}
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")

	type state struct {
		output, index, ref, reflog string
	}
	check := func(useNative, bare bool) (states []state) {
		dir, err := os.MkdirTemp(base, "index-")
		if err != nil {
			t.Fatal(err)
		}
		one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
		t.Setenv("GIT_INDEX_FILE", "")
		run(base, "init", "-q", "-b", "main", one)
		index := filepath.Join(two, ".git", "index")
		if bare {
			run(base, "init", "-q", "--bare", "-b", "main", two)
			index = filepath.Join(two, "index")
		} else {
			run(base, "init", "-q", "-b", "main", two)
		}
		file := filepath.Join(one, "file")
		if err := os.WriteFile(file, []byte("base"), 0644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_INDEX_FILE", filepath.Join(one, ".git", "index"))
		run(one, "add", "file")
		run(one, "commit", "-qm", "base")
		ordinary, err := os.ReadFile(filepath.Join(one, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_INDEX_FILE", index)
		for _, args := range [][]string{{"read-tree", "HEAD"}, {"add", "file"}, {"commit", "-qam", "change"}} {
			if args[0] != "read-tree" {
				if err := os.WriteFile(file, []byte(args[0]), 0644); err != nil {
					t.Fatal(err)
				}
			}
			roots, ok := gitProjects(one, args, os.Getenv)
			if !ok || !slices.Contains(roots, two) {
				t.Fatal("missing foreign index owner", args[0])
			}
			var output string
			if useNative {
				result, err := outgit.Exec(context.Background(), one, args)
				if err != nil || result.ExitCode != 0 || result.Stderr != "" {
					t.Fatalf("%s: %+v, %v", args[0], result, err)
				}
				output = result.Stdout
			} else {
				output = run(one, args...)
			}
			states = append(states, state{output, run(one, "ls-files", "--stage"),
				run(one, "rev-parse", "HEAD"), run(one, "reflog", "-1", "--format=%H %gs")})
			original, err := os.ReadFile(filepath.Join(one, ".git", "index"))
			if err != nil || !bytes.Equal(original, ordinary) {
				t.Fatal("default index changed")
			}
		}
		return states
	}
	for _, bare := range []bool{false, true} {
		host, native := check(false, bare), check(true, bare)
		for i := range host {
			if host[i] != native[i] {
				t.Errorf("bare=%v, step %d: host %+v; native %+v", bare, i, host[i], native[i])
			}
		}
	}
}
