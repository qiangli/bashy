package agentos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/handoff"
	"github.com/qiangli/yoke/pkg/policy/coord"
)

// runGitFrontDoor drives the REAL `bashy git` door in-process and returns the
// status it would exit with. dispatchExit panics a private frontDoorExit while
// the front door is observing, which is what makes the door testable without
// re-execing the binary — and therefore without a git binary, a repo, or a
// network.
func runGitFrontDoor(t *testing.T, args []string) (code int, stderr string) {
	t.Helper()
	frontDoorObserving.Store(true)
	defer frontDoorObserving.Store(false)
	stderr = captureStderr(t, func() {
		defer func() {
			v := recover()
			if v == nil {
				t.Error("dispatchGit returned without exiting")
				return
			}
			c, ok := v.(frontDoorExit)
			if !ok {
				panic(v)
			}
			code = int(c)
		}()
		dispatchGit(args)
	})
	return code, stderr
}

// gitDoorProject makes a project directory the claim ledger can key on
// (detectProjectRoot wants a marker) without making it a git repo: the guard
// must refuse before anything git-shaped runs.
func gitDoorProject(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module gitdoor\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestFrontDoorGitWriteRefusedBeforeTheEngine is the sprint 408 regression: the
// sprint 252 one-door refactor dropped coordGuard from `case "git"`, so every
// `bashy git commit` on the path the shim actually uses went unchecked against
// another agent's project claim.
//
// It is the manager's repro, with the second agent's session modelled by a
// second BASHY_EPISODE and a real (isolated) ledger: no stub stands in for the
// verdict. Every door must refuse with exit 9 BEFORE doing engine work — the
// --external door must not provision a git binary, and the -C door must not
// re-dispatch through awd.
func TestFrontDoorGitWriteRefusedBeforeTheEngine(t *testing.T) {
	setupIsolatedCoord(t)
	base := t.TempDir()
	proj := gitDoorProject(t, filepath.Join(base, "proj"))
	other := gitDoorProject(t, filepath.Join(base, "other"))

	// Agent A claims the project (what `bashy claim` in proj does).
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/holder-agent")
	t.Setenv("BASHY_EPISODE", "ep-holder")
	if err := coord.Enforce(handoff.ProjectRoots(projectRootOf(proj)), "git commit -m holder"); err != nil {
		t.Fatalf("holder could not take the claim: %v", err)
	}

	// Agent B is a different session of a different agent.
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/other-agent")
	t.Setenv("BASHY_EPISODE", "ep-other")

	var awdCalls [][]string
	oldAwd := gitAwdRun
	gitAwdRun = func(args []string) int {
		awdCalls = append(awdCalls, args)
		return 0
	}
	t.Cleanup(func() { gitAwdRun = oldAwd })

	for _, tc := range []struct {
		name string
		cwd  string
		args []string
	}{
		{"plain", proj, []string{"commit", "-m", "x"}},
		{"external", proj, []string{"--external", "commit", "-m", "x"}},
		{"dash_C_absolute", other, []string{"-C", proj, "commit", "-m", "x"}},
		{"dash_C_relative", other, []string{"-C", "../proj", "commit", "-m", "x"}},
		{"reset_hard", proj, []string{"reset", "--hard", "HEAD~1"}},
		{"push_after_globals", proj, []string{"--no-pager", "push", "origin", "HEAD"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(tc.cwd)
			awdCalls = nil
			code, stderr := runGitFrontDoor(t, tc.args)
			if code != coordExitRefused {
				t.Fatalf("exit = %d, want %d (refused); stderr:\n%s", code, coordExitRefused, stderr)
			}
			if !strings.Contains(stderr, "holder-agent") {
				t.Errorf("refusal does not name the holder:\n%s", stderr)
			}
			if !strings.Contains(stderr, "bashy ping holder-agent") {
				t.Errorf("refusal does not carry the contacts:\n%s", stderr)
			}
			if len(awdCalls) != 0 {
				t.Errorf("-C re-dispatched through awd before the refusal: %v", awdCalls)
			}
		})
	}
}

// TestFrontDoorGitDoesNotRefuseWhatItMustNot keeps the guard narrow: a read
// verb, and the holder's own write, reach the engine. Neither is a claim
// verdict, so neither may exit 9 -- a guard that fires on a read is a guard an
// agent switches off.
func TestFrontDoorGitDoesNotRefuseWhatItMustNot(t *testing.T) {
	setupIsolatedCoord(t)
	proj := gitDoorProject(t, filepath.Join(t.TempDir(), "proj"))
	t.Chdir(proj)

	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/holder-agent")
	t.Setenv("BASHY_EPISODE", "ep-holder")
	if err := coord.Enforce(handoff.ProjectRoots(projectRootOf(proj)), "git commit -m holder"); err != nil {
		t.Fatalf("holder could not take the claim: %v", err)
	}

	// The holder itself, and any read verb from the other session, pass the
	// guard and fail (or not) on the engine's own terms -- never with 9.
	for _, tc := range []struct {
		name    string
		episode string
		args    []string
	}{
		{"holder_write", "ep-holder", []string{"commit", "-m", "x"}},
		{"other_read", "ep-other", []string{"status", "--short"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BASHY_EPISODE", tc.episode)
			code, stderr := runGitFrontDoor(t, tc.args)
			if code == coordExitRefused || strings.Contains(stderr, "refusing") {
				t.Fatalf("wrongly refused: exit=%d stderr:\n%s", code, stderr)
			}
		})
	}
}

// TestFrontDoorGitWriteGuardHonoursClaimOff keeps the operator switch working
// on the door, not just in the middleware.
func TestFrontDoorGitWriteGuardHonoursClaimOff(t *testing.T) {
	setupIsolatedCoord(t)
	proj := gitDoorProject(t, filepath.Join(t.TempDir(), "proj"))
	t.Chdir(proj)

	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/holder-agent")
	t.Setenv("BASHY_EPISODE", "ep-holder")
	if err := coord.Enforce(handoff.ProjectRoots(projectRootOf(proj)), "git commit -m holder"); err != nil {
		t.Fatalf("holder could not take the claim: %v", err)
	}
	t.Setenv("BASHY_EPISODE", "ep-other")
	t.Setenv("BASHY_CLAIM", "0")

	code, stderr := runGitFrontDoor(t, []string{"commit", "-m", "x"})
	if code == coordExitRefused {
		t.Fatalf("BASHY_CLAIM=0 still refused: stderr:\n%s", stderr)
	}
}

func TestGitArgvDir(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "w")
	abs := filepath.Join(t.TempDir(), "b")
	for _, dir := range []string{filepath.Join(cwd, "sub", "r", ".git"), filepath.Join(cwd, "a", "b"), filepath.Join(abs, ".git")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"commit"}, cwd},
		{[]string{"-C", "sub", "commit"}, filepath.Join(cwd, "sub")},
		{[]string{"-C", abs, "commit"}, abs},
		{[]string{"-C", "a", "-C", "b", "commit"}, filepath.Join(cwd, "a", "b")},
		{[]string{"--no-pager", "-c", "x=y", "-C", "sub", "push"}, filepath.Join(cwd, "sub")},
		{[]string{"log", "-C", "sub"}, cwd}, // past the verb: not a global
		{[]string{"-C"}, cwd},               // malformed
		{[]string{"--git-dir=" + abs + "/.git", "commit"}, abs},
		{[]string{"--git-dir", "r/.git", "--work-tree", abs, "-C", "sub", "add", "x"}, filepath.Join(cwd, "sub", "r")},
		{[]string{"--git-dir=" + abs, "update-ref"}, abs}, // a bare repository
	} {
		want, err := filepath.EvalSymlinks(tc.want)
		if err != nil {
			t.Fatal(err)
		}
		if got := gitArgvDir(cwd, tc.args); got != want {
			t.Errorf("gitArgvDir(%q, %v) = %q, want %q", cwd, tc.args, got, want)
		}
	}
}

func TestInstanceGitGuard(t *testing.T) {
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if key != "PATH" && key != "HOME" && key != "TMPDIR" && key != "SystemRoot" {
			t.Setenv(key, "")
		}
	}
	dir := t.TempDir()
	t.Setenv("BASHY_COORD_DIR", dir)
	t.Chdir(gitDoorProject(t, t.TempDir()))
	if coordEnabled() {
		t.Fatal("plain shell guarded")
	}
	setInstance := func(id string) {
		t.Setenv("BASHY_INSTANCE", id)
		t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+id)
	}
	const first = "30de33b9-414e-4cd7-8ce1-d79da960fac2"
	setInstance(first)
	if !coordEnabled() || coordGuard([]string{"commit"}) != 0 {
		t.Fatal("instance failed to take claim")
	}
	t.Setenv("BASHY_EPISODE", "")
	if err := coord.Release(dir, coord.Self()); err != nil {
		t.Fatal(err)
	}
	if claims, err := coord.List(dir); err != nil || len(claims) != 0 {
		t.Fatalf("release: %v %v", claims, err)
	}
	if coordGuard([]string{"commit"}) != 0 {
		t.Fatal("second claim failed")
	}
	setInstance("73daf419-50c7-4b26-a89b-fc9677928e31")
	if code := coordGuard([]string{"commit"}); code != 9 {
		t.Fatalf("other instance returned %d", code)
	}
}

func TestSeparateClonesInSiblingFoldersWithGoWork(t *testing.T) {
	isolatedEnv := func(t *testing.T) {
		t.Helper()
		tmp := t.TempDir()
		t.Setenv("HOME", tmp)
		t.Setenv("BASHY_HOME", filepath.Join(tmp, "bashy"))
		t.Setenv("BASHY_ASK_DIR", filepath.Join(tmp, "ask"))
		t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "runtime"))
		t.Setenv("BASHY_CLAIM_FORCE", "")
		t.Setenv("BASHY_CLAIM", "")
		t.Setenv("GIT_DIR", "")
		t.Setenv("GIT_WORK_TREE", "")
		t.Setenv("GIT_INDEX_FILE", "")
	}

	makeClone := func(t *testing.T, dir, goMod string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	const yokeMod = "module github.com/qiangli/yoke\n\ngo 1.27.0\n"
	const bashyGoWorkMod = "module github.com/qiangli/bashy\n\ngo 1.27.0\n\nrequire github.com/qiangli/yoke v0.0.0\n"
	const bashyReplaceMod = "module github.com/qiangli/bashy\n\ngo 1.27.0\n\nrequire github.com/qiangli/yoke v0.0.0\n\nreplace github.com/qiangli/yoke => ../yoke\n"

	for _, tc := range []struct {
		name     string
		yokeRel  string
		bashyRel string
		bashyMod string
		goWork   string
	}{
		{
			name:     "go_work_sibling_folders",
			yokeRel:  filepath.Join("chatmail", "links", "yoke"),
			bashyRel: filepath.Join("privswitch", "bashy"),
			bashyMod: bashyGoWorkMod,
			goWork:   "go 1.27.0\n\nuse (\n\t./chatmail/links/yoke\n\t./privswitch/bashy\n)\n",
		},
		{
			name:     "go_mod_relative_replace",
			yokeRel:  "yoke",
			bashyRel: "bashy",
			bashyMod: bashyReplaceMod,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolatedEnv(t)
			setupIsolatedCoord(t)
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			yokeDir := makeClone(t, filepath.Join(base, tc.yokeRel), yokeMod)
			bashyDir := makeClone(t, filepath.Join(base, tc.bashyRel), tc.bashyMod)
			if tc.goWork != "" {
				if err := os.WriteFile(filepath.Join(base, "go.work"), []byte(tc.goWork), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			// Agent A commits in bashyDir.
			t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/agent-a")
			t.Setenv("BASHY_EPISODE", "ep-agent-a")
			t.Chdir(bashyDir)
			if code := coordGuard([]string{"commit", "-m", "a"}); code != 0 {
				t.Fatalf("agent A commit in %s failed with exit %d", bashyDir, code)
			}

			// Agent B local git writes in yokeDir (a separate clone) all succeed.
			t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/agent-b")
			t.Setenv("BASHY_EPISODE", "ep-agent-b")
			t.Chdir(yokeDir)
			for _, writeArgs := range [][]string{
				{"commit", "-m", "b"},
				{"rebase", "main"},
				{"merge", "topic"},
				{"cherry-pick", "abc123"},
				{"revert", "abc123"},
				{"am", "patch"},
				{"reset", "--hard"},
			} {
				var code int
				stderr := captureStderr(t, func() {
					code = coordGuard(writeArgs)
				})
				if code != 0 {
					t.Fatalf("agent B %v in separate clone %s was blocked (exit %d):\n%s", writeArgs, yokeDir, code, stderr)
				}
			}

			// A nested go.mod subdirectory in bashyDir still targets the bashyDir checkout and is refused.
			nestedMod := filepath.Join(bashyDir, "pkg", "sub")
			if err := os.MkdirAll(nestedMod, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(nestedMod, "go.mod"), []byte("module example.invalid/sub\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Chdir(nestedMod)
			var code int
			stderr := captureStderr(t, func() {
				code = coordGuard([]string{"commit", "-m", "b-nested"})
			})
			if code != coordExitRefused {
				t.Fatalf("nested go.mod subdir commit exit = %d, want %d", code, coordExitRefused)
			}
			if !strings.Contains(stderr, "repo:bashy ("+bashyDir+")") {
				t.Errorf("nested subdir refusal does not name checkout folder next to repo:bashy:\n%s", stderr)
			}

			// Same checkout (bashyDir) is still refused for Agent B, and names claimed folder next to repo:bashy.
			t.Chdir(bashyDir)
			stderr = captureStderr(t, func() {
				code = coordGuard([]string{"commit", "-m", "b-same"})
			})
			if code != coordExitRefused {
				t.Fatalf("same checkout commit exit = %d, want %d", code, coordExitRefused)
			}
			if !strings.Contains(stderr, "repo:bashy ("+bashyDir+")") {
				t.Errorf("refusal does not name claimed folder next to repo:bashy:\n%s", stderr)
			}

			// Push from bashyDir keeps sibling expansion and is refused while Agent B holds yokeDir.
			stderr = captureStderr(t, func() {
				t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/agent-a")
				t.Setenv("BASHY_EPISODE", "ep-agent-a")
				code = coordGuard([]string{"push", "origin", "main"})
			})
			if code != coordExitRefused {
				t.Fatalf("push across linked sibling exit = %d, want %d (stderr:\n%s)", code, coordExitRefused, stderr)
			}

			// Explicit claim taken over several projects still blocks Agent B in yokeDir.
			setupIsolatedCoord(t)
			t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/agent-c")
			t.Setenv("BASHY_EPISODE", "ep-agent-c")
			if err := coord.Enforce(handoff.ProjectRoots(bashyDir), "bashy claim"); err != nil {
				t.Fatalf("explicit multi-project claim failed: %v", err)
			}
			t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/agent-b")
			t.Setenv("BASHY_EPISODE", "ep-agent-b")
			t.Chdir(yokeDir)
			stderr = captureStderr(t, func() {
				code = coordGuard([]string{"commit", "-m", "b-blocked"})
			})
			if code != coordExitRefused {
				t.Fatalf("commit under explicit multi-project claim exit = %d, want %d", code, coordExitRefused)
			}
			if !strings.Contains(stderr, "repo:bashy ("+bashyDir+")") {
				t.Errorf("multi-project refusal does not name claimed folder next to repo:bashy:\n%s", stderr)
			}
		})
	}
}

// TestGitGuardSharedGitDirectory: a second agent's commit is refused in the
// same checkout and in a worktree that shares the Git directory of a checkout
// it depends on through go.work; separate clones are admitted.
func TestGitGuardSharedGitDirectory(t *testing.T) {
	const twoMod = "module example.invalid/two\n\ngo 1.27.0\n"
	const oneMod = "module example.invalid/one\n\ngo 1.27.0\n\nrequire example.invalid/two v0.0.0\n"
	write := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// clone makes a checkout with a Git directory of its own.
	clone := func(t *testing.T, dir, mod string) {
		t.Helper()
		write(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
		write(t, filepath.Join(dir, "go.mod"), mod)
	}
	// linked makes a worktree whose records lie in the Git directory store.
	linked := func(t *testing.T, store, dir, mod string) {
		t.Helper()
		records := filepath.Join(store, "worktrees", filepath.Base(dir))
		write(t, filepath.Join(records, "commondir"), "../..\n")
		write(t, filepath.Join(dir, ".git"), "gitdir: "+records+"\n")
		write(t, filepath.Join(dir, "go.mod"), mod)
	}
	for _, tc := range []struct {
		name string
		make func(t *testing.T, base string) (a, b string)
		want int
	}{
		{"same_checkout", func(t *testing.T, base string) (string, string) {
			one := filepath.Join(base, "one")
			clone(t, one, oneMod)
			clone(t, filepath.Join(base, "two"), twoMod)
			return one, one
		}, coordExitRefused},
		{"separate_clones", func(t *testing.T, base string) (string, string) {
			one, two := filepath.Join(base, "one"), filepath.Join(base, "two")
			clone(t, one, oneMod)
			clone(t, two, twoMod)
			return one, two
		}, 0},
		{"linked_and_linked_worktree", func(t *testing.T, base string) (string, string) {
			one, two := filepath.Join(base, "one"), filepath.Join(base, "two")
			store := filepath.Join(base, "store.git")
			linked(t, store, one, oneMod)
			linked(t, store, two, twoMod)
			return one, two
		}, coordExitRefused},
		{"main_and_linked_worktree", func(t *testing.T, base string) (string, string) {
			one, two := filepath.Join(base, "one"), filepath.Join(base, "two")
			clone(t, one, oneMod)
			linked(t, filepath.Join(one, ".git"), two, twoMod)
			return one, two
		}, coordExitRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("HOME", tmp)
			t.Setenv("BASHY_HOME", filepath.Join(tmp, "bashy"))
			t.Setenv("BASHY_ASK_DIR", filepath.Join(tmp, "ask"))
			t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "runtime"))
			for _, name := range []string{"BASHY_CLAIM_FORCE", "BASHY_CLAIM", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
				t.Setenv(name, "")
			}
			setupIsolatedCoord(t)
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(base, "go.work"), "go 1.27.0\n\nuse (\n\t./one\n\t./two\n)\n")
			a, b := tc.make(t, base)

			t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/agent-a")
			t.Setenv("BASHY_EPISODE", "ep-agent-a")
			t.Chdir(a)
			if code := coordGuard([]string{"commit", "-m", "a"}); code != 0 {
				t.Fatalf("agent A commit in %s: exit %d", a, code)
			}
			t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/agent-b")
			t.Setenv("BASHY_EPISODE", "ep-agent-b")
			t.Chdir(b)
			var code int
			stderr := captureStderr(t, func() { code = coordGuard([]string{"commit", "-m", "b"}) })
			if code != tc.want {
				t.Fatalf("agent B commit in %s: exit %d, want %d\n%s", b, code, tc.want, stderr)
			}
		})
	}
}
