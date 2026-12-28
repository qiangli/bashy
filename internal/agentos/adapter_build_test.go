// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build unix

package agentos

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"golang.org/x/sys/unix"
)

// buildFixture is a helper's source folder, its program's place, and a `go`
// that logs each start and end and then does what body says.
func buildFixture(t *testing.T, body string) (dir, bin, log string, env []string) {
	t.Helper()
	root := t.TempDir()
	dir, bin, log = filepath.Join(root, "src"), filepath.Join(root, "cache", "yoke", "sample"), filepath.Join(root, "log")
	script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do case $1 in -o) out=$2;; -p) p=$2;; esac; shift; done\n" +
		"echo start $$ $p >>" + log + "\n" + body + "\necho end >>" + log + "\n"
	for name, data := range map[string]string{"src/go.mod": "module sample\n", "src/main.go": "package main\n", "bin/go": script} {
		p := filepath.Join(root, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(data), 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	return dir, bin, log, append(os.Environ(), "PATH="+filepath.Join(root, "bin")+":/usr/bin:/bin")
}

const buildOK = "sleep 0.5; echo program >$out; chmod +x $out"

func buildStarts(t *testing.T, log string) int {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "start ")
}

func ensureMany(n int, dir, bin string, env []string) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { errs[i] = ensureAdapterBuilt(bashySelfPath(), env, dir, bin, true) })
	}
	wg.Wait()
	return errs
}

func TestAdapterBuildOnceForAllCallers(t *testing.T) {
	for _, n := range []int{2, 5, 10} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			dir, bin, log, env := buildFixture(t, buildOK)
			if err := errors.Join(ensureMany(n, dir, bin, env)...); err != nil {
				t.Fatal(err)
			}
			if got := buildStarts(t, log); got != 1 || !adapterFresh(dir, bin) {
				t.Fatalf("%d builds for %d callers, fresh=%v", got, n, adapterFresh(dir, bin))
			}
			// A newer source is built once more.
			later := time.Now().Add(time.Second)
			if err := os.Chtimes(filepath.Join(dir, "main.go"), later, later); err != nil {
				t.Fatal(err)
			}
			if adapterFresh(dir, bin) {
				t.Fatal("a program older than its source counts as current")
			}
		})
	}
}

func TestAdapterBuildSurvivesItsCaller(t *testing.T) {
	dir, bin, log, env := buildFixture(t, "sleep 2; echo program >$out; chmod +x $out")
	for range 5 { // callers that do not wait, as from a page
		start := time.Now()
		if err := ensureAdapterBuilt(bashySelfPath(), env, dir, bin, false); !errors.Is(err, errAdapterPreparing) {
			t.Fatalf("a caller that does not wait: %v", err)
		}
		if took := time.Since(start); took > time.Second {
			t.Fatalf("a caller that does not wait took %v", took)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := ensureAdapterBuilt(bashySelfPath(), env, dir, bin, true); err != nil {
		t.Fatal(err)
	}
	if got := buildStarts(t, log); got != 1 {
		t.Fatalf("%d builds, want 1", got)
	}
}

func TestAdapterBuildTakesOverFromADeadBuilder(t *testing.T) {
	// The first build kills the builder that started it.
	dir, bin, log, env := buildFixture(t, `[ $(grep -c start `+"$(dirname $0)/../log"+`) = 1 ] && { echo half >$out; kill -9 $PPID; sleep 0.2; exit 1; }; `+buildOK)
	if err := errors.Join(ensureMany(5, dir, bin, env)...); err != nil {
		t.Fatal(err)
	}
	if got := buildStarts(t, log); got != 2 {
		t.Fatalf("%d builds, want the dead one and one more", got)
	}
	if left, _ := filepath.Glob(bin + ".build-*"); len(left) != 0 {
		t.Fatalf("the dead builder's file is left: %v", left)
	}
}

func TestAdapterBuildFailureAnswersOnlyWaitersAndPages(t *testing.T) {
	dir, bin, log, env := buildFixture(t, "sleep 0.3; echo sample.go:1: no >&2; exit 1")
	for _, err := range append(ensureMany(5, dir, bin, env), ensureAdapterBuilt(bashySelfPath(), env, dir, bin, false)) {
		if err == nil || !strings.Contains(err.Error(), "sample.go:1: no") {
			t.Fatalf("a failed build says: %v", err)
		}
	}
	if got := buildStarts(t, log); got != 1 {
		t.Fatalf("%d builds of source that fails, want 1", got)
	}
	if err := ensureMany(1, dir, bin, env)[0]; err == nil || buildStarts(t, log) != 2 {
		t.Fatalf("later call did not retry: %v", err)
	}
	later := time.Now().Add(time.Second) // changed source is tried at once
	if err := os.Chtimes(filepath.Join(dir, "main.go"), later, later); err != nil {
		t.Fatal(err)
	}
	if err := ensureAdapterBuilt(bashySelfPath(), env, dir, bin, false); !errors.Is(err, errAdapterPreparing) {
		t.Fatalf("changed source was not tried again: %v", err)
	}
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); {
		if done, err := adapterBuildDone(dir, bin, time.Time{}); done {
			if err == nil || buildStarts(t, log) != 3 {
				t.Fatalf("changed source: %v", err)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("no result for changed source")
}

func TestAdapterBuildSourceChanges(t *testing.T) {
	dir, bin, log, env := buildFixture(t, `if [ ! -f edited ]; then touch edited main.go; sleep 0.2; fi; `+buildOK)
	if err := ensureMany(1, dir, bin, env)[0]; err != nil || buildStarts(t, log) != 2 || !adapterFresh(dir, bin) {
		t.Fatalf("build after edit: %v", err)
	}
}

func TestAdapterBuildsShareTheSlots(t *testing.T) {
	root := t.TempDir()
	var held []*lockfile.Lock
	for i := range 2 {
		l, err := lockfile.TryAcquire(filepath.Join(root, ".build-"+strconv.Itoa(i)+".lock"), lockfile.Holder{Name: "test"})
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, l)
	}
	got := make(chan error, 1)
	go func() {
		got <- adapterBuildSlot(root).Release()
	}()
	select {
	case err := <-got:
		t.Fatalf("a third build started beside two: %v", err)
	case <-time.After(time.Second):
	}
	for _, l := range held {
		_ = l.Release()
	}
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}

func TestAdapterBuildWidthFollowsMemory(t *testing.T) {
	for _, c := range []struct {
		free              uint64
		cpus, slots, wide int
	}{{0, 8, 1, 1}, {3 * buildGiB, 8, 1, 1}, {7 * buildGiB, 8, 1, 3}, {16 * buildGiB, 8, 2, 4}, {64 * buildGiB, 8, 2, 8}} {
		if s, w := adapterBuildSlots(c.free), adapterBuildWidth(c.free, c.cpus); s != c.slots || w != c.wide {
			t.Errorf("%d GiB free: %d side by side, -p %d; want %d and %d", c.free/buildGiB, s, w, c.slots, c.wide)
		}
	}
}

// fallsBack wants an answer that lets the wrapper run, not one that ends the
// call, after at most so many builds.
func fallsBack(t *testing.T, err error, log string, builds int) {
	t.Helper()
	_, refused := errors.AsType[adapterCompileError](err)
	if err == nil || refused || errors.Is(err, errAdapterPreparing) {
		t.Fatalf("the wrapper does not get its turn: %v", err)
	}
	if data, _ := os.ReadFile(log); strings.Count(string(data), "start ") != builds {
		t.Fatalf("%d builds, want %d", strings.Count(string(data), "start "), builds)
	}
}

func TestAdapterBuildFallsBackWithoutAResult(t *testing.T) {
	ensure := func(dir, bin string, env []string) error { return ensureMany(1, dir, bin, env)[0] }
	t.Run("the program cannot be replaced", func(t *testing.T) {
		dir, bin, log, env := buildFixture(t, buildOK)
		if err := os.MkdirAll(filepath.Join(bin, "in-use"), 0o755); err != nil {
			t.Fatal(err)
		}
		fallsBack(t, ensure(dir, bin, env), log, 1)
		fallsBack(t, ensure(dir, bin, env), log, 1)
		// Nor does a page stay at "is being prepared".
		fallsBack(t, ensureAdapterBuilt(bashySelfPath(), env, dir, bin, false), log, 1)
	})
	t.Run("the lock cannot be opened", func(t *testing.T) {
		dir, bin, log, env := buildFixture(t, buildOK)
		if err := os.MkdirAll(bin+".lock", 0o755); err != nil {
			t.Fatal(err)
		}
		fallsBack(t, ensure(dir, bin, env), log, 0)
	})
	t.Run("the record cannot be written", func(t *testing.T) {
		dir, bin, log, env := buildFixture(t, "echo sample.go:1: no >&2; exit 1")
		if err := os.MkdirAll(bin+".build", 0o755); err != nil {
			t.Fatal(err)
		}
		fallsBack(t, ensure(dir, bin, env), log, 0)
	})
	t.Run("the builder cannot start", func(t *testing.T) {
		dir, bin, log, env := buildFixture(t, buildOK)
		fallsBack(t, ensureAdapterBuilt(filepath.Join(dir, "absent"), env, dir, bin, true), log, 0)
	})
	t.Run("the builders die", func(t *testing.T) {
		dir, bin, log, env := buildFixture(t, "kill -9 $PPID; sleep 0.2; exit 1")
		fallsBack(t, ensure(dir, bin, env), log, 2)
	})

}

func TestAdapterBuildWithoutASlotLock(t *testing.T) {
	dir, bin, log, env := buildFixture(t, buildOK)
	root := filepath.Dir(filepath.Dir(bin))
	if err := os.MkdirAll(filepath.Join(root, ".build-0.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureMany(1, dir, bin, env)[0]; err != nil || buildStarts(t, log) != 1 {
		t.Fatalf("a slot that cannot be locked: %v, %d builds", err, buildStarts(t, log))
	}
}

func TestAdapterBuildOfSourceFromTheFuture(t *testing.T) {
	dir, bin, log, env := buildFixture(t, buildOK)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "main.go"), later, later); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := ensureMany(1, dir, bin, env)[0]; err != nil || buildStarts(t, log) != 1 {
			t.Fatalf("%v, %d builds", err, buildStarts(t, log))
		}
	}
}

// buildsItself names every embedded helper that compiles in a way of its own,
// outside the front door's limit.
var buildsItself = map[string]string{
	"yoke/dag/dag.bsh":                 "keeps a build log and an answer of its own",
	"toolchain/zig/zig.bsh":            "keeps a build log and an answer of its own",
	"bundled/tray/tray.bsh":            "needs cgo",
	"bundled/desk/chart/chart.bsh":     "has a cache of its own; built when its window is opened",
	"bundled/desk/form/form.bsh":       "has a cache of its own; built when its window is opened",
	"bundled/desk/notepad/notepad.bsh": "has a cache of its own; built when its window is opened",
	"bundled/desk/page/page.bsh":       "has a cache of its own; built when its window is opened",
	"bundled/desk/viewer/viewer.bsh":   "has a cache of its own; built when its window is opened",
	"bundled/today/checks/go.bsh":      "a check that compiles a sample, not a helper",
}

// Every embedded helper that compiles is built by the front door or is named
// above, so a new one cannot escape the limit unseen.
func TestAdapterBuildCoversTheEmbeddedHelpers(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Skip("no source tree")
	}
	built, own := map[string]bool{}, 0
	err := fs.WalkDir(adapterembed.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".bsh" {
			return err
		}
		data, err := fs.ReadFile(adapterembed.FS, p)
		if err != nil || !regexp.MustCompile(`(?m)^[^#\n]*\bbuild\b.* -o `).Match(data) {
			return err
		}
		entry := path.Base(path.Dir(p))
		if buildsItself[p] != "" {
			own++
		} else if entry+".bsh" == path.Base(p) && adapterBuiltHere(filepath.Join(root, p), path.Dir(path.Dir(p)), entry) {
			built[p] = true
		} else {
			t.Errorf("%s compiles, but is neither built by the front door nor named as an exception", p)
		}
		return nil
	})
	if err != nil || own != len(buildsItself) {
		t.Errorf("%v; %d of %d exceptions exist", err, own, len(buildsItself))
	}
	for _, name := range []string{"sprint", "todo", "stats"} {
		if !built["yoke/"+name+"/"+name+".bsh"] {
			t.Errorf("%s is not built by the front door", name)
		}
	}
	t.Logf("%d helpers are built by the front door", len(built))
}

// Re-enter the test binary for builders and give the wrapper a distinct exit.
func adapterDoor(t *testing.T, body string) (bin, log string) {
	t.Helper()
	dir, bin, log, env := buildFixture(t, body)
	root := filepath.Dir(dir)
	src := filepath.Join(root, "yoke", "sample")
	if err := os.MkdirAll(filepath.Dir(src), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, src); err != nil {
		t.Fatal(err)
	}
	script := `bin="${cache:-/adapters}/yoke/sample$ext"
  (cd "$here" && GOWORK=off CGO_ENABLED=0 run_go build -buildvcs=false -trimpath -o "$bin.tmp.$$" . &&
  mv "$bin.tmp.$$" "$bin")
`
	self := filepath.Join(root, "self")
	shim := "#!/bin/sh\nif [ \"$1\" = --bashy-build-adapter ]; then echo $$ >" + root + "/builder; exec \"" + bashySelfPath() + "\" \"$@\"; fi\necho wrapper >>" + log + "\nexit 42\n"
	for name, data := range map[string]string{filepath.Join(src, "sample.bsh"): script, self: shim} {
		if err := os.WriteFile(name, []byte(data), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("BASHY_SELF", self)
	t.Setenv(adaptersRootEnv, root)
	t.Setenv(adapterCacheEnvKey, filepath.Dir(filepath.Dir(bin)))
	t.Setenv("PATH", strings.TrimPrefix(env[len(env)-1], "PATH="))
	t.Setenv(adapterNoWaitEnv, "")
	old := adapterBuildWait
	adapterBuildWait = 90 * time.Second
	t.Cleanup(func() { adapterBuildWait = old })
	return bin, log
}

func sampleDoor() int { return runCommandAdapter("yoke", "sample", "sample", nil) }

func TestRunCommandAdapterTimeout(t *testing.T) {
	for _, which := range []string{"caller", "build"} {
		t.Run(which, func(t *testing.T) {
			bin, log := adapterDoor(t, `(sleep 5; echo survived >>../../log) & wait`)
			t.Setenv("BASHY_TEST_SHORT_BUILD", "1")
			if which == "caller" {
				adapterBuildWait = 400 * time.Millisecond
			}
			codes := make(chan int, 10)
			for range 10 {
				go func() { codes <- sampleDoor() }()
			}
			for range 10 {
				if code := <-codes; code != 75 {
					t.Errorf("exit %d, want 75", code)
				}
			}
			// The detached build may still be running after a caller timeout.
			for deadline := time.Now().Add(90 * time.Second); ; {
				state, _, _ := readAdapterRecord(filepath.Join(filepath.Dir(log), "yoke", "sample"), bin, time.Time{})
				if state == adapterTimedOut {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("no build timeout recorded")
				}
				time.Sleep(100 * time.Millisecond)
			}
			time.Sleep(1500 * time.Millisecond)
			data, _ := os.ReadFile(log)
			if buildStarts(t, log) != 1 || strings.Contains(string(data), "wrapper") || strings.Contains(string(data), "survived") {
				t.Fatalf("unexpected build log: %s", data)
			}
		})
	}
}

func TestRunCommandAdapterWaitsForSlot(t *testing.T) {
	bin, log := adapterDoor(t, `[ "$BASHY_ADAPTER_INPROC" = 1 ] && [ "$p" -gt 0 ] || exit 1; `+buildOK)
	root := filepath.Dir(filepath.Dir(bin))
	var held []*lockfile.Lock
	for i := range 2 {
		l, err := lockfile.TryAcquire(filepath.Join(root, ".build-"+strconv.Itoa(i)+".lock"), lockfile.Holder{Name: "test"})
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, l)
	}
	stderr := captureStderr(t, func() {
		done := make(chan int, 1)
		go func() { done <- sampleDoor() }()
		time.Sleep(5500 * time.Millisecond)
		if _, err := os.Stat(log); !os.IsNotExist(err) {
			t.Error("build started without a slot")
		}
		data, _ := os.ReadFile(filepath.Join(filepath.Dir(log), "builder"))
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if group, e := unix.Getpgid(pid); err != nil || e != nil || group != pid {
			t.Errorf("builder %d in group %d: %v", pid, group, e)
		}
		for _, l := range held {
			_ = l.Release()
		}
		if code := <-done; code != 42 {
			t.Errorf("wrapper exit %d", code)
		}
	})
	if strings.Count(stderr, "waiting for sample") != 1 || buildStarts(t, log) != 1 || !isExecutableFile(bin) {
		t.Fatalf("expected one notice and one build: %s", stderr)
	}
}

func TestRunCommandAdapterBuildFallback(t *testing.T) {
	t.Run("signal", func(t *testing.T) {
		_, log := adapterDoor(t, "kill -9 $$")
		if code := sampleDoor(); code != 42 || buildStarts(t, log) != 1 {
			t.Fatalf("signal: exit %d", code)
		}
	})
	t.Run("slot lock error", func(t *testing.T) {
		bin, log := adapterDoor(t, buildOK)
		if err := os.MkdirAll(filepath.Join(filepath.Dir(filepath.Dir(bin)), ".build-0.lock"), 0755); err != nil {
			t.Fatal(err)
		}
		if code := sampleDoor(); code != 42 || buildStarts(t, log) != 1 || !isExecutableFile(bin) {
			t.Fatalf("slot lock error: exit %d", code)
		}
	})
	t.Run("start error", func(t *testing.T) {
		bin, _ := adapterDoor(t, buildOK)
		t.Setenv("BASHY_SELF", bin+".missing")
		stderr := captureStderr(t, func() {
			if code := sampleDoor(); code != 126 {
				t.Errorf("missing wrapper: exit %d", code)
			}
		})
		if strings.Count(stderr, bin+".missing") != 2 {
			t.Fatalf("expected both builder and wrapper attempts: %s", stderr)
		}
	})
}
