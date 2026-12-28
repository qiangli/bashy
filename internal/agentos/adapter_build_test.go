// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build unix

package agentos

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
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
	dir, bin, log, env := buildFixture(t, `[ $(grep -c start `+"$(dirname $0)/../log"+`) = 1 ] && { echo half >$out; kill -9 $PPID; exit 1; }; `+buildOK)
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

func TestAdapterBuildFailureIsNotRepeated(t *testing.T) {
	dir, bin, log, env := buildFixture(t, "echo sample.go:1: no >&2; exit 1")
	for _, err := range append(ensureMany(5, dir, bin, env), ensureMany(1, dir, bin, env)...) {
		if err == nil || !strings.Contains(err.Error(), "sample.go:1: no") {
			t.Fatalf("a failed build says: %v", err)
		}
	}
	if got := buildStarts(t, log); got != 1 {
		t.Fatalf("%d builds of source that fails, want 1", got)
	}
	later := time.Now().Add(time.Second) // changed source is tried at once
	if err := os.Chtimes(filepath.Join(dir, "main.go"), later, later); err != nil {
		t.Fatal(err)
	}
	if err := ensureMany(1, dir, bin, env)[0]; err == nil || buildStarts(t, log) != 2 {
		t.Fatalf("changed source was not tried again: %v", err)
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
		l, err := adapterBuildSlot(root)
		if err == nil {
			err = l.Release()
		}
		got <- err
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

// Every shipped wrapper that builds its folder in the usual way is built by
// the front door, so none of them can start builds side by side.
func TestAdapterBuildCoversTheWrappers(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Skip("no source tree")
	}
	covered := 0
	for _, folder := range []string{"yoke", "toolchain"} {
		scripts, _ := filepath.Glob(filepath.Join(root, folder, "*", "*.bsh"))
		for _, p := range scripts {
			entry := filepath.Base(filepath.Dir(p))
			data, _ := os.ReadFile(p)
			if !strings.Contains(string(data), "run_go build") || entry+".bsh" != filepath.Base(p) {
				continue
			}
			if adapterBuiltHere(p, folder, entry) {
				covered++
			} else {
				t.Logf("builds by itself: %s/%s", folder, entry)
			}
		}
	}
	if covered < 80 {
		t.Fatalf("the front door builds only %d helpers", covered)
	}
}
