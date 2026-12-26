//go:build !windows

package agentos

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/qiangli/yoke/pkg/binmgr"
)

const (
	optionalParentTermGrace = 200 * time.Millisecond
	optionalReadyFDEnv      = "BASHY_OPTIONAL_READY_FD"
)

func sigtermExitCode() int { return 128 + int(syscall.SIGTERM) }

// signalOptionalChildReady tells the outer bashy that optionalChildContext
// has installed SIGTERM and SIGUSR1 handlers in this child process. It is
// called only by runLinkedOptionalExt (never by tool.Lookup in-process tools),
// and always unsets the env var so it cannot leak to the tool itself.
func signalOptionalChildReady() {
	raw := os.Getenv(optionalReadyFDEnv)
	_ = os.Unsetenv(optionalReadyFDEnv)
	if raw == "" {
		return
	}
	fd, err := strconv.Atoi(raw)
	if err != nil || fd < 3 {
		return
	}
	f := os.NewFile(uintptr(fd), "optional-ready")
	if f == nil {
		return
	}
	_, _ = f.Write([]byte{'R'})
	_ = f.Close()
}

// startOptionalChildSignalForward catches SIGTERM on the outer bashy process.
// Before the child signals readiness over the ready pipe (either because it is
// still starting up before signal.Notify is installed, or because it is an
// in-process tool.Lookup tool that never installs SIGUSR1), the outer sends
// plain SIGTERM so the child exits 143 cleanly (never 158, never lost).
// Once the child has signalled readiness, the outer sends SIGUSR1 so a
// process-group SIGTERM never delivers a second SIGTERM to the tool.
// The outer bashy never kills the child; it waits for it.
func startOptionalChildSignalForward(cmd *exec.Cmd) (markStarted func(), gotTerm func() bool, stop func()) {
	var term, ready atomic.Bool
	ch := make(chan os.Signal, 2)
	started := make(chan struct{})
	done := make(chan struct{})
	var startOnce, stopOnce sync.Once

	r, w, pipeErr := os.Pipe()
	if pipeErr == nil {
		fd := 3 + len(cmd.ExtraFiles)
		cmd.ExtraFiles = append(cmd.ExtraFiles, w)
		cmd.Env = append(stripEnvKey(cmd.Env, optionalReadyFDEnv), optionalReadyFDEnv+"="+strconv.Itoa(fd))
		go func() {
			var buf [1]byte
			if n, err := r.Read(buf[:]); err == nil && n == 1 && buf[0] == 'R' {
				ready.Store(true)
			}
			_ = r.Close()
		}()
	}

	send := func() {
		if cmd.Process == nil {
			return
		}
		sig := syscall.SIGTERM
		if ready.Load() {
			sig = syscall.SIGUSR1
		}
		_ = cmd.Process.Signal(sig)
	}

	signal.Notify(ch, syscall.SIGTERM)
	go func() {
		sent := false
		pending := false
		for {
			select {
			case <-ch:
				term.Store(true)
				if !sent {
					if started == nil {
						sent = true
						send()
					} else {
						pending = true
					}
				}
			case <-started:
				started = nil
				if pending && !sent {
					sent = true
					send()
				}
			case <-done:
				return
			}
		}
	}()
	return func() {
			if pipeErr == nil {
				_ = w.Close()
			}
			startOnce.Do(func() { close(started) })
		},
		term.Load,
		func() {
			stopOnce.Do(func() {
				signal.Stop(ch)
				close(done)
				if pipeErr == nil {
					_ = r.Close()
					_ = w.Close()
				}
			})
		}
}

// optionalChildContext tracks SIGTERM and SIGUSR1 (from the outer bashy) in
// the --bashy-optional-tool child process.
//
// If the child receives SIGTERM itself while no binmgr.Command has been
// created yet (e.g. while downloading the tool), it cancels the context so the
// download aborts and the tool never starts. Once binmgr.Command has been
// called, a direct SIGTERM means the process group already delivered SIGTERM
// to the tool, so the context is NOT cancelled and the child simply waits.
// If the child receives only SIGUSR1 (SIGTERM went to the outer bashy alone)
// and no SIGTERM arrives within 200 ms, the context is cancelled so the tool
// receives exactly one SIGTERM.
func optionalChildContext(parent context.Context) (context.Context, func() bool, func()) {
	tracked, toolStarted := binmgr.WithCommandStarted(parent)
	ctx, cancel := context.WithCancel(tracked)
	var sawTerm atomic.Bool
	termCh := make(chan os.Signal, 2)
	usr1Ch := make(chan os.Signal, 2)
	done := make(chan struct{})
	signal.Notify(termCh, syscall.SIGTERM)
	signal.Notify(usr1Ch, syscall.SIGUSR1)
	go func() {
		var timer *time.Timer
		var timerC <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			select {
			case <-termCh:
				sawTerm.Store(true)
				if timer != nil {
					timer.Stop()
					timer = nil
					timerC = nil
				}
				if !toolStarted() {
					cancel()
				}
			case <-usr1Ch:
				if !sawTerm.Load() && timer == nil {
					timer = time.NewTimer(optionalParentTermGrace)
					timerC = timer.C
				}
			case <-timerC:
				timer = nil
				timerC = nil
				if !sawTerm.Load() {
					cancel()
				}
			case <-done:
				return
			}
		}
	}()
	return ctx, sawTerm.Load, func() {
		signal.Stop(termCh)
		signal.Stop(usr1Ch)
		close(done)
		cancel()
	}
}
