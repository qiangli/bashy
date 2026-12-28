// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/resources"
)

// A helper program is built by one process of its own, whoever needs it first.
// Every caller waits for that result, so a caller that ends or times out
// neither stops the build nor starts it anew. The locks are kernel locks: they
// end with the process that holds them.
const (
	adapterBuildFlag = "--bashy-build-adapter"
	// adapterNoWaitEnv asks for a quick answer: a helper that must be built
	// first is built in the background and the call ends with adapterNotReady.
	adapterNoWaitEnv = "BASHY_ADAPTER_BUILD_NOWAIT"
	adapterNotReady  = 75 // EX_TEMPFAIL
	// adapterBuildRetry is how long a failed build of unchanged source is
	// answered from its record instead of being repeated.
	adapterBuildRetry = 2 * time.Minute
	buildGiB          = 1 << 30
)

var errAdapterPreparing = errors.New("is being prepared; try again in a minute")

// adapterBuiltHere reports whether the wrapper compiles its folder in the
// usual way, so that the front door can do it ahead of the wrapper. A wrapper
// with a build of its own keeps it.
func adapterBuiltHere(script, folder, entry string) bool {
	data, err := os.ReadFile(script)
	return err == nil && adapterHasGoModule(filepath.Dir(script)) &&
		bytes.Contains(data, []byte("/adapters}/"+folder+"/"+entry+`$ext"`)) &&
		bytes.Contains(data, []byte("\n  (cd \"$here\" && GOWORK=off CGO_ENABLED=0 run_go build -buildvcs=false -trimpath -o \"$bin.tmp.$$\" . &&"))
}

// adapterSourceTime is the newest change of the helper's source.
func adapterSourceTime(dir string) time.Time {
	mod := filepath.Join(dir, "go.mod")
	if !isRegularFile(mod) {
		mod = filepath.Join(filepath.Dir(dir), "go.mod")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	var newest time.Time
	for _, f := range append(files, mod) {
		if fi, err := os.Stat(f); err == nil && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	return newest
}

func adapterFresh(dir, bin string) bool {
	fi, err := os.Stat(bin)
	return err == nil && isExecutableFile(bin) && !adapterSourceTime(dir).After(fi.ModTime())
}

// adapterBuildFailure returns the output of a failed build of this source.
func adapterBuildFailure(dir, bin string) (string, bool) {
	fi, err := os.Stat(bin + ".failed")
	if err != nil || time.Since(fi.ModTime()) > adapterBuildRetry {
		return "", false
	}
	data, _ := os.ReadFile(bin + ".failed")
	stamp, output, ok := strings.Cut(string(data), "\n")
	return output, ok && stamp == strconv.FormatInt(adapterSourceTime(dir).UnixNano(), 10)
}

// ensureAdapterBuilt returns once the helper is built, with the build's output
// when it failed.
func ensureAdapterBuilt(self string, env []string, dir, bin string, wait bool) error {
	var started time.Time
	for starts := 0; ; {
		if adapterFresh(dir, bin) {
			return nil
		}
		if output, failed := adapterBuildFailure(dir, bin); failed {
			return errors.New(output)
		}
		// A free lock means that nobody builds: nobody has started yet, or
		// the builder died.
		if time.Since(started) > 3*time.Second {
			if l, err := lockfile.TryAcquire(bin+".lock", lockfile.Holder{Name: "bashy"}); err == nil {
				_ = l.Release()
				if starts++; starts > 3 {
					return errors.New("its build ended three times without a result")
				}
				cmd := exec.Command(self, adapterBuildFlag, dir, bin)
				cmd.Env = env
				stewardDetach(cmd)
				if err := cmd.Start(); err != nil {
					return err
				}
				go func() { _ = cmd.Wait() }()
			} else if !errors.Is(err, lockfile.ErrHeld) {
				return err
			}
			started = time.Now()
		}
		if !wait {
			return errAdapterPreparing
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// RunAdapterBuilder is the process that builds one helper.
func RunAdapterBuilder() {
	if len(os.Args) == 4 && os.Args[1] == adapterBuildFlag {
		if err := buildAdapter(os.Args[2], os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, "bashy:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func buildAdapter(dir, bin string) error {
	lock, err := lockfile.AcquireWithin(bin+".lock", 2*time.Second, lockfile.Holder{Name: "bashy", Intent: "build " + filepath.Base(bin)})
	if errors.Is(err, lockfile.ErrHeld) {
		return nil // another process builds it
	}
	if err != nil {
		return err
	}
	defer lock.Release()
	slot, err := adapterBuildSlot(filepath.Dir(filepath.Dir(bin)))
	if err != nil {
		return err
	}
	defer slot.Release()
	if _, failed := adapterBuildFailure(dir, bin); failed || adapterFresh(dir, bin) {
		return nil
	}
	left, _ := filepath.Glob(bin + ".build-*")
	for _, f := range left {
		_ = os.Remove(f) // of a builder that died
	}
	source := adapterSourceTime(dir)
	tmp := bin + ".build-" + strconv.Itoa(os.Getpid())
	args := []string{"build", "-p", strconv.Itoa(adapterBuildWidth(adapterFreeMemory(), runtime.NumCPU())), "-buildvcs=false", "-trimpath", "-o", tmp, "."}
	for _, k := range []string{adapterBuildTokenEnv, adapterExecEnv, adapterSelfEnv, invokedAsEnv, "BASHY_SELF"} {
		_ = os.Unsetenv(k)
	}
	env := append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	goCmd, err := exec.LookPath("go")
	if err != nil {
		goCmd, args = bashySelfPath(), append([]string{"go"}, args...)
		env = append(env, "BASHY_HINTS=off", adapterInprocEnv+"=1")
	}
	cmd := exec.Command(goCmd, args...)
	cmd.Dir, cmd.Env = dir, env
	output, err := cmd.CombinedOutput()
	if err == nil {
		if err = os.Rename(tmp, bin); err == nil {
			_ = os.Remove(bin + ".failed")
			return nil
		}
	}
	_ = os.Remove(tmp)
	record := fmt.Sprintf("%d\n%s%v\n", source.UnixNano(), output, err)
	return errors.Join(err, os.WriteFile(bin+".failed", []byte(record), 0o600))
}

// adapterBuildSlot limits how many helpers this account builds side by side:
// two, or one when less than 8 GiB of memory is free.
func adapterBuildSlot(root string) (*lockfile.Lock, error) {
	slots := adapterBuildSlots(adapterFreeMemory())
	for {
		for i := range slots {
			l, err := lockfile.TryAcquire(filepath.Join(root, fmt.Sprintf(".build-%d.lock", i)), lockfile.Holder{Name: "bashy"})
			if err == nil || !errors.Is(err, lockfile.ErrHeld) {
				return l, err
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func adapterBuildSlots(free uint64) int {
	if free < 8*buildGiB {
		return 1
	}
	return 2
}

// adapterBuildWidth is go build's -p: one step for each 2 GiB of free memory,
// shared among the slots.
func adapterBuildWidth(free uint64, cpus int) int {
	return max(1, min(int(free/(2*buildGiB))/adapterBuildSlots(free), cpus))
}

// adapterFreeMemory is the free memory of the computer or of the control
// group this process runs in, whichever is less. Zero means unknown.
func adapterFreeMemory() uint64 {
	free, ok := probeRAM()
	if !ok {
		if sys, err := resources.Collect(context.Background(), resources.Options{}); err == nil {
			free = sys.Memory.AvailableBytes
		}
	}
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return free
	}
	_, group, ok := strings.Cut(strings.TrimSpace(string(data)), "0::")
	if !ok {
		return free
	}
	number := func(p, key string) (uint64, bool) {
		b, _ := os.ReadFile(p)
		for line := range strings.Lines(string(b)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), key); ok {
				n, err := strconv.ParseUint(v, 10, 64)
				return n, err == nil
			}
		}
		return 0, false
	}
	for dir := filepath.Join("/sys/fs/cgroup", group); strings.HasPrefix(dir, "/sys/fs/cgroup"); dir = filepath.Dir(dir) {
		if limit, ok := number(filepath.Join(dir, "memory.max"), ""); ok {
			used, _ := number(filepath.Join(dir, "memory.current"), "")
			cache, _ := number(filepath.Join(dir, "memory.stat"), "inactive_file ")
			used -= min(cache, used) // given back when a program needs it
			free = min(free, limit-min(used, limit))
		}
	}
	return free
}
