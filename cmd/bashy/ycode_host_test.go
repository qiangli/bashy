package main

import (
	"testing"

	"github.com/qiangli/bashy/internal/agentos"
	"github.com/qiangli/ycode/pkg/harnessrunner"
)

// The in-process ycode engine must run its shell sessions on bashy's own
// wiring. If a hook is left unset the engine silently falls back to starting
// a bashy program, which is the standalone behaviour, not the hosted one.
func TestWireYcodeHostSetsTheSessionHooks(t *testing.T) {
	prevMain, prevCfg := agentos.YcodeMain, agentos.YcodeHasExplicitConfig
	prevWire, prevPre := harnessrunner.SessionWireExec, harnessrunner.SessionPreamble
	t.Cleanup(func() {
		agentos.YcodeMain, agentos.YcodeHasExplicitConfig = prevMain, prevCfg
		harnessrunner.SessionWireExec, harnessrunner.SessionPreamble = prevWire, prevPre
	})
	agentos.YcodeMain, agentos.YcodeHasExplicitConfig = nil, nil
	harnessrunner.SessionWireExec, harnessrunner.SessionPreamble = nil, nil

	wireYcodeHost()

	if agentos.YcodeMain == nil || agentos.YcodeHasExplicitConfig == nil {
		t.Fatal("the ycode entry points are not wired")
	}
	if harnessrunner.SessionWireExec == nil {
		t.Fatal("SessionWireExec is not set: hosted sessions would start a bashy program")
	}
	if harnessrunner.SessionPreamble == nil {
		t.Fatal("SessionPreamble is not set")
	}
	if harnessrunner.SessionPreamble(true) == harnessrunner.SessionPreamble(false) {
		t.Fatal("the preamble does not follow the session's agent mode")
	}
}
