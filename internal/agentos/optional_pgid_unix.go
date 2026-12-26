//go:build !windows

package agentos

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

func setOptionalChildProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// forwardSignalsTo relays SIGINT/SIGTERM to the child's entire process group
// so grandchildren spawned by external tool wrappers also terminate cleanly.
func forwardSignalsTo(p *os.Process) func() {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-signals:
				if sig, ok := s.(syscall.Signal); ok {
					_ = syscall.Kill(-p.Pid, sig)
				} else {
					_ = p.Signal(s)
				}
			case <-done:
				return
			}
		}
	}()
	return func() {
		signal.Stop(signals)
		close(done)
	}
}
