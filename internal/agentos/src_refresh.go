package agentos

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bashsharp/bashsharp/cli"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/spf13/cobra"

	ygit "github.com/qiangli/yoke/git"
	"github.com/qiangli/yoke/pkg/artifact"
	"github.com/qiangli/yoke/pkg/decision"
	"github.com/qiangli/yoke/pkg/src"
)

// src_refresh.go — keep the bashy source checkout on the running release.
//
// The managed Bashy checkout is created by `bashy src fetch bashy` at the release
// commit of the binary that fetched it. Adapters, default commands and kb
// pages are read from it. After the binary is upgraded the checkout is still
// at the previous release: adapters that moved are no longer found there,
// `src fetch` refuses a checkout at another commit, and the embedded adapter
// then builds Go with no module beside it ("go.mod file not found").
//
// So a checkout bashy created is moved to the running release when the
// binary is installed and again on the first adapter use. The move is
// yoke's lossless src.Upgrade: `pristine` slides to the release commit and
// any local commits are replayed on top; on a conflict nothing moves. A
// checkout that cannot be moved without losing work is never touched: the
// reason is printed, with the command that resolves it.

// Source pin refresh actions.
const (
	srcPinSkip    = "skip"    // nothing to compare: no checkout, or no known release commit
	srcPinCurrent = "current" // the checkout is already on this release
	srcPinUpgrade = "upgrade" // move it with src.Upgrade
	srcPinRefuse  = "refuse"  // leave it alone and say why
)

// srcPinFacts is what the refresh decision is taken from.
type srcPinFacts struct {
	Present  bool   // the managed Bashy checkout exists
	Release  string // target commit from the binary or BASHY_SRC_COMMIT
	Pristine string // tip of the `pristine` branch src fetch creates ("" when absent)
	Dirty    bool   // the worktree has uncommitted changes
	Allowed  bool   // release build, explicit override, or reachable from origin's default branch
	Behind   bool   // the checkout is already past this binary's commit, and nobody asked to go back
}

// decideSrcPinRefresh maps the facts to an action and, for a refusal, the
// reason. It is pure: no file or network access.
func decideSrcPinRefresh(f srcPinFacts) (action, reason string) {
	switch {
	case !f.Present || f.Release == "":
		return srcPinSkip, ""
	case f.Pristine == "":
		return srcPinRefuse, "it has no pristine branch, so bashy did not create it"
	case f.Pristine == f.Release:
		return srcPinCurrent, ""
	case f.Behind:
		// An older bashy that is still on PATH (it runs `dag install` for the
		// build that replaces it) must not undo the newer one's source.
		return srcPinRefuse, srcPinBehindReason
	case f.Dirty:
		return srcPinRefuse, "it has uncommitted changes"
	case !f.Allowed:
		return srcPinRefuse, "this binary is an unstamped build and its commit is not reachable from the checkout's local origin default branch"
	default:
		return srcPinUpgrade, ""
	}
}

const srcPinBehindReason = "the checkout is already at a later commit than this binary, and an older bashy does not move it back"

var (
	srcPinBashyVersion  = cli.BashyVersion
	srcPinReleaseCommit = src.ReleaseCommit
)

// srcPinOnOriginDefault uses only this checkout's remote-tracking refs and objects.
func srcPinOnOriginDefault(dir, commit string) bool {
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return false
	}
	tip, err := repo.Reference(plumbing.ReferenceName("refs/remotes/origin/HEAD"), true)
	if err == plumbing.ErrReferenceNotFound {
		tip, err = repo.Reference(plumbing.ReferenceName("refs/remotes/origin/main"), true)
	}
	if err != nil {
		return false
	}
	ok, err := ygit.IsAncestor(dir, commit, tip.Hash().String())
	return err == nil && ok
}

// srcPinUpgradeFunc moves the checkout; tests replace it to stay offline.
var srcPinUpgradeFunc = func(home, commit string) error {
	_, err := src.Upgrade(home, "bashy", commit)
	return err
}

// loosePristineRef reads refs/heads/pristine without opening the repository.
// It is the per-invocation fast path: one small file read when the checkout
// is current. A packed or missing ref returns "".
func loosePristineRef(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, ".git", "refs", "heads", "pristine"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// srcPinInspect gathers the facts for the checkout under home.
func srcPinInspect(home string) (srcPinFacts, string, error) {
	dir, err := src.CheckoutDestination(home, "bashy")
	f := srcPinFacts{Release: srcPinReleaseCommit()}
	if err != nil {
		return f, "", err
	}
	if !isDirPath(filepath.Join(dir, ".git")) {
		return f, dir, nil
	}
	f.Present = true
	if f.Release == "" {
		return f, dir, nil
	}
	if f.Pristine = loosePristineRef(dir); f.Pristine == f.Release {
		return f, dir, nil
	}
	if sha, err := ygit.ResolveCommit(dir, "pristine"); err == nil {
		f.Pristine = sha
	} else {
		f.Pristine = ""
	}
	if f.Pristine == "" || f.Pristine == f.Release {
		return f, dir, nil
	}
	override := strings.TrimSpace(os.Getenv("BASHY_SRC_COMMIT")) != ""
	if !override {
		if behind, err := ygit.IsAncestor(dir, f.Release, f.Pristine); err == nil && behind {
			f.Behind = true
			return f, dir, nil
		}
	}
	if _, entries, err := ygit.Status(dir); err != nil || len(entries) > 0 {
		f.Dirty = true
	}
	if !f.Dirty {
		f.Allowed = srcPinBashyVersion() != "" || strings.TrimSpace(os.Getenv("BASHY_SRC_COMMIT")) != "" ||
			srcPinOnOriginDefault(dir, f.Release)
	}
	return f, dir, nil
}

// refreshSrcPin brings the bashy source checkout under home to the running
// release. It returns the action taken and, when the checkout was left at
// another release, an error that says why and how to resolve it. Progress is
// written to w (the move downloads the commits between the two releases).
func refreshSrcPin(home string, w io.Writer) (string, error) {
	if strings.TrimSpace(home) == "" {
		home = src.Home()
	}
	f, dir, err := srcPinInspect(home)
	if err != nil {
		return srcPinRefuse, err
	}
	action, reason := decideSrcPinRefresh(f)
	if action == srcPinSkip || action == srcPinCurrent {
		return action, nil
	}
	lockedIndex := filepath.Join(dir, ".git", "index.lock")
	refused := func(why string) (string, error) {
		if _, err := os.Lstat(lockedIndex); err == nil {
			// bashy never removes a git lock: a living git may hold it.
			return srcPinRefuse, fmt.Errorf("source checkout %s is not at this release (%s) and was not refreshed: %s exists. "+
				"To refresh it: when no git or bashy process works in %s, remove %s, then run `bashy src upgrade bashy %s`",
				dir, shortSHA12(f.Release), lockedIndex, dir, lockedIndex, f.Release)
		}
		return srcPinRefuse, fmt.Errorf("source checkout %s is not at this release (%s) and was not refreshed: %s. "+
			"Adapters and default commands may not match this binary. "+
			"To refresh it: commit or discard your changes there, then run `bashy src upgrade bashy %s`; "+
			"or move the directory away and run `bashy src fetch bashy`",
			dir, shortSHA12(f.Release), why, f.Release)
	}
	if action == srcPinRefuse && reason == srcPinBehindReason {
		return srcPinRefuse, fmt.Errorf("source checkout %s is at a later commit (%s) than this binary (%s) and was left alone: %s. "+
			"Adapters and default commands may not match this binary. "+
			"Use the newer bashy; or, to move the source back on purpose, run `bashy src upgrade bashy %s`",
			dir, shortSHA12(f.Pristine), shortSHA12(f.Release), reason, f.Release)
	}
	if action == srcPinRefuse {
		return refused(reason)
	}
	lockPath := filepath.Join(src.SrcDir(home), ".refresh.lock")
	for _, path := range []string{dir, lockPath} {
		if err := decision.CheckTestWritePath(path); err != nil {
			return srcPinRefuse, err
		}
	}
	if artifact.IsSealed("") && !isDirPath(filepath.Join(src.SeedDir(home), "bashy")) && !isDirPath(filepath.Join(src.SeedDir(home), "bashy.git")) {
		return refused(artifact.ErrSealedNetworkDenied.Error())
	}
	// One refresh at a time: adapters start concurrently and each would
	// otherwise move the same checkout.
	lock, err := lockfile.AcquireWithin(lockPath, 3*time.Minute,
		lockfile.Holder{Name: "bashy", Intent: "refresh the source checkout to the running release"})
	if err != nil {
		return refused(err.Error())
	}
	defer lock.Release()
	f, dir, err = srcPinInspect(home)
	if err != nil {
		return srcPinRefuse, err
	}
	switch action, reason := decideSrcPinRefresh(f); action {
	case srcPinSkip, srcPinCurrent:
		return action, nil
	case srcPinRefuse:
		return refused(reason)
	}
	if w != nil {
		fmt.Fprintf(w, "bashy: refreshing the source checkout %s to this release (%s -> %s)\n", dir, shortSHA12(f.Pristine), shortSHA12(f.Release))
	}
	if _, err := os.Lstat(lockedIndex); err == nil {
		return refused("")
	}
	if err := srcPinUpgradeFunc(home, f.Release); err != nil {
		return refused(err.Error())
	}
	return srcPinUpgrade, nil
}

// srcPinFetchForUnstamped updates the checkout's remote-tracking refs before
// an explicit refresh by an unstamped build. Such a build may move the
// checkout only to a commit on origin's default branch, and that is judged
// from the checkout's own refs; a checkout nobody has fetched since the
// release makes a commit pushed yesterday look unpublished. The first-use
// refresh never fetches (it runs on every command); the install does, once.
// Best effort: offline, sealed or unreachable leaves the refs as they were.
func srcPinFetchForUnstamped(home string, w io.Writer) {
	if srcPinBashyVersion() != "" || strings.TrimSpace(os.Getenv("BASHY_SRC_COMMIT")) != "" || src.Offline() || artifact.IsSealed("") {
		return
	}
	f, dir, err := srcPinInspect(home)
	if err != nil || !f.Present || f.Pristine == "" || f.Pristine == f.Release || f.Behind || f.Dirty || f.Allowed {
		return
	}
	if err := srcPinFetchFunc(dir); err != nil && w != nil {
		fmt.Fprintf(w, "bashy: could not fetch %s to check whether %s is published (%v)\n", dir, shortSHA12(f.Release), err)
	}
}

// srcPinFetchFunc fetches origin in the checkout; tests replace it.
var srcPinFetchFunc = func(dir string) error {
	_, err := ygit.Fetch(ygit.FetchOptions{RepoPath: dir})
	return err
}

// adapterSrcPinOnce limits the first-use refresh to one attempt per process.
var (
	adapterSrcPinOnce sync.Once
	adapterSrcPinErr  error
)

// refreshSrcPinForAdapters is the first-use refresh adapter resolution runs
// before it reads the checkout. A refusal is printed once, never hidden: the
// caller can still try other adapter sources.
func refreshSrcPinForAdapters(home string) error {
	adapterSrcPinOnce.Do(func() {
		if _, err := refreshSrcPin(home, os.Stderr); err != nil {
			adapterSrcPinErr = err
			fmt.Fprintf(os.Stderr, "bashy: %v\n", err)
		}
	})
	return adapterSrcPinErr
}

// selfRefreshSrcCmd is what `bashy self install` runs in the freshly
// installed binary when a source checkout is already present.
func selfRefreshSrcCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "refresh-src",
		Short: "Move the bashy source checkout to this release (local changes are kept or it refuses)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			srcPinFetchForUnstamped(src.Home(), cmd.ErrOrStderr())
			action, err := refreshSrcPin("", cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			switch action {
			case srcPinUpgrade:
				// A checkout in use (Windows: a running outpost holds files in
				// it) is kept at its commit with a pending move; say so.
				if dir, derr := src.ResolveCheckout(src.Home(), "bashy"); derr == nil && src.PendingRelease(dir) != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "source checkout kept at its commit while in use; it moves to %s once free (stop what runs from it, then run bashy src fetch bashy)\n", shortSHA12(src.ReleaseCommit()))
					break
				}
				fmt.Fprintf(cmd.OutOrStdout(), "source checkout refreshed to %s\n", shortSHA12(src.ReleaseCommit()))
			case srcPinCurrent:
				fmt.Fprintf(cmd.OutOrStdout(), "source checkout already at %s\n", shortSHA12(src.ReleaseCommit()))
			default:
				fmt.Fprintln(cmd.OutOrStdout(), "source checkout: nothing to refresh")
			}
			return nil
		},
	}
}
