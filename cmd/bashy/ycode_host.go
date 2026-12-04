package main

import (
	"github.com/qiangli/bashy/internal/agentos"
	"github.com/qiangli/ycode/pkg/harnessrunner"
	"github.com/qiangli/ycode/pkg/ycodecli"
)

// wireYcodeHost makes bashy the host of the ycode engine it links. The
// direction is one way: bashy imports ycode, and ycode imports nothing from
// bashy. What ycode's session runner needs from bashy's shell (the exec
// wiring and the preamble) it receives here as two hooks. Without them, a
// ycode started on its own starts the bashy program instead.
func wireYcodeHost() {
	agentos.YcodeMain = ycodecli.Main
	agentos.YcodeHasExplicitConfig = ycodecli.HasExplicitConfig
	harnessrunner.SessionWireExec = agentos.WireSessionExec(false)
	harnessrunner.SessionPreamble = agentos.PreambleFor
}
