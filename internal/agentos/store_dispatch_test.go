package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/shape/slot"
)

// Story 47152899bfdf: the embedded todo/sprint wrappers carry the in-process
// fallback, so a binary-only install never self-clones the release source to
// build them.
func TestStoreAdaptersSkipSourceFetch(t *testing.T) {
	for _, rel := range []string{"yoke/todo/todo.bsh", "yoke/sprint/sprint.bsh"} {
		if embeddedAdapterBuildsGo(rel) {
			t.Errorf("%s: embedded wrapper must carry # bashy-inproc-fallback (no self-clone, no go)", rel)
		}
	}
}

func TestTodoInprocWritesOnlyTheTodoStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	t.Setenv("BASHY_TODO_DIR", "")
	t.Chdir(t.TempDir())
	if code := runTodoInproc([]string{"add", "fresh-home-item", "--user"}); code != 0 {
		t.Fatalf("todo add exit = %d", code)
	}
	entries, err := os.ReadDir(filepath.Join(home, ".bashy"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "todo" {
			t.Errorf("todo add touched ~/.bashy/%s; want only ~/.bashy/todo", e.Name())
		}
	}
}

// An installed (-trimpath, -buildvcs=false) bashy on a fresh HOME, outside any
// checkout, with a poison `go` first on PATH: todo and sprint store operations
// must neither clone ~/.bashy/src/bashy nor invoke go, online or offline.
func TestTodoSprintFreshHomeTrimmedBinaryRunsWithoutGo(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	bin := filepath.Join(t.TempDir(), "bashy")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", bin, "./cmd/bashy")
	build.Dir = root
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build trimmed cmd/bashy: %v\n%s", err, out)
	}
	poisonBin := t.TempDir()
	writePoisonGo(t, poisonBin)

	for _, offline := range []bool{true, false} {
		name := "online"
		if offline {
			name = "offline"
		}
		t.Run(name, func(t *testing.T) {
			freshHome := filepath.Join(t.TempDir(), "h")
			if err := os.MkdirAll(freshHome, 0o755); err != nil {
				t.Fatal(err)
			}
			env := cleanEnvForFreshHome(freshHome, poisonBin)
			if !offline {
				env = stripEnvKey(env, "BASHY_OFFLINE")
			}
			workDir := t.TempDir()
			run := func(args ...string) string {
				t.Helper()
				cmd := exec.Command(bin, args...)
				cmd.Dir = workDir
				cmd.Env = env
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				err := cmd.Run()
				combined := stdout.String() + stderr.String()
				if err != nil {
					t.Fatalf("bashy %s: %v\nstdout:\n%s\nstderr:\n%s", strings.Join(args, " "), err, stdout.String(), stderr.String())
				}
				for _, bad := range []string{"UNEXPECTED GO INVOCATION", "go.mod file not found", "go: downloading"} {
					if strings.Contains(combined, bad) {
						t.Fatalf("bashy %s invoked go on a fresh HOME:\n%s", strings.Join(args, " "), combined)
					}
				}
				return stdout.String()
			}
			run("todo", "add", "fresh-home-item", "--user")
			if out := run("todo", "list", "--user", "--json"); !strings.Contains(out, "fresh-home-item") {
				t.Fatalf("todo list did not show the new item:\n%s", out)
			}
			run("sprint", "add", "fresh-home-sprint")
			if out := run("sprint", "show", "1"); !strings.Contains(out, "fresh-home-sprint") {
				t.Fatalf("sprint show did not show the new card:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(freshHome, ".bashy", "src", "bashy")); err == nil {
				t.Fatal("todo/sprint cloned bashy source into ~/.bashy/src/bashy on a fresh HOME")
			}
		})
	}
}

// Story 29c01704ba9d: a brand-new, empty HOME and BASHY_HOME with no checkout
// and no adapter-root override still resolves `bashy todo` to the wrapper
// built into the binary, materialized under the new home's cache, and that
// wrapper carries the in-process fallback (no source fetch, no go).
func TestTodoAdapterResolvesFromEmptyHome(t *testing.T) {
	origRoots, origFetch := adapterCandidateRoots, adapterSourceFetch
	t.Cleanup(func() { adapterCandidateRoots, adapterSourceFetch = origRoots, origFetch })
	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error {
		t.Error("todo adapter resolution fetched the release source on an empty HOME")
		return os.ErrNotExist
	}

	home := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, "bashy"))
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("BASHY_ADAPTER_CACHE", "")
	t.Setenv(adaptersRootEnv, "")
	t.Setenv("GOWORK", "off")
	t.Chdir(cwd)
	t.Setenv("PWD", cwd)

	for _, verb := range []string{"todo", "issue"} {
		folder, entry, ok := lookupAdaptedVerb(verb)
		if !ok || folder != "yoke" || entry != "todo" {
			t.Fatalf("lookupAdaptedVerb(%q) = %q, %q, %v; want yoke, todo, true", verb, folder, entry, ok)
		}
	}
	got := resolveAdapterScript("yoke", "todo")
	if got == "" || !isRegularFile(got) {
		t.Fatalf("resolveAdapterScript(yoke, todo) on an empty HOME = %q, want the materialized built-in wrapper", got)
	}
	want := filepath.ToSlash(filepath.Join(home, ".cache", "bashy", "embedded-adapters")) + "/"
	if !strings.HasPrefix(filepath.ToSlash(got), want) || !strings.HasSuffix(filepath.ToSlash(got), "/yoke/todo/todo.bsh") {
		t.Fatalf("todo adapter materialized at %q, want under %s and ending in yoke/todo/todo.bsh", got, want)
	}
	body, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte("# bashy-inproc-fallback")) {
		t.Fatalf("materialized todo wrapper lacks # bashy-inproc-fallback:\n%s", body)
	}
}

// Story 29c01704ba9d: the starter gate ran `bashy todo --app starter show ID`
// with BASHY_ADAPTERS_ROOT naming a staged root that held no yoke/todo. An
// explicit root is authoritative, so the command stops; the diagnostic must
// name that cause and the fix instead of a bare "not found".
func TestMissingAdapterUnderOverrideNamesCauseAndFix(t *testing.T) {
	origSelect := shapeSlotSelect
	t.Cleanup(func() { shapeSlotSelect = origSelect })
	shapeSlotSelect = func(string) (slot.Version, bool, error) { return slot.Version{}, false, nil }

	home := t.TempDir()
	root := t.TempDir() // a staged adapter root without yoke/todo
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, "bashy"))
	t.Setenv("BASHY_OFFLINE", "1")
	t.Setenv(adapterInprocEnv, "")
	t.Setenv(adaptersRootEnv, root)

	if got := resolveAdapterScript("yoke", "todo"); got != "" {
		t.Fatalf("resolveAdapterScript under an override without yoke/todo = %q, want empty (the override is authoritative)", got)
	}
	out, errStr, code := captureCommandAdapterRun(t, "yoke", "todo", "todo", []string{"--app", "starter", "show", "fb-25a8b77cda38", "--json"})
	if code != 127 {
		t.Fatalf("exit = %d, want 127; stdout=%q stderr=%q", code, out, errStr)
	}
	for _, want := range []string{
		"bashy todo: adapter yoke/todo/todo.bsh not found under " + adaptersRootEnv + "=" + root,
		"Add the adapter there",
		"unset " + adaptersRootEnv,
	} {
		if !strings.Contains(errStr, want) {
			t.Errorf("diagnostic lacks %q:\n%s", want, errStr)
		}
	}
}
