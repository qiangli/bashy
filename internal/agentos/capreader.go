// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// effectReader reads what an argv would do at one place in a script. The
// atlas knows commands by name; the reader knows which file a name starts
// there and what a child would no longer be held to. The zero value reads for
// this process: its own PATH and environment, which it was given and trusts.
type effectReader struct {
	dir          string
	env          func() []string // what a child gets; nil: this process's own
	uncapped     bool            // the child would not carry the gateway cap, or not as bashy
	limit        bool            // judged for a limit in the script, not for the gateway: calls that only read count as that
	appended     bool            // more arguments follow that cannot be seen (xargs)
	noPath       bool            // an env call takes PATH away: the system decides where to look
	tainted      bool            // an env call sets what a shell reads before its script
	shell        expand.Environ  // the script's variables, exported or not
	todayHandoff *bool           // when non-nil, set true when argv selects the embedded today runner
}

func readerFor(ctx context.Context) (r effectReader) {
	defer func() {
		if recover() != nil { // no handler context: not inside a shell
			r = effectReader{}
		}
	}()
	hc := interp.HandlerCtx(ctx)
	return effectReader{dir: hc.Dir, shell: hc.Env, env: sync.OnceValue(hc.ChildEnv), uncapped: hc.ExecClearEnv || namedOther(hc.ExecAs)}
}

// namedOther reports whether `exec -a` gives a bashy another name, under which
// it is a plain shell. The shell also sets it to the name typed, for a program
// whose path it remembers.
func namedOther(as string) bool {
	return as != "" && !strings.HasPrefix(baseName(as), "bashy")
}

// loaderNames change what any program does before its own code runs, and
// shellNames what a shell does before its script.
var (
	loaderNames = []string{"LD_*", "DYLD_*", "GCONV_PATH", "LOCPATH", "Malloc*"}
	shellNames  = []string{"BASH_*", "BASHPP_*", "ENV", "HIST*", "OTEL_*", "PROMPT_COMMAND", "POSIXLY_CORRECT", "SHELLOPTS", "BASHOPTS", "PS4", "HOME", EnvGatewayCap, "BASHY_*", "XDG_*", "VSC_PROFILE"}
)

// harmlessNames are the names a script may set for a child shell anyway: they
// name no file and switch off no check.
var harmlessNames = []string{"BASHY_HINTS", "BASHY_AGENT", "BASHY_AGENTIC", "BASHY_SPRINT", "HISTCONTROL", "HISTSIZE"}

func nameIn(name string, list []string) bool {
	return !slices.Contains(harmlessNames, name) && slices.ContainsFunc(list, func(p string) bool {
		prefix, wild := strings.CutSuffix(p, "*")
		return name == p || wild && strings.HasPrefix(name, prefix)
	})
}

// governsStart reports whether a variable decides what a started program is
// or does first, so a script that sets it is not judged by names any more.
func governsStart(name string) bool {
	return strings.EqualFold(name, "PATH") || nameIn(name, loaderNames) || nameIn(name, shellNames)
}

// governsStart is the same for this reader: a limit also takes shasum for a
// reader, and that is a perl script.
func (r effectReader) governsStart(name string) bool {
	return governsStart(name) || r.limit && strings.HasPrefix(name, "PERL")
}

// changed reports whether the script gave its children another value for one
// of names than this process was started with.
func (r effectReader) changed(names []string) bool {
	return r.changedExcept(names, false)
}

func (r effectReader) changedExcept(names []string, today bool) bool {
	if r.env == nil {
		return false
	}
	return slices.ContainsFunc(r.env(), func(kv string) bool {
		k, v, _ := strings.Cut(kv, "=")
		if !nameIn(k, names) {
			return false
		}
		if k == "BASHY_TODAY_TEMPLATE_DIR" && today {
			return false
		}
		if k == "BASHY_SELF" && os.Getenv(k) == "" && ownBinary(r.dir, v) {
			return false
		}
		if k == "HOME" || k == "BASHY_SELF" || k == "BASHY_EXE" || k == "BASHY_HOME" {
			return pathconv.ToOS("", v) != pathconv.ToOS("", os.Getenv(k))
		}
		if k == EnvGatewayCap {
			return false // read-only in a capped shell (gatewayEnvGuard)
		}
		return v != os.Getenv(k)
	})
}

const shippedTodayRoot = "bundled/today"

// isTodayCall reports whether argv names the first page (`today.bsh` or
// `runner/engine.bsh` via `bashy --bashsharp` / `--bashpp`). Under a gateway
// cap the path only selects the embedded copy; its on-disk content is never
// opened, compared, or executed.
func isTodayCall(argv []string) bool {
	if len(argv) < 3 || (argv[1] != "--bashsharp" && argv[1] != "--bashpp") || strings.HasPrefix(argv[2], "-") {
		return false
	}
	clean := filepath.Clean(pathconv.ToOS("", argv[2]))
	base := filepath.Base(clean)
	return base == "today.bsh" || (base == "engine.bsh" && filepath.Base(filepath.Dir(clean)) == "runner")
}

// stageTodayTree writes the entire embedded bundled/today tree (restoring
// `.embed` filenames to their runtime names) into a fresh private per-call
// directory (`0700` dirs, `0400` files).
func stageTodayTree() (dir, engine string, cleanup func(), err error) {
	dir, err = os.MkdirTemp("", "bashy-today-*")
	if err != nil {
		return "", "", nil, err
	}
	if runtime.GOOS != "windows" {
		if err = os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return "", "", nil, err
		}
	}
	err = fs.WalkDir(adapterembed.FS, shippedTodayRoot, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		rel := strings.TrimPrefix(p, shippedTodayRoot+"/")
		rel = strings.TrimSuffix(rel, ".embed")
		data, rerr := fs.ReadFile(adapterembed.FS, p)
		if rerr != nil {
			return rerr
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if merr := os.MkdirAll(filepath.Dir(dst), 0o700); merr != nil {
			return merr
		}
		return os.WriteFile(dst, data, 0o400)
	})
	if err != nil {
		_ = removeStagedTree(dir)
		return "", "", nil, err
	}
	return dir, filepath.Join(dir, "runner", "engine.bsh"), func() { _ = removeStagedTree(dir) }, nil
}

func removeStagedTree(dir string) error {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			if d.IsDir() {
				_ = os.Chmod(p, 0o700)
			} else {
				_ = os.Chmod(p, 0o600)
			}
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// ownTodayBinary returns this running process's own executable path, never
// consulting caller-supplied BASHY_SELF, BASHY_EXE, or PATH.
func ownTodayBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "", fmt.Errorf("locate bashy executable: %w", err)
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil && resolved != "" {
		return resolved, nil
	}
	return filepath.Abs(exe)
}

// stagedTodayKeep lists the only host environment variables (exact or
// prefix*) forwarded into a gateway-capped today run; everything else is
// dropped.
var stagedTodayKeep = []string{
	"HOME",
	"USERPROFILE",
	"BASHY_HOME",
	"XDG_*",
	"TMPDIR",
	"LANG",
	"LC_*",
	"TZ",
	"USER",
	"LOGNAME",
	// Windows runtime variables required for home, temp, and shell lookup.
	"SystemRoot",
	"WINDIR",
	"SYSTEMDRIVE",
	"COMSPEC",
	"TEMP",
	"TMP",
	"APPDATA",
	"LOCALAPPDATA",
	"HOMEDRIVE",
	"HOMEPATH",
	"PATHEXT",
	"USERNAME",
	"OS",
}

// stagedTodayServiceProxy lists proxy and certificate variables forwarded only
// on the gateway's own service path, where the environment belongs to the
// outpost service rather than a shell caller.
var stagedTodayServiceProxy = []string{
	"HTTP_PROXY",
	"HTTPS_PROXY",
	"NO_PROXY",
	"ALL_PROXY",
	"SSL_CERT_FILE",
	"SSL_CERT_DIR",
}

func envKeyMatchesCI(name string, patterns []string) bool {
	upper := strings.ToUpper(name)
	return slices.ContainsFunc(patterns, func(p string) bool {
		up := strings.ToUpper(p)
		prefix, wild := strings.CutSuffix(up, "*")
		return upper == up || wild && strings.HasPrefix(upper, prefix)
	})
}

// stagedTodayEnv builds the child environment for a gateway-capped today run
// from this process's own environment using a short keep-list (dropping
// everything else, including GOCACHE and unknown variables), forwarding proxy
// and certificate variables only when serviceEnv is true, and pinning PATH=,
// the staged template dir, own executable, Go isolation flags, and effective
// gateway cap.
func stagedTodayEnv(baseEnv []string, stageDir, ownBin string, g GatewayCap, serviceEnv bool) []string {
	out := make([]string, 0, len(stagedTodayKeep)+10)
	for _, kv := range baseEnv {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		if !envKeyMatchesCI(k, stagedTodayKeep) && !(serviceEnv && envKeyMatchesCI(k, stagedTodayServiceProxy)) {
			continue
		}
		out = append(out, kv)
	}
	out = append(out,
		"PATH=",
		"BASHY_TODAY_TEMPLATE_DIR="+stageDir,
		adapterInprocEnv+"=1", // The cap permits reads, not adapter builds.
		"BASHY_SELF="+ownBin,
		"BASHY_EXE="+ownBin,
		"GOWORK=off",
		"GOENV=off",
	)
	if g.Cap.String() != "" {
		out = append(out, g.Env()...)
	}
	return out
}

// refuseGatewayTodayArgs checks the arguments passed to today under a gateway
// cap. Only the reading forms of the first page (none, --json, --html,
// --group, --topic, --host, refresh) are accepted. Writing subcommands
// (answer, install, push, seen) and any unknown word or flag are refused with
// a sentence naming the right way.
func refuseGatewayTodayArgs(args []string) string {
	i := 0
	isRefresh := false
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "refresh":
			isRefresh = true
			i = 1
		case "answer":
			return "bashy: today answer: refused under a gateway cap. An assistant cannot answer approval requests directly; use propose_answer so the signed-in owner can confirm, or run `bashy today answer` at the machine.\n"
		case "install":
			return "bashy: today install: refused under a gateway cap. Run `bashy today install` at the machine.\n"
		case "push":
			return "bashy: today push: refused under a gateway cap. Run `bashy today push` at the machine.\n"
		case "seen":
			return "bashy: today seen: refused under a gateway cap because it writes last_seen. Run `bashy today seen` at the machine.\n"
		default:
			return fmt.Sprintf("bashy: today: %q is refused under a gateway cap; only the reading forms (--json, --html, --group, --topic, --host, refresh) are allowed. Run other today commands at the machine.\n", args[0])
		}
	}
	for ; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
			return fmt.Sprintf("bashy: today: %q is refused under a gateway cap; only the reading forms (--json, --html, --group, --topic, --host, refresh) are allowed. Run other today commands at the machine.\n", a)
		}
		spec := a[1:]
		if strings.HasPrefix(a, "--") {
			spec = a[2:]
		}
		name, _, hasEq := strings.Cut(spec, "=")
		switch name {
		case "json", "html":
			if hasEq || isRefresh {
				return fmt.Sprintf("bashy: today: %q is refused under a gateway cap; only the reading forms (--json, --html, --group, --topic, --host, refresh) are allowed. Run other today commands at the machine.\n", a)
			}
		case "group", "topic", "host":
			if isRefresh && name != "group" {
				return fmt.Sprintf("bashy: today: %q is refused under a gateway cap with refresh; only `today refresh [--group GROUP]` is allowed. Run other today commands at the machine.\n", a)
			}
			if !hasEq {
				if i+1 >= len(args) {
					return fmt.Sprintf("bashy: today: %q requires a value; only the reading forms (--json, --html, --group, --topic, --host, refresh) are allowed under a gateway cap.\n", a)
				}
				i++
			}
		default:
			return fmt.Sprintf("bashy: today: %q is refused under a gateway cap; only the reading forms (--json, --html, --group, --topic, --host, refresh) are allowed. Run other today commands at the machine.\n", a)
		}
	}
	return ""
}

// todayCallArgs extracts the arguments intended for today when argv invokes
// today.bsh, runner/engine.bsh, or `bashy today ...`.
func todayCallArgs(argv []string) ([]string, bool) {
	if isTodayCall(argv) {
		return argv[3:], true
	}
	if len(argv) >= 2 && (argv[1] == "today" || TodayAlias(argv[1])) {
		return argv[2:], true
	}
	return nil, false
}

// validRefreshClaim reports whether v is a positive decimal claim number
// created by today's startRefresh (1..999999999).
func validRefreshClaim(v string) bool {
	if len(v) == 0 || len(v) > 9 || v[0] < '1' || v[0] > '9' {
		return false
	}
	for i := 1; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return true
}

// runEmbeddedToday stages the entire embedded bundled/today tree into a new
// private per-call folder, scrubs the child environment, and executes the
// embedded runner/engine.bsh using this process's own binary.
func runEmbeddedToday(ctx context.Context, todayArgs []string, g GatewayCap) error {
	return runEmbeddedTodayIO(ctx, todayArgs, g, false, safeHandlerStderr(ctx))
}

// runEmbeddedTodayService runs the embedded today tree on the gateway's own
// service path (where the process environment belongs to the outpost service,
// so proxy and certificate settings may pass through the keep-list).
func runEmbeddedTodayService(ctx context.Context, todayArgs []string, g GatewayCap) error {
	return runEmbeddedTodayIO(ctx, todayArgs, g, true, safeHandlerStderr(ctx))
}

func runEmbeddedTodayIO(ctx context.Context, todayArgs []string, g GatewayCap, serviceEnv bool, stderr io.Writer) error {
	if msg := refuseGatewayTodayArgs(todayArgs); msg != "" {
		if stderr != nil {
			fmt.Fprint(stderr, msg)
		}
		return interp.ExitStatus(capDeniedStatus)
	}
	stageDir, stagedEngine, cleanup, err := stageTodayTree()
	if err != nil {
		return err
	}
	defer cleanup()
	ownBin, err := ownTodayBinary()
	if err != nil {
		return err
	}
	pinned := append([]string{ownBin, "--bashsharp", stagedEngine}, todayArgs...)
	env := stagedTodayEnv(os.Environ(), stageDir, ownBin, g, serviceEnv)
	if len(todayArgs) > 0 && todayArgs[0] == "refresh" {
		if claim := os.Getenv("BASHY_TODAY_REFRESH_CLAIM"); validRefreshClaim(claim) {
			env = append(env, "BASHY_TODAY_REFRESH_CLAIM="+claim)
		}
	}
	return runStagedToday(ctx, stageDir, pinned, env)
}

// runStagedToday executes the staged embedded today runner. Overridden in
// tests to inspect the staged tree and child environment without running a
// nested test binary.
var runStagedToday = execStagedToday

func handlerStdio(ctx context.Context) (stdin io.Reader, stdout, stderr io.Writer, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	hc := interp.HandlerCtx(ctx)
	return hc.Stdin, hc.Stdout, hc.Stderr, true
}

func execStagedToday(ctx context.Context, stageDir string, args, env []string) error {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = stageDir
	cmd.Env = env
	if stdin, stdout, stderr, ok := handlerStdio(ctx); ok {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	} else {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	}
	err := cmd.Run()
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return interp.ExitStatus(exitErr.ExitCode())
	}
	return err
}

// foreignPath reports whether a PATH value has a directory bashy was not
// started to look in.
func foreignPath(value string) bool {
	for _, dir := range pathconv.SplitPathList(value, runtime.GOOS == "windows") {
		if dir == "" || dir == "." || namedOnlyByPath(strings.TrimRight(dir, `/\`)+"/x") {
			return true
		}
	}
	return false
}

// paths are the PATH values that can decide what a name starts: the shell's
// own, for what it starts itself, and the one a child gets.
func (r effectReader) paths() (values []string) {
	if r.shell != nil {
		if v := r.shell.Get("PATH"); v.IsSet() {
			values = append(values, v.String())
		}
	}
	if r.env != nil {
		for _, kv := range r.env() {
			if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, "PATH") {
				values = append(values, v)
			}
		}
	}
	return values
}

// startsAnother reports whether name, started as a program here, is another
// file than the one the atlas describes.
func (r effectReader) startsAnother(name string) bool {
	if namedOnlyByPath(name) {
		return !ownBinary(r.dir, name)
	}
	if r.changed(loaderNames) {
		return true
	}
	if strings.ContainsAny(name, `/\`) {
		return false
	}
	if r.env == nil {
		return false
	}
	env := r.env()
	exported := slices.ContainsFunc(env, func(kv string) bool {
		k, v, _ := strings.Cut(kv, "=")
		return strings.EqualFold(k, "PATH") && v != ""
	})
	if r.noPath || !exported {
		return true // without a PATH a program may be looked for in the current directory
	}
	for _, path := range r.paths() {
		if path == "" {
			return true
		}
		for _, dir := range pathconv.SplitPathList(path, runtime.GOOS == "windows") {
			if !pathconv.IsAbs(dir) {
				return true // depends on the directory the program is started in
			}
		}
		file, err := interp.LookPathDir(r.dir, expand.ListEnviron(append(slices.Clone(env), "PATH="+path)...), name)
		if err == nil && namedOnlyByPath(file) && !ownBinary(r.dir, file) {
			return true
		}
	}
	return false
}

// systemReads reports whether argv, given to the system's program of that
// name, only reads. The atlas describes bashy's own tools; the system's can
// have options and settings that write or start a program (base64 -o,
// file -C, LESSOPEN for more), so only plain readers are on this list.
func systemReads(argv []string) bool {
	switch normalizeCommandName(baseName(argv[0])) {
	case "ls", "cat", "head", "tail", "wc", "cut", "tr", "grep", "nl", "tac", "rev", "fold", "expand", "unexpand", "paste", "join", "comm", "cmp", "od",
		"cksum", "sum", "md5sum", "b2sum", "sha1sum", "sha224sum", "sha256sum", "sha384sum", "sha512sum", "jq", "uniq",
		"stat", "du", "df", "readlink", "realpath", "basename", "dirname", "pwd", "seq", "sleep", "true", "false", "echo", "printf", "test", "[", "expr",
		"uname", "arch", "nproc", "id", "groups", "whoami", "logname", "tty", "printenv", "ps":
		return true
	case "sort": // --compress-program and --output, also shortened
		return !slices.ContainsFunc(argv[1:], func(a string) bool { return strings.HasPrefix(a, "--o") || strings.HasPrefix(a, "--co") })
	case "date": // a plain operand sets the clock
		return !slices.ContainsFunc(argv[1:], func(a string) bool { return a != "-u" && !strings.HasPrefix(a, "+") })
	case "hostname":
		return len(argv) == 1
	}
	return false
}

// onlyReads reports whether effects claim that nothing is changed or started.
func onlyReads(effects []string) bool {
	return effects != nil && !slices.ContainsFunc(effects, func(e string) bool { return e != atlas.EffPure && e != atlas.EffRead })
}

// ownBinary reports whether file is this very bashy, under whatever name.
func ownBinary(dir, file string) bool {
	fi, err := os.Stat(pathconv.ToOS(dir, pathconv.JoinAbs(dir, file)))
	if err != nil {
		return false
	}
	exe, _ := os.Executable()
	for _, own := range []string{exe, bashySelfPath()} {
		if o, err := os.Stat(own); err == nil && os.SameFile(o, fi) {
			return true
		}
	}
	return false
}

// inProcess reports whether the shell serves name itself, whatever PATH says.
func inProcess(name string) bool {
	return tool.Lookup(name) != nil && !slices.Contains(hostPreferredConverters, name)
}

// argumentsDecide lists the commands whose effects depend on their arguments,
// so arguments that cannot be seen leave them unknown.
func argumentsDecide(name string) bool {
	switch name {
	case "sort", "shuf", "uniq", "date", "lens", "providers", "find", "sprint", "tool", "skills", "skill",
		"env", "xargs", "timeout", "nice", "nohup", "setsid", "stdbuf", "sh", "bash", "bashy",
		"exec", "command", "builtin", "eval", "trap", "source", ".":
		return true
	}
	return false
}

// bashyEffects reads a call of bashy itself. A child bashy holds its own
// script to the cap, unless this call would leave the cap behind or give it a
// PATH it would then trust.
func (r effectReader) bashyEffects(argv []string, depth int) []string {
	if _, ok := todayCallArgs(argv); ok {
		if depth > 0 || r.tainted || r.changedExcept(shellNames, true) || mayBeInteractive(argv[1:]) ||
			r.uncapped || r.appended || slices.ContainsFunc(r.paths(), foreignPath) {
			return nil
		}
		if r.todayHandoff != nil {
			*r.todayHandoff = true
		}
		return []string{atlas.EffPure}
	}
	if r.tainted || r.changedExcept(shellNames, false) {
		return nil // its settings decide where it keeps files and which tools it has
	}
	governed := !r.uncapped && !slices.ContainsFunc(r.paths(), foreignPath)
	if len(argv) < 2 {
		if governed && !r.appended {
			return []string{atlas.EffPure}
		}
		return nil
	}
	switch argv[1] {
	case optionalToolFlag, scratchAdapterFlag: // the tool runs before any shell is wired
		if len(argv) < 3 {
			return nil
		}
		return r.effects(append([]string{baseName(argv[2])}, argv[3:]...), depth+1, false)
	case "--version", "--help":
		return []string{atlas.EffPure}
	}
	if mayBeInteractive(argv[1:]) {
		return nil // an interactive shell saves its history on exit, unchecked
	}
	if script, ok := dashCScript(argv[1:]); ok {
		if governed {
			return GatewayScriptEffects(script)
		}
		return r.foreignScript(script, depth+1)
	}
	if !strings.HasPrefix(argv[1], "-") {
		return r.effects(argv[1:], depth+1, false)
	}
	if governed && !r.appended {
		return []string{atlas.EffPure}
	}
	return nil
}

// mayBeInteractive reports whether a bashy's options can make it interactive.
// It looks at every word up to the -c script, also behind an option's value
// (-o vi -i), so an -i meant for a script file counts as well.
func mayBeInteractive(args []string) bool {
	command := false // -c was given: the first word that is no option is the script
	values := 0      // words still owed to the o and O letters of the last option word
	for _, a := range args {
		option := len(a) > 1 && (a[0] == '-' || a[0] == '+')
		switch {
		case a == "--" && values == 0:
			return false
		case strings.HasPrefix(a, "--rcfile"), strings.HasPrefix(a, "--init-file"):
			return true // of use only to an interactive shell
		case strings.HasPrefix(a, "--"):
		case option && strings.Contains(a, "i"):
			return true
		case option:
			command = command || a[0] == '-' && strings.Contains(a, "c")
			values = strings.Count(a, "o") + strings.Count(a, "O")
		case values > 0:
			values--
		case command:
			return false
		}
	}
	return false
}

// envEffects reads an env call: its assignments and options can change which
// file a name starts and whether a child still carries the cap.
func (r effectReader) envEffects(argv []string, depth int) []string {
	// `env -S "rm X" Y` carries a command inside one split-string word.
	if len(argv) > 1 {
		text, split := strings.CutPrefix(argv[1], "--split-string=")
		more := argv[2:]
		if (argv[1] == "-S" || argv[1] == "--split-string") && len(argv) > 2 {
			text, split, more = argv[2], true, argv[3:]
		}
		if split {
			if strings.ContainsAny(text, "\"'\\$#") {
				return nil // env has its own quoting and variables there
			}
			return r.effects(append(strings.Fields(text), more...), depth+1, true)
		}
	}
	rest, ok := envOperand(argv[1:])
	if !ok || rest == nil && r.appended {
		return nil
	}
	if rest == nil {
		return declaredEffects(argv[0])
	}
	for i, a := range argv[1 : len(argv)-len(rest)] {
		name, value, assigned := strings.Cut(a, "=")
		switch {
		case a == "-i" || a == "-" || a == "--ignore-environment",
			(a == "-u" || a == "--unset") && argv[i+2] == EnvGatewayCap,
			a == "--unset="+EnvGatewayCap,
			a == "-a" || strings.HasPrefix(a, "--argv0"): // a bashy named sh is a plain shell
			r.uncapped = true
			r.noPath = r.noPath || strings.HasPrefix(a, "-i") || a == "-" || a == "--ignore-environment"
		case (a == "-u" || a == "--unset") && strings.EqualFold(argv[i+2], "PATH"), strings.EqualFold(a, "--unset=PATH"):
			r.noPath = true
		case assigned && strings.EqualFold(name, "PATH"):
			if value == "" || foreignPath(value) {
				return nil
			}
			r.noPath = false
		case assigned && (nameIn(name, loaderNames) || r.limit && strings.HasPrefix(name, "PERL") || name == EnvGatewayCap):
			return nil
		case assigned && nameIn(name, shellNames):
			r.tainted = true
		}
	}
	return r.effects(rest, depth+1, true)
}

var shellName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// foreignScript reads a -c script for a shell that does not carry the cap (a
// system sh, or a bashy that lost it). Nothing checks its commands as they
// run, so the text must say everything: whatever is not understood here leaves
// the script unknown, and the caller can use `bashy -c`, which is checked as
// it runs.
func (r effectReader) foreignScript(script string, depth int) []string {
	f, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil || depth > gatewayMaxUnwrap {
		return nil // a shell runs the lines before the error
	}
	out, known := []string{}, true
	add := func(effects []string) {
		known = known && effects != nil
		for _, e := range effects {
			if !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
	}
	// Text that a shell may evaluate a second time (arithmetic, prompts).
	inert := func(s string) bool { return !strings.Contains(s, "$(") && !strings.Contains(s, "`") }
	syntax.Walk(f, func(n syntax.Node) bool {
		if n == nil || !known {
			return known
		}
		switch n := n.(type) {
		case *syntax.File, *syntax.Word, *syntax.Comment, *syntax.BinaryCmd, *syntax.Block, *syntax.Subshell,
			*syntax.IfClause, *syntax.WhileClause, *syntax.CaseClause, *syntax.CaseItem, *syntax.CmdSubst:
		case *syntax.Stmt:
			known = !n.Coprocess && !n.Disown
		case *syntax.Lit:
			known = inert(n.Value)
		case *syntax.SglQuoted:
			known = !n.Dollar && inert(n.Value)
		case *syntax.DblQuoted:
			known = !n.Dollar
		case *syntax.ForClause:
			_, words := n.Loop.(*syntax.WordIter)
			known = words && !n.Select
		case *syntax.WordIter:
			known = !r.governsStart(n.Name.Value)
		case *syntax.DeclClause:
			known = n.Variant.Value == "export"
		case *syntax.Assign:
			known = n.Name != nil && n.Index == nil && n.Array == nil && !r.governsStart(n.Name.Value)
		case *syntax.ParamExp:
			known = !n.Excl && n.Index == nil && n.Slice == nil && n.Names == 0 && n.NestedParam == nil && n.Flags == nil
			if n.Exp != nil {
				switch n.Exp.Op {
				case syntax.AssignUnset, syntax.AssignUnsetOrNull, syntax.OtherParamOps:
					known = false
				}
			}
		case *syntax.Redirect:
			add(redirectEffects(n))
		case *syntax.CallExpr:
			if len(n.Args) > 0 {
				add(r.foreignCall(n.Args, depth))
			}
		default:
			known = false
		}
		return known
	})
	if !known {
		return nil
	}
	if len(out) == 0 {
		return []string{atlas.EffPure}
	}
	return out
}

// foreignCall reads one simple command of a foreignScript.
func (r effectReader) foreignCall(words []*syntax.Word, depth int) []string {
	pure := []string{atlas.EffPure}
	argv, static := make([]string, len(words)), make([]bool, len(words))
	all := true
	for i, w := range words {
		argv[i], static[i] = plainWord(w)
		all = all && static[i]
	}
	if !static[0] {
		return nil
	}
	name := argv[0]
	if !all && argumentsDecide(normalizeCommandName(baseName(name))) {
		return nil
	}
	for name == "command" || name == "exec" {
		if name == "exec" && len(argv) > 1 && strings.HasPrefix(argv[1], "-") {
			return nil // -c drops the cap from the environment, -a the name bashy
		}
		rest := builtinOperand(name, argv[1:])
		if rest == nil {
			return pure
		}
		argv, static = rest, static[len(static)-len(rest):]
		name = argv[0]
	}
	switch name {
	case "echo", "true", "false", ":", "pwd", "cd", "exit", "return", "break", "continue", "shift", "wait", "umask":
		return pure
	case "printf":
		if len(argv) > 1 && (!static[1] || strings.HasPrefix(argv[1], "-v")) {
			return nil // printf -v NAME evaluates NAME
		}
		return pure
	case "test", "[":
		for i := range argv[1:] {
			// -v NAME evaluates NAME; an unquoted expansion can become it.
			if argv[i+1] == "-v" || !static[i+1] && !oneField(words[len(words)-len(argv)+i+1]) {
				return nil
			}
		}
		if len(argv) > 2 && !static[1] && (name == "test" && len(argv) == 3 || name == "[" && len(argv) == 4) {
			return nil
		}
		return pure
	case "set":
		for i, a := range argv[1:] {
			if !static[i+1] || a == "" {
				return nil
			}
		}
		return pure
	case "read":
		for i, a := range argv[1:] {
			if !static[i+1] || a != "-r" && (!shellName.MatchString(a) || r.governsStart(a)) {
				return nil
			}
		}
		return pure
	case "eval":
		return r.foreignScript(strings.Join(argv[1:], " "), depth+1)
	case "trap":
		if len(argv) < 3 || argv[1] == "-" || argv[1] == "" {
			return pure
		}
		if strings.HasPrefix(argv[1], "-") {
			return nil
		}
		return r.foreignScript(argv[1], depth+1)
	case "source", ".":
		return nil
	}
	if shellBuiltin(name) {
		return nil // alias, hash, history and others change what follows or write
	}
	return r.effects(argv, depth+1, true)
}

// plainWord returns the value of a word that is the same in every shell and
// on every run; ok is false for anything a shell would expand.
func plainWord(w *syntax.Word) (value string, ok bool) {
	var b strings.Builder
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if part.Value != "[" && strings.ContainsAny(part.Value, "\\*?[{~") {
				return "", false
			}
			b.WriteString(part.Value)
		case *syntax.SglQuoted:
			if part.Dollar {
				return "", false
			}
			b.WriteString(part.Value)
		case *syntax.DblQuoted:
			for _, q := range part.Parts {
				lit, isLit := q.(*syntax.Lit)
				if !isLit || part.Dollar {
					return "", false
				}
				for v := lit.Value; v != ""; v = v[1:] {
					if v[0] == '\\' && len(v) > 1 && strings.IndexByte("$`\"\\\n", v[1]) >= 0 {
						if v = v[1:]; v[0] == '\n' {
							continue
						}
					}
					b.WriteByte(v[0])
				}
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

// oneField reports whether w is one quoted word, which stays one argument.
func oneField(w *syntax.Word) bool {
	if len(w.Parts) != 1 {
		return false
	}
	q, ok := w.Parts[0].(*syntax.DblQuoted)
	if !ok {
		return false
	}
	for _, p := range q.Parts { // "$@" is many
		if e, isParam := p.(*syntax.ParamExp); isParam && e.Param != nil && e.Param.Value == "@" {
			return false
		}
	}
	return true
}

// redirectEffects is what opening a redirection's target does.
func redirectEffects(rd *syntax.Redirect) []string {
	if rd.N != nil && strings.HasPrefix(rd.N.Value, "{") {
		return nil // {name}>f also sets a variable
	}
	flag := os.O_WRONLY | os.O_CREATE
	switch rd.Op {
	case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
		return []string{atlas.EffPure}
	case syntax.RdrIn, syntax.DplIn:
		flag = os.O_RDONLY
	}
	target, static := plainWord(rd.Word)
	if static && (rd.Op == syntax.DplIn || rd.Op == syntax.DplOut) && strings.Trim(target, "0123456789-") == "" {
		return []string{atlas.EffPure} // a copy or close of an open descriptor
	}
	if !static {
		if flag == os.O_RDONLY {
			return nil // may name a network path
		}
		return []string{atlas.EffWrite}
	}
	return advice.OpenEffects(target, flag)
}

// scriptWrites returns the first redirection in script that exceeds cap.
func scriptWrites(script string, cap advice.Cap) (over []string) {
	f, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return nil // the shell's own syntax error
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		if rd, ok := n.(*syntax.Redirect); ok && len(over) == 0 {
			if eff := redirectEffects(rd); eff != nil {
				over = cap.Exceeded(eff)
			}
		}
		return len(over) == 0
	})
	return over
}

// nativeDir is dir as this system spells it, for comparing directories.
func nativeDir(dir string) string {
	return filepath.Clean(pathconv.ToOS("", dir))
}
