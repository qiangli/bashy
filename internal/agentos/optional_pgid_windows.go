//go:build windows

package agentos

import (
	"os"
	"os/exec"
	"os/signal"
)

func setOptionalChildProcAttr(*exec.Cmd) {}

func forwardSignalsTo(p *os.Process) func() {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-signals:
				_ = p.Signal(s)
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
