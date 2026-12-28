package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bashsharp/bashsharp/front"
)

func TestWritesOnlyLinkedParentDestination(t *testing.T) {
	top := t.TempDir()
	if err := os.MkdirAll(filepath.Join(top, "deep", "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("deep/sub", filepath.Join(top, "link")); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(top, "deep", "sub", "x"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	logical := filepath.Join(top, "link")
	native := func(p string) string { return inFolder(logical, p) }
	targets, ok := writeTargets([]string{"cp", "x", "../y"}, native)
	if !ok || len(targets) != 1 {
		t.Fatalf("targets: %v %v", targets, ok)
	}
	claim, err := parseClaim("deep/y", top)
	if err != nil {
		t.Fatal(err)
	}
	if _, outside := targets[0].outside([]writeClaim{claim}, logical, ""); !outside {
		t.Fatal("accepted claim covering only the physical destination")
	}
	wrong, err := parseClaim("y", top)
	if err != nil {
		t.Fatal(err)
	}
	if _, outside := targets[0].outside([]writeClaim{wrong}, logical, ""); !outside {
		t.Fatal("lexical destination accepted")
	}
}

func TestGitArgvDirLinkedParent(t *testing.T) {
	top := t.TempDir()
	for _, p := range []string{"r", "deep/r", "deep/sub"} {
		if err := os.MkdirAll(filepath.Join(top, p), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("deep/sub", filepath.Join(top, "link")); err != nil {
		t.Skip(err)
	}
	want, err := filepath.EvalSymlinks(filepath.Join(top, "deep", "r"))
	if err != nil {
		t.Fatal(err)
	}
	if got := gitArgvDir(top, []string{"-C", "link/../r", "commit"}); got != want {
		t.Fatalf("claim target %q", got)
	}
}

func TestWritesOnlyGitVerbsThroughLink(t *testing.T) {
	top := t.TempDir()
	for _, p := range []string{"r/.git", "deep/r/.git", "deep/sub"} {
		if err := os.MkdirAll(filepath.Join(top, p), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("deep/sub", filepath.Join(top, "link")); err != nil {
		t.Skip(err)
	}
	physical, err := filepath.EvalSymlinks(filepath.Join(top, "deep", "r", ".git"))
	if err != nil {
		t.Fatal(err)
	}
	native := func(p string) string { return inFolder(top, p) }
	for _, argv := range [][]string{
		{"add", "x"}, {"commit", "-m", "x"}, {"branch", "new"}, {"tag", "new"},
		{"update-ref", "refs/heads/new", "HEAD"}, {"symbolic-ref", "HEAD", "refs/heads/main"},
		{"update-index", "x"}, {"hash-object", "-w", "x"}, {"write-tree"},
		{"commit-tree", "HEAD"}, {"mktree"}, {"read-tree", "HEAD"},
		{"worktree", "add", "other"}, {"worktree", "remove", "other"}, {"worktree", "prune"},
		{"reset", "--hard"}, {"restore", "--worktree", "x"}, {"rm", "x"}, {"mv", "x", "y"},
		{"checkout", "--", "x"}, {"switch", "main"}, {"merge", "main"},
		{"cherry-pick", "HEAD"}, {"revert", "HEAD"}, {"stash", "push"},
	} {
		t.Run(argv[0]+"_"+argv[len(argv)-1], func(t *testing.T) {
			args := append([]string{"-C", "link/../r"}, argv...)
			targets, ok := gitTargets(args, native)
			if !ok {
				t.Fatal("write target refused")
			}
			if !slices.ContainsFunc(targets, func(target writeTarget) bool { return target.path == physical }) {
				t.Fatalf("repository records %q absent from %v", physical, targets)
			}
		})
	}
}

// Inspect authorization without dispatching any of the commands.
func TestWriteTargetRequiresBothNames(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"in/p/q/r", "in/p/o", "out/child", "o"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	in := filepath.Join(root, "in")
	for link, dest := range map[string]string{"deep": "p/q/r", "away": "../out/child"} {
		if err := os.Symlink(dest, filepath.Join(in, link)); err != nil {
			t.Fatal(err)
		}
	}

	for _, direction := range []struct {
		label, name, other string
	}{
		{"physical inside", "deep/../../o/result", "o"},
		{"clean inside", "away/../result", "out"},
	} {
		name := direction.name
		other := filepath.Join(root, direction.other)
		for _, args := range [][]string{
			{"cp", "source", name}, {"mv", "source", name}, {"ln", "-s", "source", name},
			{"tee", name}, {"rm", name}, {"unlink", name}, {"rmdir", name}, {"touch", name},
			{"truncate", "-s", "0", name}, {"chmod", "644", name}, {"mkdir", name},
			{"sort", "-o", name}, {"sed", "-i", "s/a/b/", name}, {"mktemp", name + "XXXXXX"},
		} {
			t.Run(direction.label+"/"+args[0], func(t *testing.T) {
				targets, ok := writeTargets(args, func(p string) string { return inFolder(in, p) })
				if !ok || len(targets) == 0 {
					t.Fatal("missing target")
				}
				target := targets[len(targets)-1]
				for _, only := range []string{in, other} {
					if _, outside := target.outside([]writeClaim{{Roots: []string{only}}}, in, ""); !outside {
						t.Fatal("accepted a claim covering a single destination")
					}
				}
				if _, outside := target.outside([]writeClaim{{Roots: []string{in, other}}}, in, ""); outside {
					t.Fatal("refused a claim covering both destinations")
				}
			})
		}
	}
}

func TestNestedWriteTargets(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	native := func(p string) string { return inFolder(root, p) }
	for _, args := range [][]string{{"mkdir", "-p", "new/deep/er"}, {"git", "init", "z/y/x"}, {"git", "worktree", "add", "wt/x/y"}} {
		var targets []writeTarget
		var ok bool
		if args[0] == "git" {
			targets, ok = gitTargets(args[1:], native)
		} else {
			targets, ok = writeTargets(args, native)
		}
		if !ok || len(targets) == 0 {
			t.Fatalf("missing targets for %v", args)
		}
		for _, target := range targets {
			if _, outside := target.outside([]writeClaim{{Roots: []string{root}}}, root, ""); outside {
				t.Errorf("refused %v", args)
			}
		}
		target := targets[len(targets)-1]
		leaf := inFolder(root, target.path)
		if _, outside := target.outside([]writeClaim{{Roots: []string{leaf}}}, root, ""); !outside {
			t.Errorf("accepted %v without a claim on its missing parents", args)
		}
	}
}

func TestGitInitAndDashCLinkedParent(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runCliGit := func(cwd string, args ...string) (string, string, int) {
		t.Helper()
		var stdout, stderr strings.Builder
		cmd := exec.Command(os.Args[0], append([]string{"git"}, args...)...)
		cmd.Dir = cwd
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		cmd.Env = append(os.Environ(), shippedTestChildEnv+"=1")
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
	for _, p := range []string{"r", "deep/r", "deep/sub"} {
		if err := os.MkdirAll(filepath.Join(top, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("deep/sub", filepath.Join(top, "link")); err != nil {
		t.Skip(err)
	}
	for _, repo := range []string{"r", "deep/r"} {
		cmd := exec.Command("/usr/bin/git", "init", "-q", filepath.Join(top, repo))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("seed init %s: %v: %s", repo, err, out)
		}
	}

	// 1. bashy git init link/../created must initialize physical deep/created/.git, not lexical top/created/.git.
	out, errOut, code := runCliGit(top, "init", "link/../created")
	wantInit := "Initialized empty Git repository in " + filepath.ToSlash(filepath.Join(top, "deep", "created")) + "/.git/"
	if code != 0 || strings.TrimSpace(out) != wantInit {
		t.Fatalf("bashy git init link/../created (%d): out=%q want=%q err=%q", code, strings.TrimSpace(out), wantInit, errOut)
	}
	if _, err := os.Stat(filepath.Join(top, "deep", "created", ".git", "HEAD")); err != nil {
		t.Fatalf("missing physical deep/created/.git/HEAD: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(top, "created")); !os.IsNotExist(err) {
		t.Fatalf("lexical top/created unexpectedly created: %v", err)
	}

	// 2. bashy git -C link/../r and -C link -C ../r must resolve physically to deep/r before awd.
	wantTop := filepath.Join(top, "deep", "r")
	var awdCalls [][]string
	oldAwd := gitAwdRun
	gitAwdRun = func(args []string) int {
		awdCalls = append(awdCalls, args)
		return 0
	}
	t.Cleanup(func() { gitAwdRun = oldAwd })
	t.Chdir(top)
	for _, argv := range [][]string{
		{"-C", "link/../r", "rev-parse", "--show-toplevel"},
		{"-C", "link", "-C", "../r", "rev-parse", "--show-toplevel"},
	} {
		awdCalls = nil
		code, errOut := runGitFrontDoor(t, argv)
		if code != 0 || len(awdCalls) != 1 || awdCalls[0][0] != wantTop {
			t.Fatalf("runGitFrontDoor %v: code=%d awdCalls=%v wantFirst=%q err=%q", argv, code, awdCalls, wantTop, errOut)
		}
	}

	// 3. bashy git -C "" is a no-op like git -C "".
	out, errOut, code = runCliGit(filepath.Join(top, "r"), "-C", "", "rev-parse", "--git-dir")
	if code != 0 || strings.TrimSpace(out) != ".git" {
		t.Fatalf("runCliGit -C empty: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. Static contradiction check and gitTargets must reject linked-parent escape and foreign .git file on init.
	in := filepath.Join(top, "in")
	outside := filepath.Join(top, "outside")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside/child", filepath.Join(in, "away")); err != nil {
		t.Fatal(err)
	}
	claim, err := parseClaim(".", in)
	if err != nil {
		t.Fatal(err)
	}
	cCode, found := contradiction([]writeClaim{claim}, in, "run.sh", []byte("# Writes only: .\ngit init away/../escaped\n"), front.BashPPResolution{})
	if cCode == 0 || found == "" {
		t.Fatalf("static contradiction missed linked-parent git init escape: code=%d found=%q", cCode, found)
	}
	wtDir := filepath.Join(in, "wt")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	foreignAdmin := filepath.Join(outside, "admin")
	if err := os.MkdirAll(foreignAdmin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+foreignAdmin+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	targets, ok := gitTargets([]string{"init", "wt"}, func(p string) string { return inFolder(in, p) })
	if ok {
		anyOutside := false
		for _, target := range targets {
			if _, out := target.outside([]writeClaim{claim}, in, ""); out {
				anyOutside = true
			}
		}
		if !anyOutside {
			t.Fatalf("git init on worktree .git file pointing outside claim was accepted: %v", targets)
		}
	}
}
