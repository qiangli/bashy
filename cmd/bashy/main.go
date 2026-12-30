// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

// Command bashy is the AgentOS system shell: the same shell core as `bash`,
// plus the coreutils pure-Go userland, the `yc` code-intel verbs, and the
// front-door subcommands (`bashy weave …`, `bashy podman …`). It is the
// self-contained bootstrapper for a whole unix-like userland (bash + coreutils
// + pkg + external tools). Built independently of cmd/bash; the coreutils
// import lives only here (via internal/agentos), so the pure `bash` drop-in
// never carries it.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bashsharp/bashsharp/front"
	"github.com/qiangli/yoke/pkg/policy/coord"
	"github.com/qiangli/yoke/pkg/telemetry"

	_ "github.com/qiangli/coreutils/cmds/all"
	"github.com/qiangli/coreutils/multicall"
	"github.com/qiangli/coreutils/tool"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/bash/interp/ownedexec"
	"github.com/qiangli/bashy/internal/agentos"
	_ "github.com/qiangli/coreutils/cmds/dir"
	_ "github.com/qiangli/coreutils/cmds/vdir"
	"github.com/qiangli/ycode/pkg/ycodecli"

	// Embedded CA roots, used only when the system has none: the offline
	// image is FROM scratch (no /etc/ssl), and bashy provisions its own
	// toolchains (uv/CPython, Go, …) over HTTPS from inside it.
	_ "golang.org/x/crypto/x509roots/fallback"
)

func init() {
	// A link named sh or bash is a shell-only entry point. Keep the CLI's
	// default (PATH-based) external-command resolver; AgentOS would intercept
	// utility names before PATH and invalidate the certification shell route.
	if shellInvocation(os.Args[0]) {
		return
	}
	agentos.RunScratchAdapter()
	agentos.RunAdapterBuilder()
	agentos.RunOptionalTool()
	if utilityInvocation(os.Args[0]) {
		return
	}
	// `bashy ycode`: the YAML agent engine, wired here so internal/agentos
	// does not import it. ycode imports nothing from bashy.
	wireYcodeHost()
	// The engine's terminal frontend is ycode's native TUI; a literal line
	// typed there (ladder rung 0/1) runs on bashy itself, byte-identically.
	ycodecli.LiteralShell = cli.LiteralCommand
	ycodecli.LiteralCommands = tool.Names
	agentos.RunningAsBashy = true
	cli.AgentOSDispatch = agentos.Dispatch
	cli.AgentOSWireExec = agentos.WireExec
	cli.AgentOSShellStartup = agentos.ShellStartup
	cli.AgentOSObserveDirectory = agentos.ObserveIndexDirectory
	cli.AgentOSPreamble = agentos.Preamble
	cli.AgentOSUsage = agentos.Usage
	cli.AgentOSCommandLineNoExec = agentos.PosixDryRunNoExec
	cli.AgentOSStrictPosixParse = agentos.PosixDryRunNoExec
	cli.AgentOSBashPPDefault = true
	cli.VersionProduct = "bashy"
	cli.VersionCompatibility = "GNU Bash 5.3 compatible"
	// Keep the fork's nohup/setsid builtins: the in-process matrix shell needs
	// `nohup foo &` to outlive a closed SSH session, which an external nohup
	// over a goroutine job can't provide. (The pure `bash` drop-in suppresses
	// them for strict bash 5.3 fidelity.)
	cli.SuppressedForkBuiltins = nil
}

func main() {
	if !utilityInvocation(os.Args[0]) {
		// Resolve the page name before policy checks and dispatch. Both
		// spellings use the existing registration, including personal views.
		if !shellInvocation(os.Args[0]) && len(os.Args) > 1 {
			i := 1
			if os.Args[1] == "help" && len(os.Args) > 2 {
				i++
			}
			if (os.Args[i] == "brief" || os.Args[i] == "Today") && !pageNameTaken(os.Args[i]) {
				os.Args[i] = "today"
			}
		}
		os.Args = agentos.StartArgs(os.Args)
	}
	adoptingOwnedFrame := len(os.Args) == 2 && os.Args[1] == ownedexec.Sentinel
	if err := ownedexec.Adopt(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(126)
	}
	cli.NormalizeHostEnv()
	// Windows spells it Path; the engine's pipeline stages and & jobs need PATH.
	respellInheritedPath()
	if adoptingOwnedFrame {
		cli.AdoptGoSourceProcessEnvironment()
	}
	// The gateway cap (BASHY_GATEWAY_CAP) is checked before every entry
	// point below — a capped child refuses here, never unconfined. Unset
	// leaves every path below unchanged.
	if code, handled := gatewayCapMain(); handled {
		os.Exit(code)
	}
	if utilityInvocation(os.Args[0]) {
		multicall.Main("coreutils")
		return
	}
	// A shaped app's unit (`bashy -c BODY NAME` with $BASHY_APP_BOUNDARY)
	// runs under yoke's data boundary, before any AgentOS surface or
	// telemetry starts; unset leaves every path below unchanged.
	if code, handled := appBoundaryMain(os.Args, os.Stdin, os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	if shellInvocation(os.Args[0]) {
		installInheritedSignalIgnores()
		cli.Main()
		return
	}
	// Job-carrier helper mode (a re-exec of this binary standing in for one
	// background job) must not initialize telemetry or any AgentOS surface:
	// intercept it before everything. cli.Main also intercepts, but by then
	// telemetry.Init below would already have run. Never returns in helper mode.
	cli.MaybeRunJobCarrierHelper()
	if wantsBrief(os.Args, os.Stdin) {
		printBrief(os.Stdout)
		return
	}
	agentos.MarkOutputParent()
	installInheritedSignalIgnores()

	// The OTel plane. A no-op unless OTEL_EXPORTER_OTLP_ENDPOINT is set — no exporter,
	// no batcher, no goroutine, no cost — so an ordinary interactive shell pays nothing.
	//
	// It lives in cmd/bashy and NOT in the shared internal/cli, because cmd/bash is the
	// pure Bash 5.3 drop-in and must stay lean and behaviourally exact. A drop-in that
	// dials a collector is not a drop-in.
	shutdown := telemetry.Init(context.Background())

	// NOT `defer`. A shell exits with os.Exit, and OS.EXIT DOES NOT RUN DEFERS.
	//
	// The first version of this used defer. It compiled, five unit tests passed against
	// an in-memory span recorder, and a real collector received ZERO BYTES — the batch
	// processor was never flushed, so every span died in memory at exit. A test that
	// mocks the emitter proves the emitter was called; it does not prove the data
	// arrived.
	cli.AgentOSShutdown = func() {
		_ = shutdown(context.Background())
	}
	if check := front.ShellCheck; check != nil {
		front.ShellCheck = func(in front.GoSourceInput) error {
			if err := check(in); err != nil {
				return err
			}
			agentos.CheckScriptLimits(in)
			return nil
		}
	}
	cli.AgentOSScriptSkipped = agentos.ScriptSkipped
	cli.AgentOSScriptStart = func() {
		if agentos.ScriptClaimsEnabled() {
			coord.BeginScript()
		}
	}
	cli.AgentOSScriptRead = agentos.RecordScriptRead
	cli.AgentOSShellExit = func(code int) {
		agentos.EndWritesOnly()
		// The last word on the status: a script whose limit refused a step must
		// not end in success because a later command did.
		if status, stopped := agentos.ScriptLimitExit(os.Stderr); stopped {
			agentos.FinishScript(status)
			os.Exit(status)
		}
		agentos.FinishScript(code)
		agentos.ScriptReceipt(os.Stderr)
	}

	cli.Main()
}

func pageNameTaken(name string) bool {
	if _, err := os.Stat(name); err == nil {
		return true
	}
	return agentos.RegisteredCommandExists(name)
}
