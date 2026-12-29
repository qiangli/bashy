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
	"sync/atomic"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
)

// A helper program is built by one process of its own, whoever needs it first.
// Every caller waits for that result, so a caller that ends or times out
// neither stops the build nor starts it anew. The locks are kernel locks: they
// end with the process that holds them. Only infrastructure errors let the
// wrapper build outside the queue.
const (
	adapterBuildFlag = "--bashy-build-adapter"
	// adapterNoWaitEnv asks for a quick answer: a helper that must be built
	// first is built in the background and the call ends with adapterNotReady.
	adapterNoWaitEnv = "BASHY_ADAPTER_BUILD_NOWAIT"
	adapterNotReady  = 75 // EX_TEMPFAIL
	// adapterBuildRetry is how long a build of unchanged source that gave no
	// program is answered from its record instead of being repeated.
	adapterBuildRetry = 2 * time.Minute
	adapterBuildStart = 20 * time.Second // for a builder to start and lock
	buildGiB          = 1 << 30
)

var (
	adapterBuildLimit = 10 * time.Minute // one build
	adapterBuildWait  = 20 * time.Minute // one caller, with the builds ahead

	errAdapterTimeout   = errors.New("build timed out; try again later")
	errAdapterPreparing = errors.New("is being prepared; try again in a minute")
	errAdapterNoResult  = errors.New("its build gave no result")
)

// adapterCompileError is what the compiler said about the helper's source.
type adapterCompileError string

func (e adapterCompileError) Error() string { return string(e) }

// adapterBuiltHere reports whether the wrapper compiles its folder in the
// usual way, so that the front door can do it ahead of the wrapper. A wrapper
// with a build of its own keeps it.
func adapterBuiltHere(script, folder, entry string) bool {
	data, err := os.ReadFile(script)
	dir := filepath.Dir(script)
	return err == nil && adapterHasGoModule(dir) && isRegularFile(filepath.Join(dir, "main.go")) &&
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

// The record of a build stands beside the program: the source's time, the
// state, the record's time, and the compiler's output. The state is the number
// of builders started, or how the build ended.
const (
	adapterTimedOut = "t"
	adapterRefused  = "x" // by the compiler
	adapterNoResult = "n"
)

func writeAdapterRecord(dir, bin, state, output string) error {
	f, err := os.OpenFile(bin+".build", os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// Written in place, so that a state fits even on a full disk.
	n, err := fmt.Fprintf(f, "%d %s %d\n%s", adapterSourceTime(dir).UnixNano(), state, time.Now().UnixNano(), output)
	if err == nil {
		err = f.Truncate(int64(n))
	}
	return errors.Join(err, f.Close())
}

// readAdapterRecord returns no state when there is no record of this source,
// or when it is too old to count.
func readAdapterRecord(dir, bin string, since time.Time) (state, output string, age time.Duration) {
	data, _ := os.ReadFile(bin + ".build")
	head, output, _ := strings.Cut(string(data), "\n")
	var source, at int64
	if n, _ := fmt.Sscanf(head, "%d %s %d", &source, &state, &at); n != 3 || source != adapterSourceTime(dir).UnixNano() {
		return "", "", 0
	}
	age, valid := time.Duration(time.Now().UnixNano()-at), adapterBuildRetry
	if state != adapterRefused && state != adapterNoResult && state != adapterTimedOut {
		valid = time.Hour
	}
	// A later caller can have a working proxy or different Go flags.
	if state == adapterRefused && since.After(time.Unix(0, at)) {
		return "", "", 0
	}
	if age < 0 || age > valid {
		return "", "", 0
	}
	return state, output, age
}

// adapterBuildDone reports whether the wait is over, and how the build ended.
func adapterBuildDone(dir, bin string, since time.Time) (bool, error) {
	if adapterFresh(dir, bin) {
		return true, nil
	}
	switch state, output, _ := readAdapterRecord(dir, bin, since); state {
	case adapterTimedOut:
		return true, errAdapterTimeout
	case adapterRefused:
		return true, adapterCompileError(output)
	case adapterNoResult:
		return true, errAdapterNoResult
	}
	return false, nil
}

func ensureAdapterBuilt(self string, env []string, dir, bin string, wait bool) error {
	started := time.Now()
	var since time.Time // NOWAIT accepts a recent refusal
	if wait {
		since = started
	}
	warned := false
	var ended atomic.Bool // the builder this call started
	for {
		if done, err := adapterBuildDone(dir, bin, since); done {
			return err
		}
		lock, err := lockfile.TryAcquire(bin+".lock", lockfile.Holder{Name: "bashy"})
		if err == nil { // nobody builds: not started yet, just ended, or died
			done, result := adapterBuildDone(dir, bin, since)
			state, _, age := readAdapterRecord(dir, bin, since)
			start := !done && (state == "" || age > adapterBuildStart || ended.Load())
			if start && state == "2" { // two builders died
				done, result = true, errAdapterNoResult
			} else if start {
				result = writeAdapterRecord(dir, bin, map[string]string{"": "1", "1": "2"}[state], "")
				done = result != nil
			}
			_ = lock.Release()
			if done {
				return result
			}
			if start {
				cmd := exec.Command(self, adapterBuildFlag, dir, bin)
				cmd.Env = env
				adapterBuildDetach(cmd)
				if err := cmd.Start(); err != nil {
					return err
				}
				ended.Store(false)
				go func() { _ = cmd.Wait(); ended.Store(true) }()
			}
		} else if !errors.Is(err, lockfile.ErrHeld) {
			return err
		}
		if !wait {
			return errAdapterPreparing
		}
		if time.Since(started) >= adapterBuildWait {
			return errAdapterTimeout
		}
		if !warned && time.Since(started) >= 5*time.Second {
			fmt.Fprintf(os.Stderr, "bashy: waiting for %s to build\n", filepath.Base(bin))
			warned = true
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// unitProgramBuilding reports whether the helper program a service runs is
// being built, or waits for its turn. On a new computer that takes minutes.
func unitProgramBuilding(u fleet.Service) bool {
	if len(u.Exec) < 2 || u.Exec[0] != "bashy" {
		return false
	}
	env := os.Environ()
	for k, v := range u.Env {
		env = append(env, k+"="+v)
	}
	name := adapterCachedBinary(env, "yoke", u.Exec[1]) + ".lock"
	if _, err := os.Stat(name); err != nil {
		return false
	}
	lock, err := lockfile.TryAcquire(name, lockfile.Holder{Name: "bashy"})
	if err == nil {
		_ = lock.Release()
	}
	return errors.Is(err, lockfile.ErrHeld)
}

// RunAdapterBuilder is the process that builds one helper.
func RunAdapterBuilder() {
	if len(os.Args) == 4 && os.Args[1] == adapterBuildFlag {
		buildAdapter(os.Args[2], os.Args[3])
		os.Exit(0) // the result is the program or the record
	}
}

func buildAdapter(dir, bin string) {
	lock, err := lockfile.AcquireWithin(bin+".lock", 2*time.Second, lockfile.Holder{Name: "bashy", Intent: "build " + filepath.Base(bin)})
	if err != nil {
		return // another process builds it
	}
	defer lock.Release()
	defer adapterBuildSlot(filepath.Dir(filepath.Dir(bin))).Release()
	if done, _ := adapterBuildDone(dir, bin, time.Time{}); done {
		return
	}
	left, _ := filepath.Glob(bin + ".build-*")
	for _, f := range left {
		_ = os.Remove(f) // of a builder that died
	}
	source := adapterSourceTime(dir)
	tmp := bin + ".build-" + strconv.Itoa(os.Getpid())
	defer os.Remove(tmp)
	output, err := compileAdapter(dir, tmp)
	if errors.Is(err, context.DeadlineExceeded) {
		_ = writeAdapterRecord(dir, bin, adapterTimedOut, "")
		return
	}
	if !source.Equal(adapterSourceTime(dir)) {
		_ = os.Remove(bin + ".build") // queue the changed source afresh
		return
	}
	if err == nil {
		if source.After(time.Now()) { // the clock was set back
			_ = os.Chtimes(tmp, source, source)
		}
		if os.Rename(tmp, bin) == nil && adapterFresh(dir, bin) {
			_ = os.Remove(bin + ".build")
			return
		}
	} else if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() > 0 &&
		writeAdapterRecord(dir, bin, adapterRefused, string(output)) == nil {
		return
	}
	_ = writeAdapterRecord(dir, bin, adapterNoResult, "")
}

func compileAdapter(dir, out string) ([]byte, error) {
	for _, k := range []string{adapterBuildTokenEnv, adapterExecEnv, adapterSelfEnv, invokedAsEnv, "BASHY_SELF"} {
		_ = os.Unsetenv(k)
	}
	args := []string{"build", "-p", strconv.Itoa(adapterBuildWidth(adapterFreeMemory(), runtime.NumCPU())), "-buildvcs=false", "-trimpath", "-o", out, "."}
	goCmd, err := exec.LookPath("go")
	if err != nil {
		goCmd, args = bashySelfPath(), append([]string{"go"}, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), adapterBuildLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, goCmd, args...)
	cmd.WaitDelay = 5 * time.Second
	// The go found may be bashy too: it must not wait for a helper itself.
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "BASHY_HINTS=off", adapterInprocEnv+"=1")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	var tree repairContain
	adapterBuildDetach(cmd)
	tree.prepare(cmd)
	// Cancellation must see the attached Windows job, even on a short deadline.
	attached, kill := make(chan struct{}), cmd.Cancel
	cmd.Cancel = func() error { <-attached; return kill() }
	err = cmd.Start()
	if err == nil {
		err = tree.attach(cmd)
		close(attached)
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		} else {
			err = cmd.Wait()
			tree.finish()
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return output.Bytes(), err
}

// adapterBuildSlot limits how many helpers this account builds side by side:
// two, or one when less than 8 GiB of memory is free. Without a usable lock
// there is no limit.
func adapterBuildSlot(root string) *lockfile.Lock {
	slots := adapterBuildSlots(adapterFreeMemory())
	for {
		for i := range slots {
			l, err := lockfile.TryAcquire(filepath.Join(root, fmt.Sprintf(".build-%d.lock", i)), lockfile.Holder{Name: "bashy"})
			if err == nil || !errors.Is(err, lockfile.ErrHeld) {
				return l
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
