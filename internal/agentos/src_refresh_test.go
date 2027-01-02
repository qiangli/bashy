package agentos

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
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
		{"previous release, untouched", srcPinFacts{Present: true, Release: newSHA, Pristine: oldSHA, Allowed: true}, srcPinUpgrade, ""},
		{"unpublished commit", srcPinFacts{Present: true, Release: newSHA, Pristine: oldSHA}, srcPinRefuse, "unstamped build"},
		{"previous release, uncommitted edits", srcPinFacts{Present: true, Release: newSHA, Pristine: oldSHA, Dirty: true}, srcPinRefuse, "uncommitted changes"},
		{"not created by bashy", srcPinFacts{Present: true, Release: newSHA}, srcPinRefuse, "no pristine branch"},
		{"checkout already later", srcPinFacts{Present: true, Release: oldSHA, Pristine: newSHA, Behind: true, Allowed: true}, srcPinRefuse, "does not move it back"},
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
	t.Setenv("BASHY_OFFLINE", "1")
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
	writeSrcFiles(t, seed, map[string]string{"yoke/podman/podman.bsh": "echo new\n"})
	newSHA = commit("release N: adapter moved")

	t.Setenv("BASHY_SRC_COMMIT", oldSHA)
	if _, err := src.Fetch(home, "bashy"); err != nil {
		t.Fatalf("fetch at N-1: %v", err)
	}
	dir = filepath.Join(home, "src", "github.com", "qiangli", "bashy")
	if !isRegularFile(filepath.Join(dir, "custom", "podman", "podman.bsh")) {
		t.Fatal("fixture: N-1 checkout has no custom/podman adapter")
	}
	// A clone of a local folder records its default branch; a downloaded
	// checkout does not. The tests set the origin refs they need.
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.RemoveReference("refs/remotes/origin/HEAD"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SRC_COMMIT", newSHA) // the binary is now release N.
	return home, dir, oldSHA, newSHA
}

func TestRefreshSrcPinBuildEligibility(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		publishMain   bool
		defaultTrunk  bool
		want          string
	}{
		{name: "unstamped branch build", want: srcPinRefuse},
		{name: "stamped release", version: "1.0.0", want: srcPinUpgrade},
		{name: "unstamped on origin main", publishMain: true, want: srcPinUpgrade},
		{name: "unstamped on origin default branch", defaultTrunk: true, want: srcPinUpgrade},
		{name: "origin HEAD takes precedence over main", publishMain: true, defaultTrunk: true, want: srcPinRefuse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, dir, oldSHA, newSHA := upgradedSrcFixture(t)
			t.Setenv("BASHY_SRC_COMMIT", "")
			version, release := srcPinBashyVersion, srcPinReleaseCommit
			srcPinBashyVersion = func() string { return tc.version }
			srcPinReleaseCommit = func() string { return newSHA }
			t.Cleanup(func() { srcPinBashyVersion, srcPinReleaseCommit = version, release })

			repo, err := gogit.PlainOpen(dir)
			if err != nil {
				t.Fatal(err)
			}
			setRef := func(ref *plumbing.Reference) {
				t.Helper()
				if err := repo.Storer.SetReference(ref); err != nil {
					t.Fatal(err)
				}
			}
			mainSHA := oldSHA
			if tc.publishMain {
				mainSHA = newSHA
			}
			setRef(plumbing.NewHashReference("refs/remotes/origin/main", plumbing.NewHash(mainSHA)))
			if tc.defaultTrunk {
				trunkSHA := newSHA
				if tc.publishMain {
					trunkSHA = oldSHA
				}
				setRef(plumbing.NewHashReference("refs/remotes/origin/trunk", plumbing.NewHash(trunkSHA)))
				setRef(plumbing.NewSymbolicReference("refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"))
			}

			action, err := refreshSrcPin(home, nil)
			if action != tc.want {
				t.Fatalf("refreshSrcPin = %q, %v; want %q", action, err, tc.want)
			}
			wantSHA := newSHA
			if tc.want == srcPinRefuse {
				wantSHA = oldSHA
				if err == nil || !strings.Contains(err.Error(), "unstamped build") ||
					!strings.Contains(err.Error(), "bashy src upgrade bashy "+newSHA) {
					t.Fatalf("refusal = %v, want reason and upgrade command", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if got, err := ygit.ResolveCommit(dir, "pristine"); err != nil || got != wantSHA {
				t.Fatalf("pristine = %q, %v; want %s", got, err, wantSHA)
			}
		})
	}
}

func TestRefreshSrcPinRefusesForbiddenHome(t *testing.T) {
	home, dir, oldSHA, _ := upgradedSrcFixture(t)
	t.Setenv("BASHY_TEST_FORBIDDEN_HOME", home)
	action, err := refreshSrcPin(home, nil)
	if action != srcPinRefuse || err == nil || !strings.Contains(err.Error(), dir) ||
		!strings.Contains(err.Error(), "test process would write into the real account") ||
		!strings.Contains(err.Error(), "Isolate HOME and BASHY_HOME") {
		t.Fatalf("refreshSrcPin = %q, %v; want refusal with path, cause and fix", action, err)
	}
	if got, err := ygit.ResolveCommit(dir, "pristine"); err != nil || got != oldSHA {
		t.Fatalf("pristine = %q, %v; want it left at %s", got, err, oldSHA)
	}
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
	if !isRegularFile(filepath.Join(dir, "yoke", "podman", "podman.bsh")) {
		t.Fatal("moved adapter yoke/podman/podman.bsh is not in the refreshed checkout")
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
	if _, err := blobAtRevision(dir, "local", "yoke/podman/podman.bsh"); err != nil {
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

// A setup that misses something asks the freshly installed binary to refresh
// the checkout first; a failed refresh is reported.
func TestSelfInstallDefaultsRefreshesExistingSourcePin(t *testing.T) {
	setDefaultsRegistered(t, func() bool { return true })
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_COMMANDS_DIR", filepath.Join(home, "commands"))
	t.Setenv("BASHY_ADAPTER_CACHE", t.TempDir())
	seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{"README.md": "release"})
	if err := os.WriteFile(filepath.Join(home, "defaults-incomplete"), []byte("media (registration)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	var calls []string
	selfInstallDefaults("/opt/bin/bashy", &out, func(name string, arg ...string) error {
		calls = append(calls, name+" "+strings.Join(arg, " "))
		return errors.New("exit status 1")
	})
	if len(calls) != 2 || calls[0] != "/opt/bin/bashy self refresh-src" {
		t.Fatalf("calls = %q, want a refresh by the installed binary, then the repair", calls)
	}
	if !strings.Contains(out.String(), "source pin: not refreshed (exit status 1)") || !strings.Contains(out.String(), "bashy self refresh-src") {
		t.Fatalf("a failed refresh was not reported: %q", out.String())
	}
}

func TestSelfRefreshSrcMigratesOnlyCleanLegacyCheckout(t *testing.T) {
	for _, name := range []string{"clean", "dirty"} {
		t.Run(name, func(t *testing.T) {
			home, managed, _, release := upgradedSrcFixture(t)
			legacy := filepath.Join(home, "src", "bashy")
			if err := os.Rename(managed, legacy); err != nil {
				t.Fatal(err)
			}
			if name == "dirty" {
				writeSrcFiles(t, legacy, map[string]string{"work.txt": "uncommitted"})
			}
			cmd := selfRefreshSrcCmd()
			cmd.SetArgs([]string{})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			err := cmd.Execute()
			if name == "dirty" {
				if err == nil || !strings.Contains(out.String(), legacy) ||
					!strings.Contains(out.String(), "work.txt") || !strings.Contains(out.String(), "stays") {
					t.Fatalf("self refresh-src = %v, output %q", err, out.String())
				}
				if !isRegularFile(filepath.Join(legacy, "work.txt")) || isDirPath(managed) {
					t.Fatal("dirty checkout was moved or changed")
				}
				return
			}
			if err != nil || !strings.Contains(out.String(), "source checkout refreshed to "+shortSHA12(release)) {
				t.Fatalf("self refresh-src = %v, output %q", err, out.String())
			}
			if got, err := ygit.ResolveCommit(managed, "pristine"); err != nil || got != release || isDirPath(legacy) {
				t.Fatalf("managed pristine = %s, %v; want %s with legacy path gone", got, err, release)
			}
		})
	}
}

// An older bashy does not move the checkout back. The case: a newer build
// moved the source forward, and the older release, still on PATH, runs a
// command (it ran `dag install` for that build). It used to refresh the
// checkout to its own, earlier commit (umbrella todo 68951806).
func TestRefreshSrcPinNeverMovesBack(t *testing.T) {
	home, dir, oldSHA, newSHA := upgradedSrcFixture(t)
	version, release := srcPinBashyVersion, srcPinReleaseCommit
	t.Cleanup(func() { srcPinBashyVersion, srcPinReleaseCommit = version, release })
	srcPinBashyVersion = func() string { return "1.0.0" }

	// The newer release moves the checkout forward.
	t.Setenv("BASHY_SRC_COMMIT", "")
	srcPinReleaseCommit = func() string { return newSHA }
	if action, err := refreshSrcPin(home, nil); action != srcPinUpgrade || err != nil {
		t.Fatalf("forward: refreshSrcPin = %q, %v; want upgrade", action, err)
	}

	// The older release, stamped, runs next.
	srcPinReleaseCommit = func() string { return oldSHA }
	action, err := refreshSrcPin(home, nil)
	if action != srcPinRefuse || err == nil {
		t.Fatalf("older binary: refreshSrcPin = %q, %v; want a refusal", action, err)
	}
	for _, want := range []string{"later commit", "does not move it back", "bashy src upgrade bashy " + oldSHA} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not say %q", err, want)
		}
	}
	if got, err := ygit.ResolveCommit(dir, "pristine"); err != nil || got != newSHA {
		t.Fatalf("pristine = %q, %v; want it left at %s", got, err, newSHA)
	}

	// Going back on purpose still works: the explicit commit is an instruction.
	t.Setenv("BASHY_SRC_COMMIT", oldSHA)
	if action, err := refreshSrcPin(home, nil); action != srcPinUpgrade || err != nil {
		t.Fatalf("explicit commit: refreshSrcPin = %q, %v; want upgrade", action, err)
	}
	if got, err := ygit.ResolveCommit(dir, "pristine"); err != nil || got != oldSHA {
		t.Fatalf("pristine = %q, %v; want %s after the explicit move", got, err, oldSHA)
	}
}

// The install-time refresh of an unstamped build fetches first, so a commit
// that is on origin's default branch counts as published even when the
// checkout's own refs are from the last release. Stamped, offline, explicit
// and already-eligible cases do not fetch.
func TestSrcPinFetchForUnstamped(t *testing.T) {
	home, dir, oldSHA, newSHA := upgradedSrcFixture(t)
	version, release, fetch := srcPinBashyVersion, srcPinReleaseCommit, srcPinFetchFunc
	t.Cleanup(func() { srcPinBashyVersion, srcPinReleaseCommit, srcPinFetchFunc = version, release, fetch })
	srcPinReleaseCommit = func() string { return newSHA }
	fetched := 0
	srcPinFetchFunc = func(string) error { fetched++; return nil }
	// The checkout's own refs are from the last release.
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/remotes/origin/main", plumbing.NewHash(oldSHA))); err != nil {
		t.Fatal(err)
	}

	t.Setenv("BASHY_SRC_COMMIT", "")
	t.Setenv("BASHY_OFFLINE", "1")
	srcPinBashyVersion = func() string { return "" }
	srcPinFetchForUnstamped(home, nil)
	if fetched != 0 {
		t.Fatalf("offline: fetched %d times, want 0", fetched)
	}
	t.Setenv("BASHY_OFFLINE", "")
	srcPinBashyVersion = func() string { return "1.0.0" }
	srcPinFetchForUnstamped(home, nil)
	if fetched != 0 {
		t.Fatalf("stamped: fetched %d times, want 0", fetched)
	}
	srcPinBashyVersion = func() string { return "" }
	t.Setenv("BASHY_SRC_COMMIT", newSHA)
	srcPinFetchForUnstamped(home, nil)
	if fetched != 0 {
		t.Fatalf("explicit commit: fetched %d times, want 0", fetched)
	}
	t.Setenv("BASHY_SRC_COMMIT", "")
	srcPinFetchForUnstamped(home, nil)
	if fetched != 1 {
		t.Fatalf("unstamped, refs stale: fetched %d times, want 1", fetched)
	}
}

// bashy never removes a git lock: the refresh is not tried, the lock stays,
// and the refusal names both steps.
func TestRefreshSrcPinLeavesIndexLockAndNamesFix(t *testing.T) {
	home, dir, oldSHA, newSHA := upgradedSrcFixture(t)
	lock := filepath.Join(dir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	orig := srcPinUpgradeFunc
	srcPinUpgradeFunc = func(string, string) error { called = true; return nil }
	t.Cleanup(func() { srcPinUpgradeFunc = orig })

	action, err := refreshSrcPin(home, nil)
	want := "when no git or bashy process works in " + dir + ", remove " + lock + ", then run `bashy src upgrade bashy " + newSHA + "`"
	if action != srcPinRefuse || err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("refreshSrcPin = %q, %v; want the refusal to contain %q", action, err, want)
	}
	if called {
		t.Fatal("the move was tried with index.lock present")
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("index.lock was removed: %v", err)
	}
	if got, _ := ygit.ResolveCommit(dir, "pristine"); got != oldSHA {
		t.Fatalf("pristine = %q, want %s", got, oldSHA)
	}
}
