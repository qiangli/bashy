// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

// The gateway cap, carried in the environment (S2 of 87d3f426).
//
// S1 (mcp_gateway_commands.go) runs a gateway call in a bashy subshell under
// a group cap: the gate's owner/group/world decision becomes an advice.Cap
// over the atlas effect vocabulary. The cap used to live only in the process
// context (advice.CapFrom), so a child process started with exec (coreutils
// tool/exec.go StartCommand, used by xargs, find -exec, timeout, nice, env,
// make ...) ran uncapped. This file is the small shared contract both sides
// use — the one type, the one parse, the one check:
//
//   - EnvGatewayCap carries the cap as its canonical comma-joined effect
//     list (advice.Cap.String), EnvGatewayCaller the original caller's
//     reference. The shell exports both to every child environment; commands
//     already pass their environment on, so children inherit the cap.
//   - Every bashy entry point reads them at process start
//     (CheckGatewayProcessStart), installs the cap, and checks its own
//     command's effects before running. A set but malformed value refuses
//     (126): never run unconfined.
//   - Narrow only: where several cap values are visible (repeated env
//     entries, a context cap over an env cap) the effective cap is their
//     intersection. Inside a capped shell the two variables are read-only
//     and exported (gatewayEnvGuard), so they cannot be unset or exported
//     differently.
//
// Gateway mode is `bashy mcp serve --outpost` only. With neither variable
// set, nothing in this file changes any behaviour: the person's own
// terminal and local MCP stdio are exactly as before.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

const (
	// EnvGatewayCap carries the gateway effect cap (an advice.Cap spelled
	// as its sorted comma-joined effect list) to every child process.
	EnvGatewayCap = "BASHY_GATEWAY_CAP"
	// EnvGatewayCaller carries the original gateway caller's reference
	// alongside the cap, so a refusal or audit row names who the call is
	// for. The shell cannot set or change it (gatewayEnvGuard).
	EnvGatewayCaller = "BASHY_GATEWAY_CALLER"
)

// GatewayCap is one environment-carried cap: the allowed effects plus the
// caller reference it rides with.
type GatewayCap struct {
	Cap    advice.Cap
	Caller string
}

// Env returns the environment assignments carrying g.
func (g GatewayCap) Env() []string {
	out := []string{EnvGatewayCap + "=" + g.Cap.String()}
	if g.Caller != "" {
		out = append(out, EnvGatewayCaller+"="+g.Caller)
	}
	return out
}

// GatewayCapFromEnv reads the cap in env (os.Environ shape; nil means the
// process environment). present is false when EnvGatewayCap is not set at
// all. A set but malformed value is an error, never "no cap". When the
// variable appears more than once — a crafted environment can do that —
// the result is the intersection of every occurrence, so a second, wider
// copy can never widen the first.
func GatewayCapFromEnv(env []string) (g GatewayCap, present bool, err error) {
	if env == nil {
		env = os.Environ()
	}
	var caps []advice.Cap
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case EnvGatewayCap:
			c, perr := advice.ParseCap(v)
			if perr != nil {
				return GatewayCap{}, true, fmt.Errorf("%s: %w", EnvGatewayCap, perr)
			}
			caps = append(caps, c)
		case EnvGatewayCaller:
			g.Caller = v
		}
	}
	if len(caps) == 0 {
		return GatewayCap{}, false, nil
	}
	g.Cap = caps[0]
	for _, c := range caps[1:] {
		g.Cap = g.Cap.Intersect(c)
	}
	return g, true, nil
}

type gatewayCallerKey struct{}

// WithGatewayCaller returns ctx naming ref as the gateway caller whose cap
// governs this run.
func WithGatewayCaller(ctx context.Context, ref string) context.Context {
	return context.WithValue(ctx, gatewayCallerKey{}, ref)
}

type gatewayOriginKey struct{}

// withGatewayOrigin marks ctx as running a gateway call. Only a cap set on
// such a ctx crosses execve (gatewayCapEnv); a local @guard or @effects cap
// stays in-process, where its vouches live.
func withGatewayOrigin(ctx context.Context) context.Context {
	return context.WithValue(ctx, gatewayOriginKey{}, true)
}

func gatewayOrigin(ctx context.Context) bool {
	v, _ := ctx.Value(gatewayOriginKey{}).(bool)
	return v
}

// GatewayCallerFrom returns the gateway caller reference on ctx, if any.
func GatewayCallerFrom(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(gatewayCallerKey{}).(string)
	return v, ok
}

// gatewayEnvGuard pins the two gateway variables in a runner's environment:
// always present with the values the process started under, exported (so
// every child inherits them) and read-only (so `unset`, assignment and
// `export` of a different value are refused by the interpreter itself).
type gatewayEnvGuard struct {
	expand.Environ
	values map[string]string
}

func (g gatewayEnvGuard) Get(name string) expand.Variable {
	if v, ok := g.values[name]; ok {
		return expand.Variable{Set: true, Exported: true, ReadOnly: true, Kind: expand.String, Str: v}
	}
	return g.Environ.Get(name)
}

func (g gatewayEnvGuard) Each(fn func(name string, vr expand.Variable) bool) {
	cont := true
	g.Environ.Each(func(name string, vr expand.Variable) bool {
		if _, pinned := g.values[name]; pinned {
			return true
		}
		cont = fn(name, vr)
		return cont
	})
	if !cont {
		return
	}
	for name, v := range g.values {
		if !fn(name, expand.Variable{Set: true, Exported: true, ReadOnly: true, Kind: expand.String, Str: v}) {
			return
		}
	}
}

// gatewayCapOption pins the environment-carried cap in a runner built by
// wireExec. env is the runner's environment (nil = the process one).
func gatewayCapOption(env []string) (interp.RunnerOption, *GatewayCap, error) {
	g, present, err := GatewayCapFromEnv(env)
	if err != nil {
		return nil, nil, err
	}
	if !present {
		return nil, nil, nil
	}
	values := map[string]string{EnvGatewayCap: g.Cap.String()}
	if g.Caller != "" {
		values[EnvGatewayCaller] = g.Caller
	}
	opt := func(r *interp.Runner) error {
		if r.Env != nil {
			r.Env = gatewayEnvGuard{Environ: r.Env, values: values}
		}
		return nil
	}
	return opt, &g, nil
}

// GatewayRefusal spells a cap refusal: the cause (what was tried, which
// effects it needs, what the cap allows, for whom) and the fix (the tool
// call that puts the operation through the gateway's own gate).
func GatewayRefusal(cmd string, effects, over []string, g GatewayCap) string {
	name := baseName(cmd)
	who := ""
	if g.Caller != "" {
		who = " for caller " + g.Caller
	}
	return fmt.Sprintf("bashy: %s: refused by the gateway cap%s (allowed: %s): %s needs %s, which this cap does not allow. "+
		"To run it, call run_tool with name %q and the same arguments from the gateway, where it goes through the gate and the owner can approve it, or ask the caller to widen the cap.\n",
		name, who, g.Cap.String(), name, strings.Join(over, ","), name)
}

func gatewayRefusalText(argv []string, effects, over []string, g GatewayCap) string {
	cmd := ""
	if len(argv) > 0 {
		cmd = argv[0]
	}
	text := GatewayRefusal(cmd, effects, over, g)
	if len(effects) > 0 {
		text = strings.Replace(text, "needs "+strings.Join(over, ","),
			"("+strings.Join(effects, ",")+") needs "+strings.Join(over, ","), 1)
	}
	if name := baseName(cmd); effects == nil && (name == "sh" || name == "bash") {
		text = strings.TrimSuffix(text, "\n") + " A system shell's script is allowed only when its text is certain to be harmless; `bashy -c` is checked while it runs and allows more.\n"
	}
	return text
}

// gatewayCapMiddleware is the shell-side half of the carriage: for every
// dispatched command it installs the effective cap — the context cap
// intersected with the environment cap, narrow only — on the handler
// context, then checks the command's effects, seeing through launcher
// commands (env, xargs, timeout, nice, find -exec/-delete, sh/bash/bashy
// -c ...) to the command that would actually run. It sits outside the
// audit handler so the ledger records the outcome of the governed argv,
// and it is inert when no cap is in force anywhere.
func gatewayCapMiddleware(envCap *GatewayCap) func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			g, capped := gatewayEffectiveCap(ctx, envCap)
			if !capped || len(args) == 0 {
				return next(ctx, args)
			}
			ctx = withGatewayOrigin(advice.WithCap(ctx, g.Cap))
			if g.Caller != "" {
				ctx = WithGatewayCaller(ctx, g.Caller)
			}
			var todayHandoff bool
			r := readerFor(ctx)
			r.todayHandoff = &todayHandoff
			effects := r.effects(args, 0, false)
			if over := g.Cap.Exceeded(effects); len(over) > 0 {
				if stderr := safeHandlerStderr(ctx); stderr != nil {
					fmt.Fprint(stderr, gatewayRefusalText(gatewayOffenderArgv(args, g.Cap), effects, over, g))
				}
				return interp.ExitStatus(capDeniedStatus)
			}
			if todayHandoff {
				todayArgs, _ := todayCallArgs(args)
				return runEmbeddedToday(ctx, todayArgs, g)
			}
			return next(ctx, args)
		}
	}
}

// gatewayAuditEffects is the classification the audit rung uses while an
// environment gateway cap is in force: the same launcher-transparent
// reading the gateway middleware enforces, so the ledger and the gate
// never disagree about what a dispatched argv would do (a nested
// `bashy -c 'echo …'` is its script, not an unknown command). ok is false
// when no gateway cap is set, leaving the audit's own atlas/vouch reading in
// charge.
func gatewayAuditEffects(ctx context.Context, args []string) (effects []string, ok bool) {
	if _, present, err := GatewayCapFromEnv(nil); err != nil || !present {
		return nil, false
	}
	return readerFor(ctx).effects(args, 0, false), true
}

func gatewayEffectiveCap(ctx context.Context, envCap *GatewayCap) (GatewayCap, bool) {
	var g GatewayCap
	capped := false
	if envCap != nil {
		g, capped = *envCap, true
	}
	// A local @guard/@effects cap is enforced (with its vouches) by the
	// shell's own cap handler; this gate takes a ctx cap only from a gateway
	// call, so it never refuses what an author's declaration vouched for.
	if ctxCap, ok := advice.CapFrom(ctx); ok && (capped || gatewayOrigin(ctx)) {
		if capped {
			g.Cap = g.Cap.Intersect(ctxCap)
		} else {
			g.Cap, capped = ctxCap, true
		}
	}
	if caller, ok := GatewayCallerFrom(ctx); ok && caller != "" {
		g.Caller = caller
	}
	return g, capped
}

// GatewayCommandEffects returns the atlas effects of the operation argv
// would actually perform. Launcher commands are transparent: the effects
// are the operand command's, recursively (env's own classification never
// governs its operand — `env rm X` is rm). A shell or bashy -c contributes
// the effects of every command in its script. Unclassified commands yield
// nil, which a cap reads as "unknown" and denies (fail closed).
func GatewayCommandEffects(argv []string) []string {
	return effectReader{}.effects(argv, 0, false)
}

const gatewayMaxUnwrap = 8

// effects reads argv. started says that a program of that name is started
// from PATH; otherwise the shell may serve the name itself.
func (r effectReader) effects(argv []string, depth int, started bool) []string {
	if len(argv) == 0 || depth > gatewayMaxUnwrap {
		return nil
	}
	name := normalizeCommandName(baseName(argv[0]))
	system := started || strings.ContainsAny(argv[0], `/\`) // the system's file, not a tool of ours
	started = started || !inProcess(name)
	if namedOnlyByPath(argv[0]) || started {
		if r.startsAnother(argv[0]) {
			return nil // a file called ls is not ls
		}
	}
	if strings.HasPrefix(name, "bashy") {
		name = "bashy" // the binary answers to build-suffixed names (bashy-s2, the sh shim's path)
	}
	// operand reads the command a launcher starts, or the launcher itself.
	operand := func(rest []string) []string {
		if rest == nil {
			if r.appended {
				return nil
			}
			return declaredEffects(argv[0])
		}
		return r.effects(rest, depth+1, true)
	}
	switch name {
	case "env":
		return r.envEffects(argv, depth)
	case "xargs":
		rest, ok := xargsOperand(argv[1:])
		if !ok || rest == nil && r.appended {
			return nil
		}
		if rest == nil {
			return declaredEffects("echo")
		}
		r.appended = true
		if text, replaces := xargsReplaces(argv[1 : len(argv)-len(rest)]); replaces && (text == "" || strings.Contains(rest[0], text) ||
			argumentsDecide(normalizeCommandName(baseName(rest[0]))) || strings.HasPrefix(baseName(rest[0]), "bashy")) {
			return nil // the input can become the command, or part of a script
		}
		return r.effects(rest, depth+1, true)
	case "timeout":
		return operand(timeoutOperand(argv[1:]))
	case "nice":
		return operand(niceOperand(argv[1:]))
	case "nohup":
		if len(argv) > 1 {
			return operand(argv[1:])
		}
		return operand(nil)
	case "stdbuf":
		return operand(stdbufOperand(argv[1:]))
	case "find":
		if r.appended {
			return nil
		}
		return r.findEffects(argv[1:], depth)
	case "awk":
		if r.limit && !system && !started && !r.appended {
			if eff := awkEffects(argv[1:]); eff != nil {
				return eff
			}
		}
		return declaredEffects(argv[0])
	case "sed":
		if r.limit && !system && !started && !r.appended {
			if eff := sedEffects(argv[1:]); eff != nil {
				return eff
			}
		}
	case "bc":
		if r.limit && !system && !started {
			return []string{atlas.EffRead} // our own bc starts and writes nothing
		}
		return declaredEffects(argv[0])
	case "bashy":
		return r.bashyEffects(argv, depth)
	case "sh", "bash":
		if script, ok := dashCScript(argv[1:]); ok {
			if r.tainted || r.changed(shellNames) {
				return nil
			}
			return r.foreignScript(script, depth+1)
		}
		return declaredEffects(argv[0])
	}
	if r.appended && argumentsDecide(name) {
		return nil
	}
	switch name {
	case "exec", "command", "builtin":
		rest := builtinOperand(name, argv[1:])
		if rest == nil {
			return []string{atlas.EffPure}
		}
		return r.effects(rest, depth+1, started)
	case "eval":
		if started && r.env != nil {
			return r.foreignScript(strings.Join(argv[1:], " "), depth+1)
		}
		return GatewayScriptEffects(strings.Join(argv[1:], " "))
	case "source", ".":
		return []string{atlas.EffRead}
	}
	// The ~~~skill fence discovers its skills with `skills run skill --list`
	// (polyglot_rows.go): a listing, not a run, so it only reads.
	if (name == "skills" || name == "skill") && slices.Contains(argv, "--list") && !slices.Contains(argv, "--") {
		return []string{atlas.EffRead}
	}
	if eff := recordRunnerEffects(name, argv[1:]); eff != nil {
		return eff
	}
	if e, ok := gatewayEntry(name); ok {
		// atlas.ArgvEffects reads argv by its verb name; argv[0] here may be a
		// path or a build-suffixed name.
		eff := atlas.ArgvEffects(append([]string{name}, argv[1:]...), e.Effects)
		if system && onlyReads(eff) && !systemReads(argv) {
			return nil
		}
		return eff
	}
	if eff := declaredEffects(argv[0]); eff != nil {
		if system && onlyReads(eff) {
			return nil
		}
		return eff
	}
	// Shell builtins carry no governed effect of their own; the commands
	// they run (a sourced file's, an eval's) are governed where they
	// dispatch. Tampering with the cap variables is refused by the
	// read-only environment, not by classification.
	if shellBuiltin(name) {
		return []string{atlas.EffPure}
	}
	if r.limit && r.hostReads(name) {
		return []string{atlas.EffRead}
	}
	return nil
}

// recordRunnerEffects classifies the argv a vendor record (tool:) runs as,
// `tool cmd run --record-digest D [flags] NAME -- TEXT`, by the record's own
// effects, as `bashy NAME` is. The digest must be the record's; nil otherwise,
// and the call keeps the tool verb's effects.
func recordRunnerEffects(name string, args []string) []string {
	if name != "tool" || len(args) < 5 || !slices.Equal(args[:3], []string{"cmd", "run", "--record-digest"}) {
		return nil
	}
	digest, args := args[3], args[4:]
	for len(args) > 0 && slices.Contains([]string{"--yes", "--json", "--dry-run"}, args[0]) {
		args = args[1:]
	}
	if len(args) < 2 || args[1] != "--" {
		return nil
	}
	rec, ok := registeredLookup(args[0])
	if !ok || rec.Tool == "" || rec.Digest() != digest {
		return nil
	}
	return declaredEffects(rec.Name)
}

// builtinOperand returns the command a shell builtin launcher would run:
// exec's operand (after -a/-c/-l), command's (after -p; nil for -v/-V,
// which only print), builtin's first word onward.
func builtinOperand(name string, args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		switch name {
		case "exec":
			switch {
			case a == "-a":
				i += 2
			case a == "-c" || a == "-l" || a == "--" || strings.HasPrefix(a, "-"):
				i++
			default:
				return args[i:]
			}
		case "command":
			switch {
			case a == "-v" || a == "-V":
				return nil
			case strings.HasPrefix(a, "-"):
				i++
			default:
				return args[i:]
			}
		default: // builtin
			return args[i:]
		}
	}
	return nil
}

func shellBuiltin(name string) bool {
	switch name {
	case "alias", "bg", "break", "cd", "compgen", "complete", "compopt", "continue",
		"declare", "dirs", "disown", "enable", "exit", "export", "fc", "fg", "getopts",
		"hash", "help", "history", "jobs", "let", "local", "logout", "mapfile", "popd",
		"pushd", "read", "readarray", "readonly", "return", "set", "shift", "shopt",
		"suspend", "times", "trap", "type", "typeset", "ulimit", "umask", "unalias",
		"unset", "wait":
		return true
	}
	return false
}

// gatewayOffenderArgv unwraps launcher argv to the command that would
// actually run, for refusal messages: `xargs rm X` refuses as rm, and a
// shell -c refuses as the first command inside its script that cap denies.
func gatewayOffenderArgv(argv []string, cap advice.Cap) []string {
	for depth := 0; depth < gatewayMaxUnwrap && len(argv) > 0; depth++ {
		name := normalizeCommandName(baseName(argv[0]))
		if strings.HasPrefix(name, "bashy") {
			name = "bashy"
		}
		var rest []string
		switch name {
		case "env":
			rest, _ = envOperand(argv[1:])
		case "xargs":
			rest, _ = xargsOperand(argv[1:])
		case "timeout":
			rest = timeoutOperand(argv[1:])
		case "nice":
			rest = niceOperand(argv[1:])
		case "stdbuf":
			rest = stdbufOperand(argv[1:])
		case "nohup":
			if len(argv) > 1 {
				rest = argv[1:]
			}
		case "exec", "command", "builtin":
			rest = builtinOperand(name, argv[1:])
		case "find":
			rest = findExecTemplate(argv[1:])
		case "sh", "bash", "bashy":
			if script, ok := dashCScript(argv[1:]); ok {
				if inner, _, _, denied := GatewayScriptOffender(script, cap); denied && len(inner) > 0 {
					return inner
				}
				return argv
			}
			if name == "bashy" && len(argv) > 1 && !strings.HasPrefix(argv[1], "-") {
				rest = argv[1:]
			}
		}
		if rest == nil {
			return argv
		}
		argv = rest
	}
	return argv
}

// findExecTemplate returns a find -exec/-ok template's argv, if any.
func findExecTemplate(args []string) []string {
	for i, a := range args {
		if a == "-exec" || a == "-execdir" || a == "-ok" || a == "-okdir" {
			var tmpl []string
			for _, t := range args[i+1:] {
				if t == ";" || t == "+" {
					break
				}
				tmpl = append(tmpl, t)
			}
			return tmpl
		}
	}
	return nil
}

// envOperand returns env's command argv: assignments and options skipped.
// nil means env runs no command (it prints or modifies the environment); ok is
// false when it cannot tell.
func envOperand(args []string) (rest []string, ok bool) {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			i++
			if i >= len(args) {
				return nil, true
			}
			return args[i:], true
		case a == "-i" || a == "--ignore-environment" || a == "-" || a == "-0" || a == "--null":
			i++
		case a == "-u" || a == "--unset" || a == "-C" || a == "--chdir" || a == "--argv0" || a == "-a":
			i += 2
		case strings.HasPrefix(a, "--unset=") || strings.HasPrefix(a, "--chdir=") || strings.HasPrefix(a, "--argv0="):
			i++
		case strings.HasPrefix(a, "-") && a != "-":
			return nil, false // an option shape envOperand does not model
		case strings.Contains(a, "=") && !strings.HasPrefix(a, "="):
			i++
		default:
			return args[i:], true
		}
	}
	return nil, true
}

// xargsOperand returns the command xargs would run (its first non-option word
// onward), or nil for xargs's default command, echo. ok is false for an option
// that GNU, BSD and bashy's own xargs do not all read the same way: the next
// word is then its value for one of them and the command for another.
func xargsOperand(args []string) (rest []string, ok bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if i+1 >= len(args) {
				return nil, true
			}
			return args[i+1:], true
		case !strings.HasPrefix(a, "-") || a == "-":
			return args[i:], true
		case strings.HasPrefix(a, "--"):
			name, _, attached := strings.Cut(a, "=")
			switch name {
			case "--null", "--no-run-if-empty", "--verbose", "--exit", "--interactive":
			case "--arg-file", "--delimiter", "--max-args", "--max-chars", "--max-procs":
				if !attached {
					i++
				}
			case "--max-lines", "--eof":
				if !attached {
					return nil, false
				}
			default:
				return nil, false
			}
		default:
			for j := 1; j < len(a); j++ {
				if strings.IndexByte("0rtpx", a[j]) >= 0 {
					continue
				}
				if strings.IndexByte("adEILnPs", a[j]) < 0 {
					return nil, false
				}
				if j == len(a)-1 {
					i++ // its value is the next word
				}
				break
			}
		}
	}
	return nil, true
}

// xargsReplaces returns the text that -I makes xargs replace with its input,
// anywhere in the command.
func xargsReplaces(options []string) (text string, replaces bool) {
	for i, a := range options {
		if len(a) < 2 || a[0] != '-' || a[1] == '-' {
			continue
		}
		if j := strings.IndexByte(a, 'I'); j > 0 {
			if text, replaces = a[j+1:], true; text == "" && i+1 < len(options) {
				text = options[i+1]
			}
		}
	}
	return text, replaces
}

// timeoutOperand skips timeout's options and its one duration operand.
func timeoutOperand(args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			i++
			if i >= len(args) {
				return nil
			}
			return timeoutCommand(args[i:])
		case a == "-k" || a == "--kill-after" || a == "-s" || a == "--signal":
			i += 2
		case strings.HasPrefix(a, "--kill-after=") || strings.HasPrefix(a, "--signal="):
			i++
		case strings.HasPrefix(a, "-") && a != "-":
			i++
		default:
			return timeoutCommand(args[i:])
		}
	}
	return nil
}

// timeoutCommand drops the duration word; nil when no command remains.
func timeoutCommand(args []string) []string {
	if len(args) < 2 {
		return nil
	}
	return args[1:]
}

func niceOperand(args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			i++
			if i >= len(args) {
				return nil
			}
			return args[i:]
		case a == "-n" || a == "--adjustment":
			i += 2
		case strings.HasPrefix(a, "--adjustment="):
			i++
		case strings.HasPrefix(a, "-") && a != "-":
			i++ // -5, +5 and friends: the increment itself
		default:
			return args[i:]
		}
	}
	return nil
}

func stdbufOperand(args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			i++
			if i >= len(args) {
				return nil
			}
			return args[i:]
		case a == "-i" || a == "--input" || a == "-o" || a == "--output" || a == "-e" || a == "--error":
			i += 2
		case strings.HasPrefix(a, "--input=") || strings.HasPrefix(a, "--output=") || strings.HasPrefix(a, "--error="):
			i++
		case strings.HasPrefix(a, "-") && a != "-":
			i++
		default:
			return args[i:]
		}
	}
	return nil
}

// findEffects classifies a find invocation: the union of every action it
// names. -delete destroys, -exec/-ok (and their -dir forms) run their template
// command, -fprint and friends write; without one, find's own classification.
func (r effectReader) findEffects(args []string, depth int) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		var eff []string
		switch a := args[i]; a {
		case "-delete":
			eff = []string{atlas.EffDestroy}
		case "-fprint", "-fprint0", "-fprintf", "-fls":
			eff = []string{atlas.EffWrite}
		case "-exec", "-execdir", "-ok", "-okdir":
			var tmpl []string
			named := false // a file name becomes an argument, and may look like an option
			for i++; i < len(args) && args[i] != ";" && !(args[i] == "+" && args[i-1] == "{}"); i++ {
				if strings.Contains(args[i], "{}") && args[i] != "{}" && dashCWord(tmpl) {
					return nil // a file name becomes part of a script
				}
				named = named || strings.Contains(args[i], "{}")
				tmpl = append(tmpl, strings.ReplaceAll(args[i], "{}", "PATH"))
			}
			if named && (a == "-execdir" || a == "-okdir") && len(tmpl) > 0 && argumentsDecide(normalizeCommandName(baseName(tmpl[0]))) {
				return nil
			}
			if eff = r.effects(tmpl, depth+1, true); eff == nil {
				return nil
			}
		default:
			continue
		}
		for _, e := range eff {
			if !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
	}
	if out == nil {
		if r.limit {
			return []string{atlas.EffRead} // it starts nothing and only looks
		}
		return declaredEffects("find")
	}
	return out
}

// dashCWord reports whether the next word after argv is a shell's -c script.
func dashCWord(argv []string) bool {
	if len(argv) < 2 {
		return false
	}
	_, isScript := dashCScript([]string{argv[len(argv)-1], "x"})
	return isScript
}

// dashCScript returns the command string of a `-c` invocation among args
// (also spelled inside a combined flag word such as -ec or -lc).
func dashCScript(args []string) (string, bool) {
	for i, a := range args {
		if a == "--" {
			return "", false
		}
		if a == "-c" || (len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsRune(a[1:], 'c')) {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", false
		}
		if !strings.HasPrefix(a, "-") {
			return "", false // first operand: a script file, not -c
		}
	}
	return "", false
}

// GatewayScriptEffects returns the union of the effects of every simple
// command in a shell script (command substitutions included; a function
// body counts whether or not the script calls it — under a cap, fail
// closed). An unparseable script defers to the shell's own syntax error
// and classifies as pure here.
func GatewayScriptEffects(script string) []string {
	f, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return []string{atlas.EffPure}
	}
	seen := map[string]bool{}
	var out []string
	unknown := false
	add := func(effects []string) {
		if effects == nil {
			unknown = true // an unclassified command: the union fails closed below
			return
		}
		for _, e := range effects {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		call, ok := n.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		argv := make([]string, 0, len(call.Args))
		for _, w := range call.Args {
			argv = append(argv, wordLiteral(w))
		}
		if argv[0] == "" {
			add(nil)
			return true
		}
		add(GatewayCommandEffects(argv))
		return true
	})
	if unknown {
		return nil // Cap.Exceeded reads a missing classification as unknown and denies
	}
	if len(out) == 0 {
		return []string{atlas.EffPure}
	}
	return out
}

// GatewayScriptOffender returns the first simple command in script whose
// effects exceed cap, with its effects and the exceeded atoms. denied is
// false when every command in the script fits the cap.
func GatewayScriptOffender(script string, cap advice.Cap) (argv []string, effects, over []string, denied bool) {
	f, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return nil, nil, nil, false
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		if denied {
			return true
		}
		call, ok := n.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		candidate := make([]string, 0, len(call.Args))
		for _, w := range call.Args {
			candidate = append(candidate, wordLiteral(w))
		}
		if candidate[0] == "" {
			argv, effects, over, denied = candidate, nil, cap.Exceeded(nil), true
			return true
		}
		eff := GatewayCommandEffects(candidate)
		if o := cap.Exceeded(eff); len(o) > 0 {
			argv, effects, over, denied = gatewayOffenderArgv(candidate, cap), eff, o, true
		}
		return true
	})
	return argv, effects, over, denied
}

func wordLiteral(w *syntax.Word) string {
	if w == nil || len(w.Parts) != 1 {
		return ""
	}
	if lit, ok := w.Parts[0].(*syntax.Lit); ok {
		return lit.Value
	}
	return ""
}

// CheckGatewayProcessStart is the process-start check every bashy entry
// point runs (cmd/bashy main: bashy itself, a bashy verb, bashy -c, the
// sh/bash names, and every userland name the multicall image answers to).
// It reports (126, true) when this invocation must refuse under the
// environment cap — a malformed cap, or a command whose effects exceed it
// — and (0, false) when the invocation may proceed (deeper enforcement in
// the shell governs what it runs next). Internal helper invocations (the
// job-carrier and owned-exec re-execs) arrive with their real argv already
// adopted and classify like any other command.
func CheckGatewayProcessStart(argv0 string, args []string, stderr io.Writer) (int, bool) {
	g, present, err := GatewayCapFromEnv(nil)
	if !present {
		return 0, false
	}
	if err != nil {
		fmt.Fprintf(stderr, "bashy: %v; refusing to run. Fix %s (unset it to run without a gateway cap, or set it to a comma-separated effect list such as \"read,net\"), then retry.\n", err, EnvGatewayCap)
		return capDeniedStatus, true
	}
	name := gatewayInvocationName(argv0)
	if strings.HasPrefix(name, "bashy") {
		name = "bashy"
	}
	var argv []string
	switch {
	case name == "sh" || name == "bash":
		return checkShellStart(g, args, stderr)
	case name == "coreutils":
		if len(args) == 0 {
			return 0, false
		}
		argv = args
	case name != "bashy" && tool.Lookup(name) != nil:
		argv = append([]string{name}, args...)
	default: // bashy itself
		if len(args) == 0 {
			return 0, false // an interactive or stdin shell: wireExec governs
		}
		if script, ok := dashCScript(args); ok {
			return checkScriptStart(g, script, stderr)
		}
		if args[0] == "today" || TodayAlias(args[0]) {
			return runGatewayTodayProcessStart(g, args[1:], stderr)
		}
		if isTodayCall(append([]string{"bashy"}, args...)) {
			if msg := refuseGatewayTodayArgs(args[2:]); msg != "" {
				fmt.Fprint(stderr, msg)
				return capDeniedStatus, true
			}
			if filepath.Base(filepath.Clean(pathconv.ToOS("", args[1]))) == "today.bsh" {
				return runGatewayTodayProcessStart(g, args[2:], stderr)
			}
		}
		// A verb or tool name classifies directly; anything else with an
		// operand is a script file to check. A name the atlas knows is
		// never a file here (bashy would run the verb, not open it).
		if _, known := gatewayEntry(args[0]); !known && tool.Lookup(args[0]) == nil {
			if file := shellOperand(args); file != "" {
				if _, err := os.Stat(file); err == nil {
					return checkFileStart(g, file, stderr)
				}
			}
		}
		argv = append([]string{"bashy"}, args...)
	}
	if len(args) > 0 && (args[0] == "todo" || args[0] == "sprint") {
		if err := recordGatewayVerbStart(); err != nil {
			fmt.Fprintln(stderr, "gateway record:", err)
			return capDeniedStatus, true
		}
	}
	return checkArgvStart(g, argv, stderr)
}

func runGatewayTodayProcessStart(g GatewayCap, todayArgs []string, stderr io.Writer) (int, bool) {
	if over := g.Cap.Exceeded([]string{atlas.EffPure}); len(over) > 0 {
		fmt.Fprint(stderr, gatewayRefusalText([]string{"today"}, []string{atlas.EffPure}, over, g))
		return capDeniedStatus, true
	}
	err := runEmbeddedTodayIO(context.Background(), todayArgs, g, false, stderr)
	if err == nil {
		return 0, true
	}
	var status interp.ExitStatus
	if errors.As(err, &status) {
		return int(status), true
	}
	fmt.Fprintf(stderr, "bashy: today: %v\n", err)
	return capDeniedStatus, true
}

func checkArgvStart(g GatewayCap, argv []string, stderr io.Writer) (int, bool) {
	effects := GatewayCommandEffects(argv)
	if over := g.Cap.Exceeded(effects); len(over) > 0 {
		fmt.Fprint(stderr, gatewayRefusalText(gatewayOffenderArgv(argv, g.Cap), effects, over, g))
		return capDeniedStatus, true
	}
	return 0, false
}

// refuseUnderCap ends a child that runs one tool before the shell and its
// checks exist, when the environment cap does not allow that tool.
func refuseUnderCap(argv []string) {
	g, present, err := GatewayCapFromEnv(nil)
	if !present {
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy: %v; refusing to run. Fix %s, then retry.\n", err, EnvGatewayCap)
		os.Exit(capDeniedStatus)
	}
	if code, refused := checkArgvStart(g, argv, os.Stderr); refused {
		os.Exit(code)
	}
}

func gatewayInvocationName(argv0 string) string {
	name := filepath.Base(argv0)
	name = strings.TrimPrefix(name, "-")
	if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
		name = name[:len(name)-4]
	}
	return name
}

// checkScriptStart refuses a -c script naming its first offending command.
func checkScriptStart(g GatewayCap, script string, stderr io.Writer) (int, bool) {
	if argv, effects, over, denied := GatewayScriptOffender(script, g.Cap); denied {
		fmt.Fprint(stderr, gatewayRefusalText(argv, effects, over, g))
		return capDeniedStatus, true
	}
	return 0, false
}

// checkFileStart refuses a script file naming its first offending command;
// an unreadable file keeps the shell's own error and is not handled here.
//
// A Bash# file (.bsh, or text fences) is not pre-scanned: its fences are not
// shell commands, so a POSIX scan misreads them ("~~~skill needs unknown")
// and refused every registered Bash# command, today included. Its commands
// are still checked one by one as the shell dispatches them, under the same
// environment cap (wireExec's gateway rung).
func checkFileStart(g GatewayCap, file string, stderr io.Writer) (int, bool) {
	if b, err := os.ReadFile(file); err == nil && len(b) <= 4<<20 {
		if strings.HasSuffix(file, ".bsh") || strings.HasPrefix(string(b), "~~~") || strings.Contains(string(b), "\n~~~") {
			return 0, false
		}
		return checkScriptStart(g, string(b), stderr)
	}
	return 0, false
}

// shellOperand returns the first non-option operand of a shell invocation
// (its script file), skipping option words and the values of options that
// take one (-o, -O, +o, +O).
func shellOperand(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		case a == "-o" || a == "-O" || a == "+o" || a == "+O":
			i++
		case strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+"):
			continue
		default:
			return a
		}
	}
	return ""
}

// checkShellStart governs a sh/bash invocation: its -c script or script
// file is checked now; a bare (interactive/stdin) shell has nothing to
// check yet and its commands stay governed by the parent's classification
// of this invocation plus the child's own per-command checks where wired.
func checkShellStart(g GatewayCap, args []string, stderr io.Writer) (int, bool) {
	if script, ok := dashCScript(args); ok {
		// This shell does not check what it opens, so its redirections count here.
		if over := scriptWrites(script, g.Cap); len(over) > 0 {
			fmt.Fprint(stderr, gatewayRefusalText([]string{"sh"}, over, over, g))
			return capDeniedStatus, true
		}
		return checkScriptStart(g, script, stderr)
	}
	for _, a := range args {
		if a == "--" {
			continue
		}
		if strings.HasPrefix(a, "-") {
			if strings.Contains(a, "s") {
				return 0, false // -s: commands arrive on stdin, unchecked here
			}
			continue
		}
		return checkFileStart(g, a, stderr)
	}
	return 0, false
}
