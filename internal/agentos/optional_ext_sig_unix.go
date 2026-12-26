//go:build !windows

package agentos

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/qiangli/yoke/pkg/binmgr"
)

const optionalParentTermGrace = 200 * time.Millisecond

func sigtermExitCode() int { return 128 + int(syscall.SIGTERM) }

// startOptionalChildSignalForward catches SIGTERM on the outer bashy process
// and notifies the --bashy-optional-tool child with SIGUSR1 instead of a
// second SIGTERM. The outer bashy never kills the child; it waits for it.
func startOptionalChildSignalForward(cmd *exec.Cmd) (markStarted func(), gotTerm func() bool, stop func()) {
	var term atomic.Bool
	ch := make(chan os.Signal, 2)
	started := make(chan struct{})
	done := make(chan struct{})
	var startOnce, stopOnce sync.Once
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
						if cmd.Process != nil {
							sent = true
							_ = cmd.Process.Signal(syscall.SIGUSR1)
						}
					} else {
						pending = true
					}
				}
			case <-started:
				started = nil
				if pending && !sent && cmd.Process != nil {
					sent = true
					_ = cmd.Process.Signal(syscall.SIGUSR1)
				}
			case <-done:
				return
			}
		}
	}()
	return func() {
			startOnce.Do(func() { close(started) })
		},
		term.Load,
		func() {
			stopOnce.Do(func() {
				signal.Stop(ch)
				close(done)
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
