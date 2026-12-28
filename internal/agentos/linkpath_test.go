package agentos

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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
	if _, outside := targets[0].outside([]writeClaim{claim}, logical, ""); outside {
		t.Fatal("physical destination refused")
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
