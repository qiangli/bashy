package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A host with no git (a fresh Windows host) clones through bashy git, in the
// flags bashy git takes; a host with git keeps using it.
func TestGitCommandFallsBackToBashyGit(t *testing.T) {
	ctx := context.Background()
	clone := []string{"clone", "--depth=1", "--no-recurse-submodules", "--", "https://example.invalid/r", "dir"}

	t.Setenv("PATH", t.TempDir())
	t.Setenv("BASHY", "bashy-under-test")
	got := gitCommand(ctx, clone...).Args
	want := []string{"bashy-under-test", "git", "clone", "--depth", "1", "--", "https://example.invalid/r", "dir"}
	if !slices.Equal(got, want) {
		t.Fatalf("no host git: argv %q, want %q", got, want)
	}
	if got := gitCommand(ctx, "-C", "dir", "rev-parse", "--verify", "HEAD").Args; !slices.Equal(got,
		[]string{"bashy-under-test", "git", "-C", "dir", "rev-parse", "--verify", "HEAD"}) {
		t.Fatalf("no host git: rev-parse argv %q", got)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"+exeExt()), nil, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if got := gitCommand(ctx, clone...).Args; !slices.Equal(got, append([]string{"git"}, clone...)) {
		t.Fatalf("host git: argv %q", got)
	}
}
