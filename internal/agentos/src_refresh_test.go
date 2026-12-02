package agentos

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ygit "github.com/qiangli/yoke/git"
	"github.com/qiangli/yoke/pkg/src"
)

// The refresh decision: only a checkout bashy created (it has `pristine`),
// at another release, with a clean worktree, is moved.
func TestDecideSrcPinRefresh(t *testing.T) {
	const oldSHA, newSHA = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	for _, tc := range []struct {
		name       string
		facts      srcPinFacts
		want       string
		wantReason string
	}{
		{"no checkout", srcPinFacts{Release: newSHA}, srcPinSkip, ""},
		{"development build", srcPinFacts{Present: true, Pristine: oldSHA}, srcPinSkip, ""},
		{"at this release", srcPinFacts{Present: true, Release: newSHA, Pristine: newSHA}, srcPinCurrent, ""},
		{"at this release, edited", srcPinFacts{Present: true, Release: newSHA, Pristine: newSHA, Dirty: true}, srcPinCurrent, ""},
		{"previous release, untouched", srcPinFacts{Present: true, Release: newSHA, Pristine: oldSHA}, srcPinUpgrade, ""},
		{"previous release, uncommitted edits", srcPinFacts{Present: true, Release: newSHA, Pristine: oldSHA, Dirty: true}, srcPinRefuse, "uncommitted changes"},
		{"not created by bashy", srcPinFacts{Present: true, Release: newSHA}, srcPinRefuse, "no pristine branch"},
	} {
		got, reason := decideSrcPinRefresh(tc.facts)
		if got != tc.want || !strings.Contains(reason, tc.wantReason) || (tc.wantReason == "" && reason != "") {
			t.Errorf("%s: decideSrcPinRefresh = %q (%q), want %q (%q)", tc.name, got, reason, tc.want, tc.wantReason)
		}
	}
}

// upgradedSrcFixture is the N-1 -> N shape: a seed origin whose second
// commit moves an adapter from custom/ to optional/, and a checkout fetched
// at the first commit by a binary of that release.
func upgradedSrcFixture(t *testing.T) (home, dir, oldSHA, newSHA string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_OFFLINE", "")
	seed := filepath.Join(home, "seed", "bashy")
	if err := os.MkdirAll(seed, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ygit.Init(ygit.InitOptions{Path: seed}); err != nil {
		t.Fatalf("init seed: %v", err)
	}
	commit := func(msg string) string {
		t.Helper()
		if _, err := ygit.Add(ygit.AddOptions{RepoPath: seed, All: true}); err != nil {
			t.Fatalf("add: %v", err)
		}
		if _, err := ygit.Commit(ygit.CommitOptions{RepoPath: seed, Message: msg, AuthorName: "t", AuthorEmail: "t@t"}); err != nil {
			t.Fatalf("commit: %v", err)
		}
		rev, err := ygit.RevParse(ygit.RevParseOptions{RepoPath: seed})
		if err != nil {
			t.Fatal(err)
		}
		return rev.Hash
	}
	writeSrcFiles(t, seed, map[string]string{"custom/podman/podman.bsh": "echo old\n", "README.md": "one\n"})
	oldSHA = commit("release N-1")
	if err := os.RemoveAll(filepath.Join(seed, "custom")); err != nil {
		t.Fatal(err)
	}
	writeSrcFiles(t, seed, map[string]string{"optional/podman/podman.bsh": "echo new\n"})
	newSHA = commit("release N: adapter moved")

	t.Setenv("BASHY_SRC_COMMIT", oldSHA)
	if _, err := src.Fetch(home, "bashy"); err != nil {
		t.Fatalf("fetch at N-1: %v", err)
	}
	dir = filepath.Join(home, "src", "bashy")
	if !isRegularFile(filepath.Join(dir, "custom", "podman", "podman.bsh")) {
		t.Fatal("fixture: N-1 checkout has no custom/podman adapter")
	}
	t.Setenv("BASHY_SRC_COMMIT", newSHA) // the binary is now release N.
	return home, dir, oldSHA, newSHA
}

// After an upgrade the untouched checkout is moved to the new release, so
// the moved adapter is found where this release looks for it.
func TestRefreshSrcPinMovesUntouchedCheckoutToRelease(t *testing.T) {
	home, dir, oldSHA, newSHA := upgradedSrcFixture(t)

	// The defect: the fetcher refuses the checkout the previous release left.
	if _, err := src.Fetch(home, "bashy"); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("src.Fetch on the N-1 checkout = %v, want the refusal this fix resolves", err)
	}

	var progress bytes.Buffer
	action, err := refreshSrcPin(home, &progress)
	if err != nil || action != srcPinUpgrade {
		t.Fatalf("refreshSrcPin = %q, %v; want %q", action, err, srcPinUpgrade)
	}
	if !strings.Contains(progress.String(), shortSHA12(oldSHA)+" -> "+shortSHA12(newSHA)) {
		t.Errorf("progress = %q, want the two releases named", progress.String())
	}
	if got, err := ygit.ResolveCommit(dir, "pristine"); err != nil || got != newSHA {
		t.Fatalf("pristine = %q, %v; want %s", got, err, newSHA)
	}
	if !isRegularFile(filepath.Join(dir, "optional", "podman", "podman.bsh")) {
		t.Fatal("moved adapter optional/podman/podman.bsh is not in the refreshed checkout")
	}
	if isRegularFile(filepath.Join(dir, "custom", "podman", "podman.bsh")) {
		t.Fatal("the adapter's previous location survived the refresh")
	}
	if _, err := src.Fetch(home, "bashy"); err != nil {
		t.Fatalf("src.Fetch after the refresh: %v", err)
	}
	if action, err := refreshSrcPin(home, nil); err != nil || action != srcPinCurrent {
		t.Fatalf("second refreshSrcPin = %q, %v; want %q", action, err, srcPinCurrent)
	}
}

// Committed local work is replayed onto the new release, not dropped.
func TestRefreshSrcPinKeepsLocalCommits(t *testing.T) {
	home, dir, _, newSHA := upgradedSrcFixture(t)
	if err := src.EnsureLocal(home, "bashy"); err != nil {
		t.Fatalf("ensure local: %v", err)
	}
	commitOnLocal(t, dir, map[string]string{"notes/mine.md": "my edit\n"}, "local edit")

	if action, err := refreshSrcPin(home, nil); err != nil || action != srcPinUpgrade {
		t.Fatalf("refreshSrcPin = %q, %v; want %q", action, err, srcPinUpgrade)
	}
	if got, _ := ygit.ResolveCommit(dir, "pristine"); got != newSHA {
		t.Fatalf("pristine = %q, want %s", got, newSHA)
	}
	if body, err := blobAtRevision(dir, "local", "notes/mine.md"); err != nil || body != "my edit\n" {
		t.Fatalf("local edit after refresh = %q, %v", body, err)
	}
	if _, err := blobAtRevision(dir, "local", "optional/podman/podman.bsh"); err != nil {
		t.Fatalf("local does not carry the new release: %v", err)
	}
}

// A checkout with uncommitted edits is never moved or removed: the refusal
// names the checkout, the reason and the way out.
func TestRefreshSrcPinRefusesUncommittedEdits(t *testing.T) {
	home, dir, oldSHA, newSHA := upgradedSrcFixture(t)
	edited := filepath.Join(dir, "README.md")
	if err := os.Chmod(edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(edited, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	orig := srcPinUpgradeFunc
	srcPinUpgradeFunc = func(string, string) error { called = true; return nil }
	t.Cleanup(func() { srcPinUpgradeFunc = orig })

	action, err := refreshSrcPin(home, nil)
	if action != srcPinRefuse || err == nil {
		t.Fatalf("refreshSrcPin = %q, %v; want a refusal", action, err)
	}
	if called {
		t.Fatal("an edited checkout was handed to the upgrade")
	}
	for _, want := range []string{dir, "uncommitted changes", "bashy src upgrade bashy " + newSHA} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not contain %q", err, want)
		}
	}
	if got, _ := ygit.ResolveCommit(dir, "pristine"); got != oldSHA {
		t.Fatalf("pristine moved to %q on a refusal", got)
	}
	if body, _ := os.ReadFile(edited); string(body) != "mine\n" {
		t.Fatalf("the uncommitted edit was lost: %q", body)
	}
}

// A failed move (conflict, unknown commit, no network) is reported as a
// refusal with its cause, never swallowed.
func TestRefreshSrcPinReportsFailedUpgrade(t *testing.T) {
	home, dir, oldSHA, _ := upgradedSrcFixture(t)
	orig := srcPinUpgradeFunc
	srcPinUpgradeFunc = func(string, string) error { return errors.New("replay conflicts on README.md") }
	t.Cleanup(func() { srcPinUpgradeFunc = orig })

	action, err := refreshSrcPin(home, nil)
	if action != srcPinRefuse || err == nil || !strings.Contains(err.Error(), "replay conflicts on README.md") {
		t.Fatalf("refreshSrcPin = %q, %v; want the upgrade error surfaced", action, err)
	}
	if got, _ := ygit.ResolveCommit(dir, "pristine"); got != oldSHA {
		t.Fatalf("pristine = %q, want it left at %s", got, oldSHA)
	}
}

// An upgrade install asks the freshly installed binary to refresh the
// checkout, and still leaves the host's defaults alone.
func TestSelfInstallDefaultsRefreshesExistingSourcePin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "src", "bashy"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	var calls []string
	selfInstallDefaults("/opt/bin/bashy", &out, func(name string, arg ...string) error {
		calls = append(calls, name+" "+strings.Join(arg, " "))
		return nil
	})
	if len(calls) != 1 || calls[0] != "/opt/bin/bashy self refresh-src" {
		t.Fatalf("calls = %q, want one refresh by the installed binary", calls)
	}
	if !strings.Contains(out.String(), "already set up") {
		t.Fatalf("out = %q", out.String())
	}

	out.Reset()
	selfInstallDefaults("/opt/bin/bashy", &out, func(string, ...string) error { return errors.New("exit status 1") })
	if !strings.Contains(out.String(), "source pin: not refreshed (exit status 1)") || !strings.Contains(out.String(), "bashy self refresh-src") {
		t.Fatalf("a failed refresh was not reported: %q", out.String())
	}
}
