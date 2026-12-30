// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"io/fs"
	"os"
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
	"github.com/qiangli/yoke/pkg/src"
)

// effectReader reads what an argv would do at one place in a script. The
// atlas knows commands by name; the reader knows which file a name starts
// there and what a child would no longer be held to. The zero value reads for
// this process: its own PATH and environment, which it was given and trusts.
type effectReader struct {
	dir      string
	env      func() []string // what a child gets; nil: this process's own
	uncapped bool            // the child would not carry the gateway cap, or not as bashy
	limit    bool            // judged for a limit in the script, not for the gateway: calls that only read count as that
	appended bool            // more arguments follow that cannot be seen (xargs)
	noPath   bool            // an env call takes PATH away: the system decides where to look
	tainted  bool            // an env call sets what a shell reads before its script
	shell    expand.Environ  // the script's variables, exported or not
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
	shellNames  = []string{"BASH_*", "ENV", "HIST*", "OTEL_*", "PROMPT_COMMAND", "POSIXLY_CORRECT", "SHELLOPTS", "BASHOPTS", "PS4", "HOME", EnvGatewayCap, "BASHY_*", "XDG_*", "VSC_PROFILE"}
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
	return r.changedExcept(names, "")
}

func (r effectReader) changedExcept(names []string, todayDir string) bool {
	if r.env == nil {
		return false
	}
	return slices.ContainsFunc(r.env(), func(kv string) bool {
		k, v, _ := strings.Cut(kv, "=")
		if !nameIn(k, names) {
			return false
		}
		if k == "BASHY_TODAY_TEMPLATE_DIR" && todayDir != "" && sameDir(r.dir, v, todayDir) {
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

const shippedTodayEngineRel = "bundled/today/runner/engine.bsh"

// shippedTodayEnginePaths lists the known filesystem locations where this
// binary's shipped bundled/today/runner/engine.bsh can live (read-only; never
// fetches or writes).
func shippedTodayEnginePaths() []string {
	rel := filepath.FromSlash(shippedTodayEngineRel)
	var out []string
	add := func(p string) {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if override := strings.TrimSpace(os.Getenv(adaptersRootEnv)); override != "" {
		add(filepath.Join(override, rel))
	}
	if !certProfile() {
		if home := strings.TrimSpace(src.Home()); home != "" {
			if dir, err := src.ResolveCheckout(home, "bashy"); err == nil {
				add(filepath.Join(dir, rel))
			}
		}
	}
	for _, root := range adapterCandidateRoots() {
		add(filepath.Join(root, rel))
	}
	cacheRoots := embeddedAdapterCacheRoots()
	if len(cacheRoots) > 0 {
		// Exclude the world-writable temp fallback (same rule as embedded_defaults.go).
		cacheRoots = cacheRoots[:len(cacheRoots)-1]
	}
	for _, home := range []string{os.Getenv("BASHY_HOME"), strings.TrimSpace(src.Home())} {
		if home != "" {
			cacheRoots = append([]string{filepath.Join(home, "cache", "embedded-adapters")}, cacheRoots...)
		}
	}
	for _, sub := range []string{embeddedDefaultsDirName(), embeddedAdapterDigest("bundled/today/today.bsh")} {
		if sub == "" {
			continue
		}
		for _, cache := range cacheRoots {
			add(filepath.Join(cache, sub, rel))
		}
	}
	return out
}

func normalizeLF(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

// sameDir reports whether candidate (resolved relative to baseDir, following
// symlinks) names the same existing directory as wantDir.
func sameDir(baseDir, candidate, wantDir string) bool {
	if candidate == "" || wantDir == "" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(pathconv.ToOS(baseDir, pathconv.JoinAbs(baseDir, candidate)))
	if err != nil {
		return false
	}
	ci, err := os.Stat(resolved)
	if err != nil || !ci.IsDir() {
		return false
	}
	wi, err := os.Stat(wantDir)
	return err == nil && wi.IsDir() && os.SameFile(ci, wi)
}

// todayTemplateDir returns the resolved shipped today app folder when argv is
// the today.bsh launcher handoff (`bashy --bashsharp <shipped>/runner/engine.bsh ...`).
// Like ownBinary, it checks the real file's identity after resolving symlinks
// against the known shipped origins and verifies the content matches the
// embedded bundled/today/runner/engine.bsh.
func todayTemplateDir(dir string, argv []string) string {
	if len(argv) < 3 || (argv[1] != "--bashsharp" && argv[1] != "--bashpp") {
		return ""
	}
	target := pathconv.ToOS(dir, pathconv.JoinAbs(dir, argv[2]))
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return ""
	}
	fi, err := os.Stat(realTarget)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	targetDirInfo, err := os.Stat(filepath.Dir(filepath.Dir(realTarget)))
	if err != nil || !targetDirInfo.IsDir() {
		return ""
	}
	var matchedDir string
	for _, cand := range shippedTodayEnginePaths() {
		realCand, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		ci, err := os.Stat(realCand)
		if err != nil || !ci.Mode().IsRegular() || !os.SameFile(ci, fi) {
			continue
		}
		candDir := filepath.Dir(filepath.Dir(realCand))
		candDirInfo, err := os.Stat(candDir)
		if err != nil || !candDirInfo.IsDir() || !os.SameFile(candDirInfo, targetDirInfo) {
			continue
		}
		matchedDir = candDir
		break
	}
	if matchedDir == "" {
		return ""
	}
	shipped, err := fs.ReadFile(adapterembed.FS, shippedTodayEngineRel)
	if err != nil {
		return ""
	}
	got, err := os.ReadFile(realTarget)
	if err != nil {
		return ""
	}
	if !bytes.Equal(normalizeLF(got), normalizeLF(shipped)) {
		return ""
	}
	return matchedDir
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
	if r.tainted || r.changedExcept(shellNames, todayTemplateDir(r.dir, argv)) {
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
