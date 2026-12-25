package agentos

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	outgit "github.com/qiangli/yoke/git"
)

// gitHere is the repository a git command runs in: at the current directory
// or above it, as git searches. The engine's typed calls (outgit.Add, Commit,
// Reset, ...) take the repository itself and never search, because other
// callers hand them a folder that must not reach an enclosing repository.
type gitHere struct {
	root   string // for RepoPath: "." at the top or outside a repository
	prefix string // the current directory below root, "" at the top
}

func findGitHere() gitHere {
	top := gitHere{root: "."}
	if _, err := os.Lstat(".git"); err == nil {
		return top
	}
	repo, err := outgit.OpenRepository(".")
	if err != nil {
		return top // the engine reports "not a git repository"
	}
	wt, err := repo.Worktree()
	if err != nil {
		return top
	}
	root, err := filepath.EvalSymlinks(wt.Filesystem.Root())
	if err != nil {
		return top
	}
	cwd, err := os.Getwd()
	if err == nil {
		cwd, err = filepath.EvalSymlinks(cwd)
	}
	if err != nil {
		return top
	}
	prefix, err := filepath.Rel(root, cwd)
	if err != nil || prefix == "." || !filepath.IsLocal(prefix) {
		return top
	}
	return gitHere{root: root, prefix: prefix}
}

// path turns a path given on the command line, relative to the current
// directory, into one relative to root.
func (h gitHere) path(p string) (string, error) {
	if h.prefix == "" || filepath.IsAbs(p) {
		return p, nil
	}
	rel := filepath.Join(h.prefix, p)
	if rel != "." && !filepath.IsLocal(rel) {
		return "", fmt.Errorf("'%s' is outside the repository at '%s'; name a path below it", p, h.root)
	}
	// A trailing slash asks for a directory.
	if strings.HasSuffix(filepath.ToSlash(p), "/") {
		rel += "/"
	}
	return rel, nil
}
