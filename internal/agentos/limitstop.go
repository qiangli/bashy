// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"sync/atomic"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bashy/internal/agentos/session"
	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/policy/advice"
	"golang.org/x/term"
)

// A limit (@guard, @effects) that refuses a step leaves the rest of the script
// running, as any failed command does. Without more, a later command, a
// pipeline or `|| true` hides the refusal and the script ends in success, which
// the next agent reads as done. So a refusal is remembered: the limited
// function, the saved skill or dag body, and the script itself end with
// capDeniedStatus. A refusal by a gateway cap has its own report and is not
// counted here.

// limitStops counts the refusals in one scope and every scope around it.
type limitStops struct {
	n      atomic.Int64
	parent *limitStops
}

type limitStopsKey struct{}

// scriptLimitStops counts the refusals in this process.
var scriptLimitStops limitStops

// withLimitStops opens a scope: a limited call, or the body of a skill.
func withLimitStops(ctx context.Context) (context.Context, *limitStops) {
	parent, _ := ctx.Value(limitStopsKey{}).(*limitStops)
	if parent == nil {
		parent = &scriptLimitStops
	}
	s := &limitStops{parent: parent}
	return context.WithValue(ctx, limitStopsKey{}, s), s
}

// withLimitRoot opens the scope of a whole script that shares this process with
// others: a skill, a dag body, a command of a warm session. What it refuses is
// its own and reaches no other script.
func withLimitRoot(ctx context.Context) (context.Context, *limitStops) {
	s := &limitStops{}
	return context.WithValue(ctx, limitStopsKey{}, s), s
}

// callStatus is the status of a limited function: code, or capDeniedStatus when
// a success would hide a refusal. A failure of its own keeps its status.
func (s *limitStops) callStatus(code int) int {
	if code == 0 && s.n.Load() > 0 {
		return capDeniedStatus
	}
	return code
}

// scriptStatus is the status of a whole script: capDeniedStatus whenever
// something in it was refused, so that 126 always means not complete.
func (s *limitStops) scriptStatus(code int) int {
	if s.n.Load() > 0 {
		return capDeniedStatus
	}
	return code
}

// limitStopped reports whether the script that ctx belongs to was refused
// something. The outermost scope counts for all scopes inside it.
func limitStopped(ctx context.Context) bool {
	s, _ := ctx.Value(limitStopsKey{}).(*limitStops)
	if s == nil {
		s = &scriptLimitStops
	}
	for s.parent != nil {
		s = s.parent
	}
	return s.n.Load() > 0 && !(s == &scriptLimitStops && atPrompt())
}

// atPrompt reports whether this shell takes its commands one by one at a prompt:
// no -c, no script file, and a terminal or -i. What was refused at one prompt
// says nothing about the next.
func atPrompt() bool {
	return flag.Parsed() && !flagGiven("c") && (flag.NArg() == 0 || flagOn("s")) &&
		(flagOn("i") || term.IsTerminal(int(os.Stdin.Fd())))
}

// limitExecHandler does not let a stopped script replace itself by another
// program: `exec PROGRAM` would end with that program's status and nothing
// could report the refusal any more. An exec in a subshell, a pipeline or a
// background job replaces only that part, so it runs.
func limitExecHandler() func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			if len(args) > 0 && limitStopped(ctx) && interp.HandlerCtx(ctx).ExecReplace {
				fmt.Fprintf(interp.HandlerCtx(ctx).Stderr, "bashy: exec %s: not run: a limit refused an earlier step of this script\n", args[0])
				return interp.ExitStatus(capDeniedStatus)
			}
			return next(ctx, args)
		}
	}
}

// noteLimitOver records a refused step that needed effects, if the script's own
// limit does not allow them. A gateway cap may have refused it instead: under
// one the author's word is not taken for unknown code (callVouch), but where it
// allows the step, the limit is not what stopped it.
func noteLimitOver(ctx context.Context, effects []string) {
	if effects == nil {
		effects, _ = advice.VouchFrom(ctx)
	}
	if limit, ok := advice.CapFrom(ctx); ok && len(limit.Exceeded(effects)) > 0 {
		noteLimitStop(ctx)
	}
}

// noteLimitStop records that the script's own limit refused a step.
func noteLimitStop(ctx context.Context) {
	if _, limited := advice.CapFrom(ctx); !limited || gatewayOrigin(ctx) {
		return
	}
	countLimitStop(ctx)
}

// watchLimit wraps dag's handler, which refuses commands on its own and by
// their names. A call whose arguments show that it fits the script's limit goes
// past it, as in a script file. Each refusal is recorded: the command never
// reached what comes after the handler.
func watchLimit(limit func(interp.ExecHandlerFunc) interp.ExecHandlerFunc) func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			if !gatewayOrigin(ctx) && argumentsFit(ctx, args) != nil {
				return next(ctx, args)
			}
			passed := false
			err := limit(func(ctx context.Context, args []string) error {
				passed = true
				return next(ctx, args)
			})(ctx, args)
			if err != nil && !passed {
				noteLimitStop(ctx)
			}
			return err
		}
	}
}

// ScriptLimitExit is the status a finished shell must exit with instead of its
// own because a limit refused part of it, and whether there is one. It says so
// on w. A person at a prompt keeps the shell's own status.
func ScriptLimitExit(w io.Writer) (int, bool) {
	n := scriptLimitStops.n.Load()
	if atPrompt() {
		return 0, false
	}
	if n == 0 && scriptChecks.undecided() {
		fmt.Fprintf(w, "\nbashy: NOT COMPLETE: a background job with a check still runs, so the check may not have been made; wait for the job in the script; exit %d\n", weavecli.ExitPrecondFail)
		return weavecli.ExitPrecondFail, true
	}
	if n == 0 {
		return 0, false
	}
	// The enclosing script reports the refusal even if child stderr was redirected.
	if !reportsToParent() {
		reportLimitStops(w, n)
	}
	tellRefused()
	return capDeniedStatus, true
}

// reportLimitStops begins a new line, since the script may have left one open.
func reportLimitStops(w io.Writer, n int64) {
	then := ""
	if len(runClaims) > 0 {
		then = ". Report this; do not run the refused steps without the limit"
	}
	fmt.Fprintf(w, "\nbashy: NOT COMPLETE: a limit in this script refused %d step(s); exit %d%s\n", n, capDeniedStatus, then)
}

// A warm session runs many scripts in one process, each with its own count.
func init() {
	session.Scope = func(ctx context.Context) (context.Context, func(int, io.Writer) int) {
		ctx, stops := withLimitRoot(ctx)
		return ctx, func(code int, stderr io.Writer) int {
			if n := stops.n.Load(); n > 0 {
				reportLimitStops(stderr, n)
			}
			return stops.scriptStatus(code)
		}
	}
}

func flagGiven(name string) bool {
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	return given
}

func flagOn(name string) bool {
	f := flag.Lookup(name)
	return f != nil && f.Value.String() == "true"
}
