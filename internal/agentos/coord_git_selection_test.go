package agentos

import (
	"os"
	"path/filepath"
	"testing"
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
		{[]string{"update-ref", "refs/heads/x", "HEAD"}, true},
		{[]string{"symbolic-ref", "HEAD"}, false},
		{[]string{"symbolic-ref", "HEAD", "refs/heads/x"}, true},
		{[]string{"symbolic-ref", "-d", "refs/heads/x"}, true},
		{[]string{"add", "."}, true},
		{[]string{"read-tree", "HEAD"}, true},
		{[]string{"write-tree"}, true},
		{[]string{"-C", "other", "--git-dir=.git", "add", "."}, true},
		{[]string{"reset", "--hard"}, true},
		{[]string{"reset", "HEAD"}, false},
		{[]string{"checkout", "x"}, true},
		{[]string{"clean", "-fd"}, true},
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
	check([]string{"add", "a"}, one)
	check([]string{"symbolic-ref", "HEAD"})
	check([]string{"--git-dir=" + filepath.Join(two, ".git"), "symbolic-ref", "HEAD", "refs/heads/new"}, two)
	check([]string{"--git-dir=" + filepath.Join(two, ".git"), "update-ref", "refs/heads/x", "HEAD"}, two)
	t.Setenv("GIT_DIR", filepath.Join(two, ".git"))
	check([]string{"read-tree", "HEAD"}, two)
	t.Setenv("GIT_DIR", "")
	check([]string{"--git-dir=" + filepath.Join(one, ".git"), "--work-tree=" + two, "reset", "--hard"}, one, two)
	t.Setenv("GIT_DIR", filepath.Join(one, ".git"))
	t.Setenv("GIT_WORK_TREE", two)
	check([]string{"checkout", "main"}, one, two)
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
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
