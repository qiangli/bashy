// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/bashsharp/bashsharp/front"
	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/bash/syntax"
)

var atWord = regexp.MustCompile(`(^|[\s;&|(])@(ensure|require)\(`) // also inside a line

var atLine = regexp.MustCompile(`(?m)^\s*@[A-Za-z][\w.]*\(`)

// parseScript reads a whole script before its first line runs and says what is
// wrong with it. A shell reads line by line, so a mistake further down would
// leave the work half done. It is for scripts that state a limit or a check:
// one that does not hold must not run at all.
func parseScript(file string, source []byte, mode front.BashPPResolution) (*syntax.File, string) {
	f, err := syntax.NewParser(mode.ParserOptions(syntax.LangBash)...).Parse(bytes.NewReader(source), "")
	if err == nil {
		return f, ""
	}
	if atLine.Match(source) {
		var at syntax.ParseError
		errors.As(err, &at)
		return nil, fmt.Sprintf("%s:%d: cannot be read as Bash#; a line such as @guard(effects: \"read\") or @ensure(CHECK) stands on a line of its own, directly above the function or command it is for or last in its block, with its quotes and brackets closed", file, at.Pos.Line())
	}
	return nil, fmt.Sprintf("%s:%v", file, err)
}

// unusedChecks names a function that has an @ensure and is named nowhere else in
// the script, before any work is done: it cannot run, so what its author wanted
// checked would not be. Where the script calls what a variable or another file
// names, nobody can tell. A function that is named and still does not run shows
// at the end, in the line about the checks (passedChecks).
func unusedChecks(file string, f *syntax.File) string {
	type held struct {
		name *syntax.Lit
		pos  syntax.Pos
	}
	var checked []held
	apart := map[syntax.Node]bool{} // text that calls nothing: names, arguments, values
	var said []string
	open := false
	quiet := func(words ...*syntax.Word) {
		for _, w := range words {
			if w == nil {
				continue
			}
			for _, part := range w.Parts {
				apart[part] = true
				if q, ok := part.(*syntax.DblQuoted); ok {
					for _, part := range q.Parts {
						apart[part] = true
					}
				}
			}
		}
	}
	hold := func(name *syntax.Lit, decorators []*syntax.BashPPDecorator) {
		apart[name] = true
		for _, d := range decorators {
			if d.Name.Value == "ensure" && name.Value != "command_not_found_handle" { // the shell calls that one
				checked = append(checked, held{name, d.Pos()})
			}
		}
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.FuncDecl:
			hold(n.Name, n.Decorators)
		case *syntax.BashPPFuncDecl:
			if n.Receiver == nil {
				hold(n.Name, n.Decorators)
			}
		case *syntax.Assign:
			if n.Name != nil {
				apart[n.Name] = true
			}
			quiet(n.Value)
		case *syntax.Redirect:
			quiet(n.Word)
		case *syntax.ParamExp:
			if n.Param != nil {
				apart[n.Param] = true
			}
		case *syntax.CallExpr:
			if len(n.Args) == 0 {
				break
			}
			name, static := plainWord(n.Args[0])
			open = open || !static || slices.Contains([]string{"eval", ".", "source", "alias"}, name)
			said = append(said, name)
			if !slices.Contains([]string{"trap", "command", "builtin", "exec", "complete", "mapfile", "readarray", "bind"}, name) {
				quiet(n.Args...)
			}
		case *syntax.Lit:
			if !apart[n] {
				said = append(said, n.Value)
			}
		case *syntax.SglQuoted:
			if !apart[n] {
				said = append(said, n.Value)
			}
		}
		return true
	})
	if open {
		return ""
	}
	for _, h := range checked {
		named := regexp.MustCompile(`(^|[^\w-])` + regexp.QuoteMeta(h.name.Value) + `($|[^\w-])`)
		if !slices.ContainsFunc(said, named.MatchString) {
			return fmt.Sprintf("%s:%d: %s has an @ensure and is not called anywhere, so nothing would be checked", file, h.pos.Line(), h.name.Value)
		}
	}
	return ""
}

// contradiction reads the script, and the scripts it names, for a write that a
// claim does not cover and for a mistake in the grammar, and returns the exit
// status and the reason. It reports only what is plain in the text; the rest is
// held to the claim while it runs.
func contradiction(claims []writeClaim, dir, file string, source []byte, mode front.BashPPResolution) (code int, found string) {
	w := writeReader{claims: claims, dir: dir, seen: map[string]bool{}, code: capDeniedStatus}
	found = w.script(file, source, mode, 0)
	return w.code, found
}

type writeReader struct {
	claims []writeClaim
	dir    string
	seen   map[string]bool
	code   int
	// Of the script read last: whether it may change the folder, now or in a
	// function, and the functions it defines.
	moved   bool
	defined []string
}

func (w *writeReader) script(file string, source []byte, mode front.BashPPResolution, depth int) (found string) {
	w.moved, w.defined = false, nil
	if w.seen[file] || depth > 8 {
		return ""
	}
	w.seen[file] = true
	f, wrong := parseScript(file, source, mode)
	if wrong != "" {
		w.code = 2
		return wrong
	}
	// The text does not tell where a relative name leads after a cd, nor what a
	// command does that the script defines itself. So it is read in the order in
	// which it runs, and up to the first cd.
	r := scriptReader{writeReader: w, file: file, mode: mode, depth: depth, own: map[string]bool{}, bodies: map[string]*syntax.Stmt{}, read: map[string]bool{}}
	syntax.Walk(f, func(n syntax.Node) bool {
		if d, ok := n.(*syntax.FuncDecl); ok && d.Name != nil {
			r.functions = append(r.functions, d.Name.Value)
		}
		r.anyMove = r.anyMove || r.moves(n)
		return true
	})
	for _, s := range f.Stmts {
		if !r.over {
			syntax.Walk(s, r.look)
		}
	}
	w.moved, w.defined = r.over || r.anyMove, r.functions
	// What no line calls by its name may still be called by a trap or a variable.
	if !w.moved {
		for _, name := range r.functions {
			r.own[name] = true
		}
		for _, name := range r.functions {
			if body := r.bodies[name]; body != nil && !r.read[name] {
				r.read[name] = true
				syntax.Walk(body, r.look)
			}
		}
	}
	return r.found
}

type scriptReader struct {
	*writeReader
	file      string
	mode      front.BashPPResolution
	depth     int
	own       map[string]bool // functions and aliases defined up to here
	bodies    map[string]*syntax.Stmt
	read      map[string]bool // functions whose body was read
	functions []string        // all of the script
	anyMove   bool
	over      bool // nothing that follows can be told
	found     string
}

// calledName returns the command that a call runs, behind command, builtin and
// exec, and the words after it; "" if the call only asks about one.
func calledName(call *syntax.CallExpr) (name string, static bool, rest []*syntax.Word) {
	for rest = call.Args; len(rest) > 0; {
		name, static = plainWord(rest[0])
		rest = rest[1:]
		if !static || !slices.Contains([]string{"command", "builtin", "exec"}, name) {
			return name, static, rest
		}
		for wrapper := name; len(rest) > 0; rest = rest[1:] {
			option, plain := plainWord(rest[0])
			if !plain || !strings.HasPrefix(option, "-") || option == "-" {
				break
			}
			if option == "--" {
				rest = rest[1:]
				break
			}
			if wrapper == "command" && strings.ContainsAny(option, "vV") {
				return "", true, nil
			}
			if wrapper == "exec" && strings.HasSuffix(option, "a") && len(rest) > 1 {
				rest = rest[1:] // the name to go by
			}
		}
	}
	return "", true, nil
}

// moves reports a call after which a relative name may lead elsewhere.
func (r *scriptReader) moves(n syntax.Node) bool {
	call, ok := n.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return false
	}
	name, _, rest := calledName(call)
	switch name {
	case "cd", "pushd", "popd", "awd", "chroot":
		return true
	case "eval", "alias":
		return slices.ContainsFunc(rest, func(word *syntax.Word) bool {
			text, static := plainWord(word)
			return !static || movesFolder.MatchString(text)
		})
	}
	return false
}

var movesFolder = regexp.MustCompile(`(^|[^\w./-])(cd|pushd|popd|awd|chroot)($|[^\w./-])`)

func within(n syntax.Node, is func(syntax.Node) bool) (yes bool) {
	syntax.Walk(n, func(n syntax.Node) bool {
		yes = yes || n != nil && is(n)
		return !yes
	})
	return yes
}

// leads reports whether n, or a function that it calls, changes the folder.
func (r *scriptReader) leads(n syntax.Node, seen map[string]bool) bool {
	return within(n, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok && len(call.Args) > 0 {
			name, _ := plainWord(call.Args[0])
			if body := r.bodies[name]; body != nil && !seen[name] {
				seen[name] = true
				return r.leads(body, seen)
			}
		}
		return r.moves(n)
	})
}

func (r *scriptReader) says(pos syntax.Pos, what, path string, c writeClaim) {
	file := r.file
	if r.depth == 0 {
		file = shownScript(file)
	}
	r.found = fmt.Sprintf("this run may write %s, but %s:%d %s %s", c, file, pos.Line(), what, path)
}

func (r *scriptReader) look(n syntax.Node) bool {
	if r.over || r.found != "" || n == nil {
		return false
	}
	switch n := n.(type) {
	case *syntax.FuncDecl:
		if n.Name != nil {
			r.own[n.Name.Value] = true
			r.bodies[n.Name.Value] = n.Body
			delete(r.read, n.Name.Value)
		}
		return false // read where it is called
	case *syntax.WhileClause, *syntax.ForClause:
		if r.leads(n, map[string]bool{}) { // the next round starts in another folder
			r.over = true
		}
	case *syntax.Redirect:
		if n.Word == nil || onlyReads(redirectEffects(n)) || redirectEffects(n) == nil {
			break
		}
		if path, static := plainWord(n.Word); static && path != "" {
			if c, out := (writeTarget{path, true}).outside(r.claims, r.dir, ""); out {
				r.says(n.Pos(), "writes", path, c)
			}
		}
	case *syntax.CallExpr:
		if r.moves(n) {
			r.over = true
			break
		}
		r.call(n)
	}
	return !r.over && r.found == ""
}

func (r *scriptReader) call(n *syntax.CallExpr) {
	first, static, rest := calledName(n)
	if !static {
		r.over = true // a command that only the run knows: it may be a cd
		return
	}
	if first == "" {
		return
	}
	direct := len(rest) == len(n.Args)-1
	args := []string{first}
	whole := true
	for _, word := range rest {
		arg, static := plainWord(word)
		if whole = static; !static {
			break
		}
		args = append(args, arg)
	}
	if direct && r.own[args[0]] {
		body := r.bodies[args[0]]
		if body == nil {
			r.over = true // an alias, or a function of another file
		} else if !r.read[args[0]] {
			r.read[args[0]] = true
			syntax.Walk(body, r.look)
		}
		return
	}
	if args[0] == "alias" {
		for _, a := range args[1:] {
			name, _, _ := strings.Cut(a, "=")
			r.own[name] = true
		}
		return
	}
	if file, how, ok := r.starts(args, r.mode); ok {
		if text, ok := readScript(r.native(file)); ok {
			r.found = r.script(file, text, how, r.depth+1)
			if args[0] == "." || args[0] == "source" {
				r.over = r.moved
				for _, name := range r.defined {
					r.own[name] = true
				}
			}
		}
		return
	}
	if git := args[1:]; whole && (args[0] == "git" || args[0] == "bashy" && len(git) > 1 && git[0] == "git") {
		if args[0] == "bashy" {
			git = git[1:]
		}
		targets, _ := gitTargets(git, r.native)
		for _, t := range targets {
			if c, out := t.outside(r.claims, r.dir, ""); out {
				r.says(n.Pos(), "changes", gitName(git, r.dir, t.path), c)
				return
			}
		}
		return
	}
	if targets, ok := writeTargets(args, r.native); ok && whole && !strings.ContainsAny(args[0], `/\`) {
		for _, t := range targets {
			if strings.HasPrefix(t.path, tempFolder) {
				continue // known when it runs
			}
			if c, out := t.outside(r.claims, r.dir, ""); out {
				r.says(n.Pos(), "changes", strings.ReplaceAll(t.path, newName, ""), c)
				return
			}
		}
	}
}

func (w *writeReader) native(p string) string {
	if runtime.GOOS == "windows" {
		p = pathconv.ToOS(w.dir, p)
	}
	return inFolder(w.dir, p)
}

// starts returns the shell script that a call runs and the grammar it is in.
func (w *writeReader) starts(args []string, mode front.BashPPResolution) (string, front.BashPPResolution, bool) {
	own := func(file string, posix bool) front.BashPPResolution {
		if posix {
			return front.BashPPResolution{Posix: true}
		}
		how, _ := front.ResolveBashPP(front.BashPPSelector{Binary: front.BashPPBinaryBashy, Filename: file})
		return how
	}
	if args[0] == "." || args[0] == "source" {
		return strings.Join(args[1:min(2, len(args))], ""), mode, len(args) > 1 && !strings.HasPrefix(args[1], "-")
	}
	if is, _ := startsShell(w.dir, args[0]); !is || !strings.Contains(args[0], "/") {
		if name := normalizeCommandName(baseName(args[0])); name == "bash" || name == "sh" || name == "bashy" {
			at, text, ok := scriptOperand(args[1:])
			if at++; !ok || text || at >= len(args) || onlyParsed(args[1:at]) {
				return "", mode, false
			}
			if name == "bashy" && at == 1 && !namesShellScript(w.dir, args[at]) {
				return "", mode, false // a verb of bashy
			}
			how := own(args[at], name == "sh" || slices.Contains(args[1:at], "--posix"))
			if slices.Contains(args[1:at], "--bashsharp") {
				how = mode // read as this one, or not at all
				ok = mode.Enabled
			}
			return args[at], how, ok
		}
	}
	if strings.Contains(args[0], "/") {
		if is, shebang := startsShell(w.dir, args[0]); is {
			return args[0], own(args[0], len(shebang) > 0 && shebang[0] == "sh"), true
		}
	}
	return "", mode, false
}
