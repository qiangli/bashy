// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/bashsharp/bashsharp/front"
	"github.com/benhoyt/goawk/parser"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// A script can say what it writes in its opening comment,
//
//	# Writes only: report.txt, out
//
// and its reader can say so for it with --writes-only. The shell then holds the
// whole run to it: every file it opens for writing, every command that changes
// files, and the shell scripts it starts. A command whose files cannot be told
// from its arguments is refused. Before the run the script is read for writes
// that contradict the claim (writesonly_check.go).
//
// It keeps an honest or careless script to its word. It is not a sandbox
// against a program that races with it for the same folders.

var writesOnlyFlag = flag.String("writes-only", "", "bashy: run the script so that it can write only these files and folders (comma-separated, or nothing)")

// writeClaim is one claim: the names as written, and the places they mean.
type writeClaim struct {
	Names []string `json:"names"`
	Roots []string `json:"roots"`
	Temp  string   `json:"temp"` // a folder of this run for temporary files
	Tell  string   `json:"tell"` // the file with which a child says that it was refused a step
}

// runClaims holds this process to all of its claims: the reader's and the
// script's own. It is set once, before the shell starts.
var runClaims []writeClaim

// inheritedClaims is how many of them come from the run that started this one.
var inheritedClaims int

var (
	claimLine = regexp.MustCompile(`(?i)^#+\s*writes only:\s*(.*?)\s*$`)
	// A line that is close to it sets no limit: ordinary scripts have it to
	// describe themselves. A script that is run as Bash# is told.
	shortClaimLine = regexp.MustCompile(`(?i)^#+\s*writes:\s*(.*?)\s*$`)
)

// headerClaim returns the claim in the opening comment of a script.
func headerClaim(source []byte, line *regexp.Regexp) (list string, found bool) {
	for len(source) > 0 {
		first, rest, _ := bytes.Cut(source, []byte("\n"))
		source = rest
		text := strings.TrimSpace(string(first))
		if text != "" && !strings.HasPrefix(text, "#") {
			break
		}
		if m := line.FindStringSubmatch(text); m != nil {
			return m[1], true
		}
	}
	return "", false
}

// parseClaim reads a list of names relative to dir.
func parseClaim(list, dir string) (c writeClaim, err error) {
	for _, name := range strings.Split(list, ",") {
		name = strings.Trim(strings.TrimSpace(name), "`'\"")
		switch {
		case strings.EqualFold(name, "nothing"):
			if strings.Contains(list, ",") {
				return c, errors.New("nothing cannot stand beside other names")
			}
			return c, nil
		case name == "":
			return c, errors.New("no file is named; write the names, or: nothing")
		case strings.ContainsAny(name, "$*?[~"):
			return c, fmt.Errorf("%q is not a plain file or folder name", name)
		}
		places, err := realPaths(dir, name, false)
		if err != nil {
			return c, err
		}
		if len(places) > 1 {
			return c, fmt.Errorf("%q goes back through a link and can mean two places", name)
		}
		root := places[0]
		c.Names, c.Roots = append(c.Names, name), append(c.Roots, root)
		if fi, err := os.Lstat(root); err == nil && fi.Mode().IsRegular() && filepath.Base(root) == ".git" {
			records, _ := gitRecords(root) // of a linked worktree
			for _, r := range records {
				if r, err := realPath(r, true); err == nil {
					c.Roots = append(c.Roots, r)
				}
			}
		}
	}
	return c, nil
}

// realPath resolves the links in path, also where its end does not exist yet.
// The last name itself is followed only if last is set. A `..` leaves the
// folder that the link before it leads to, as for the system.
func realPath(path string, last bool) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s: not an absolute path", path)
	}
	vol := filepath.VolumeName(path)
	done, rest := vol+string(filepath.Separator), splitPath(path[len(vol):])
	for links := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		if name == ".." {
			done = filepath.Dir(done)
			continue
		}
		next := filepath.Join(done, name)
		if len(rest) > 0 || last {
			if target, err := os.Readlink(next); err == nil {
				if links++; links > 64 {
					return "", fmt.Errorf("%s: too many links", path)
				}
				if filepath.IsAbs(target) {
					vol = filepath.VolumeName(target)
					done, target = vol+string(filepath.Separator), target[len(vol):]
				}
				rest = append(splitPath(target), rest...)
				continue
			}
		}
		done = next
	}
	return done, nil
}

// realPaths are the places that path can mean: after a link, `..` is another
// folder for the system than for a command that takes the name before it away.
func realPaths(dir, path string, last bool) ([]string, error) {
	real, err := realPath(pathconv.ToOS(dir, pathconv.JoinAbs(dir, path)), last)
	if err != nil || !slices.Contains(splitPath(path), "..") {
		return []string{real}, err
	}
	raw := pathconv.ToOS(dir, path)
	if !filepath.IsAbs(raw) {
		raw = pathconv.ToOS(dir, dir) + string(filepath.Separator) + path
	}
	other, err := realPath(raw, last)
	if err != nil || other == real {
		return []string{real}, err
	}
	return []string{real, other}, nil
}

func splitPath(p string) []string {
	return slices.DeleteFunc(strings.Split(filepath.ToSlash(p), "/"), func(s string) bool { return s == "" || s == "." })
}

// covers reports whether real, a resolved path, is one of the claimed places
// or lies in one.
func (c writeClaim) covers(real string) bool {
	return slices.ContainsFunc(append(c.Roots[:len(c.Roots):len(c.Roots)], c.Temp), func(root string) bool {
		if root == "" {
			return false
		}
		rel, err := filepath.Rel(root, real)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	})
}

// sharedOutside reports whether the file has another name that the claim does
// not cover, so that writing to it changes a file elsewhere as well.
func (c writeClaim) sharedOutside(real string) bool {
	fi, err := os.Lstat(real)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	names := otherNames(fi)
	if names < 2 {
		return false
	}
	type entry struct {
		dir  os.FileInfo
		name string
	}
	var found []entry // a folder can be claimed twice, or inside another, in any spelling
	seen := 0
	for _, root := range append(c.Roots[:len(c.Roots):len(c.Roots)], c.Temp) {
		if root == "" {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if seen++; seen > 100000 {
				return fs.SkipAll
			}
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if o, err := d.Info(); err != nil || !os.SameFile(fi, o) {
				return nil
			}
			name := d.Name()
			if path == root {
				name = entryName(path, fi)
			}
			dir, err := os.Stat(filepath.Dir(path))
			if err != nil || name == "" || slices.ContainsFunc(found, func(e entry) bool { return e.name == name && os.SameFile(e.dir, dir) }) {
				return nil
			}
			found = append(found, entry{dir, name})
			names--
			return nil
		})
	}
	return names > 0
}

// entryName is the name that path has in its folder, where the system may find
// it by other spellings too. It is empty if that cannot be told.
func entryName(path string, fi os.FileInfo) string {
	files, _ := os.ReadDir(filepath.Dir(path))
	name, same := filepath.Base(path), []string(nil)
	for _, f := range files {
		if o, err := f.Info(); err == nil && os.SameFile(fi, o) {
			if f.Name() == name {
				return name
			}
			same = append(same, f.Name())
		}
	}
	if len(same) > 1 {
		same = slices.DeleteFunc(same, func(s string) bool { return !strings.EqualFold(s, name) })
	}
	if len(same) != 1 {
		return ""
	}
	return same[0]
}

// allowed says what a run held to claims may write.
func allowed(claims []writeClaim) string {
	var all []string
	for _, c := range claims {
		if len(c.Names) == 0 {
			return "nothing"
		}
		if !slices.Contains(all, c.String()) {
			all = append(all, c.String())
		}
	}
	return strings.Join(all, ", of these ")
}

func (c writeClaim) String() string {
	if len(c.Names) == 0 {
		return "nothing"
	}
	return "only " + strings.Join(c.Names, ", ")
}

// writeTarget is a path that a step changes. follow: a link there leads to the
// file that is changed; otherwise the name itself is.
type writeTarget struct {
	path   string
	follow bool
}

// outside returns the first claim that does not cover t.
func (t writeTarget) outside(claims []writeClaim, dir, temp string) (writeClaim, bool) {
	path := t.path
	if rest, in := strings.CutPrefix(path, tempFolder); in {
		path = temp + rest
	}
	places, err := realPaths(dir, path, t.follow)
	for _, c := range claims {
		if err != nil || slices.ContainsFunc(places, func(real string) bool { return !c.covers(real) || t.follow && c.sharedOutside(real) }) {
			return c, true
		}
	}
	return writeClaim{}, false
}

// writesOpenCheck holds a file opened by the shell itself to the claims.
func writesOpenCheck(ctx context.Context, path string, flag int) error {
	if len(runClaims) == 0 || onlyReads(advice.OpenEffects(path, flag)) {
		return nil
	}
	c, out := (writeTarget{path, true}).outside(runClaims, safeHandlerDir(ctx), "")
	if !out {
		return nil
	}
	countLimitStop(ctx)
	return &interp.OpenDenied{Status: capDeniedStatus, Reason: fmt.Sprintf("%s: not written, nothing changed: this run may write %s", path, c)}
}

// writesRefusal is the refusal of code whose writes cannot be told.
func writesRefusal(ctx context.Context, what string) error {
	countLimitStop(ctx)
	return &interp.OpenDenied{Status: capDeniedStatus, Reason: fmt.Sprintf("%s: not run: this run may write %s, and bashy cannot tell what this would write", what, allowed(runClaims))}
}

// writesOnlyHandler holds the commands of a run to its claims.
func writesOnlyHandler() func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			if len(runClaims) == 0 || len(args) == 0 {
				return next(ctx, args)
			}
			refuse := func(format string, a ...any) error {
				countLimitStop(ctx)
				fmt.Fprintf(interp.HandlerCtx(ctx).Stderr, "bashy: %s: not run: this run may write %s, and %s\n", args[0], allowed(runClaims), fmt.Sprintf(format, a...))
				return interp.ExitStatus(capDeniedStatus)
			}
			tell := nextTell()
			if child, ok := claimedChild(ctx, args, tell); ok {
				err := next(ctx, child)
				if toldRefused(tell) {
					countLimitStop(ctx)
				}
				return err
			}
			dir, call := safeHandlerDir(ctx), args
			native := func(p string) string { return pathconv.ToOS(dir, pathconv.JoinAbs(dir, p)) }
			git, isGit := ownGit(dir, args)
			r := readerFor(ctx)
			r.limit, r.uncapped = true, true
			if isGit {
				call = slices.Concat(args[:2], []string{gitNeverExternal}, git)
				if self := bashySelfPath(); self != "" {
					call[0] = self // not another bashy that PATH names first
				}
			}
			if onlyReads(r.effects(args, 0, false)) {
				return next(ctx, call)
			}
			if args[0] == "find" && inProcess(args[0]) && !r.startsAnother(args[0]) && findReadExec(args, r) {
				return next(ctx, args)
			}
			var targets []writeTarget
			var ok bool
			switch {
			case isGit:
				if targets, ok = gitTargets(git, native); !ok || !gitPlain(ctx) {
					return refuse("bashy cannot tell what this git call writes; use a plainer form of git")
				}
				args = append([]string{"git"}, git...)
			case strings.ContainsAny(args[0], `/\`) || !inProcess(args[0]) || r.startsAnother(args[0]):
				if args[0] == "git" {
					return refuse("bashy cannot tell what this program writes; it can for its own: bashy git")
				}
				return refuse("bashy cannot tell what this program writes")
			default:
				targets, ok = writeTargets(args, native)
			}
			if !ok {
				return refuse("bashy cannot tell from this call what it writes; use a plainer form, or redirect with >")
			}
			temp := "/tmp" // what mktemp takes without the variable
			if v := interp.HandlerCtx(ctx).Env.Get("TMPDIR"); v.IsSet() && v.Exported && v.String() != "" {
				temp = v.String()
			} else if runtime.GOOS == "windows" {
				temp = os.TempDir()
			}
			for _, t := range targets {
				if c, out := t.outside(runClaims, dir, temp); out {
					countLimitStop(ctx)
					what := strings.ReplaceAll(strings.Replace(t.path, tempFolder, "$TMPDIR", 1), newName, "")
					if isGit {
						what = gitName(git, dir, t.path)
					}
					fmt.Fprintf(interp.HandlerCtx(ctx).Stderr, "bashy: %s: %s: not changed: this run may write %s\n", args[0], what, c)
					return interp.ExitStatus(capDeniedStatus)
				}
			}
			return next(ctx, call)
		}
	}
}

// The system's awk reads some programs differently from the parser used here:
// `print A ? B : C > F` is a redirection for one and a comparison for the
// other, gawk loads files with @, and a slash may stand inside [...], which can
// hide a pipe. A program that has one of these keeps the refusal.
var (
	awkDialects = regexp.MustCompile(`@|system|ARGV|ENVIRON|\[\^?\]?[^\]]*/|(^|[^|])\|([^|]|$)`)
	awkPrints   = regexp.MustCompile(`print`)
)

// findReadExec is a run-time exception for find actions that only start
// system readers. The ordinary effect reader has already had the first say.
func findReadExec(argv []string, r effectReader) bool {
	plain := []string{"find"}
	actions := 0
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-delete" || strings.HasPrefix(a, "-files0-from") || strings.HasPrefix(a, "-fprint") || a == "-fls":
			return false
		case a == "-exec" || a == "-execdir" || a == "-ok" || a == "-okdir":
			start := i + 1
			for i++; i < len(argv) && argv[i] != ";" && !(argv[i] == "+" && i > start && argv[i-1] == "{}"); i++ {
			}
			if start < len(argv) && argv[start] == "awk" && (len(argv) < 2 || strings.HasPrefix(argv[1], "-")) {
				return false // a found name beginning with - can become an awk option
			}
			if i == len(argv) || !findSystemReader(argv[start:i], r) {
				return false
			}
			actions++
		default:
			plain = append(plain, a)
		}
	}
	return actions > 0 && onlyReads(r.effects(plain, 0, false))
}

// find invokes the system's program, even when bashy has a tool of that name.
// The listed programs cannot write a file through a file name or option.
func findSystemReader(argv []string, r effectReader) bool {
	if len(argv) == 0 || strings.ContainsAny(argv[0], `/\\{}`) || r.startsAnother(argv[0]) || r.changed(loaderNames) {
		return false
	}
	switch argv[0] {
	case "grep", "cat", "head", "tail", "wc", "test", "[", "cmp", "ls", "stat", "echo", "printf", "basename", "dirname", "cksum", "cut", "tr", "nl", "od", "du", "df", "readlink", "pwd", "true", "false":
		return systemReads(argv)
	case "awk":
		programAt := 1
		for programAt < len(argv) {
			a := argv[programAt]
			if a == "-F" || a == "-v" {
				programAt += 2
			} else if a == "--" {
				programAt++
				break
			} else if strings.HasPrefix(a, "-F") || strings.HasPrefix(a, "-v") {
				programAt++
			} else {
				break
			}
		}
		if programAt >= len(argv) || strings.Contains(argv[programAt], "{}") || !slices.ContainsFunc(argv[programAt+1:], func(a string) bool { return strings.Contains(a, "{}") }) {
			return false // no found operand means no reason to add an exception
		}
		args := slices.Clone(argv[1:])
		for i, a := range args {
			if strings.Contains(a, "{}") {
				if i+1 <= programAt || a != "{}" {
					return false // a found name must not become program text or an option
				}
				args[i] = "file"
			}
		}
		source, ok := awkProgram(args)
		if !ok || awkDialects.MatchString(source) || awkPrints.MatchString(source) && strings.Contains(source, ">") || r.changed([]string{"GAWK_PERSIST_FILE"}) {
			return false
		}
		if _, err := parser.ParseProgram([]byte(source), &parser.ParserConfig{RegexCompiler: anyRegex{}}); err != nil {
			return false // a different system awk might accept what goawk cannot parse
		}
		return onlyReads(awkEffects(args))
	}
	return false
}

// plainSettings are the names after -o that change nothing about the limit.
var plainSettings = []string{"pipefail", "errexit", "nounset", "xtrace", "noglob"}

// claimedChild returns the call that starts a shell script under the same
// claims, if args starts one: `bash FILE`, `sh -c TEXT`, `./FILE`.
func claimedChild(ctx context.Context, args []string, tell string) ([]string, bool) {
	self := bashySelfPath()
	if self == "" {
		return nil, false
	}
	dir, name, rest := safeHandlerDir(ctx), normalizeCommandName(baseName(args[0])), args[1:]
	var opts []string
	script, shebang := false, []string(nil)
	if strings.ContainsAny(args[0], `/\`) {
		script, shebang = startsShell(dir, args[0])
		if as := interp.HandlerCtx(ctx).ExecAs; as != "" && !strings.ContainsAny(as, `/\`) && slices.Contains([]string{"sh", "bash", "bashy"}, name) {
			script = false // called by its name: a shell, whatever starts it
		}
	}
	switch {
	case ownBinary(dir, args[0]) && strings.ContainsAny(args[0], `/\`), name == "bashy" && !strings.ContainsAny(args[0], `/\`):
		if at := underClaim(rest); at > 0 {
			// The command runs in a shell under the same claims, whatever it is.
			child, ok := claimedChild(ctx, append([]string{"bash", "-c", `"$@"`, "bashy"}, rest[at:]...), tell)
			return slices.Concat([]string{self}, rest[:at], child), ok
		}
		if len(rest) == 0 || !strings.HasPrefix(rest[0], "-") && !namesShellScript(dir, rest[0]) {
			return nil, false // a verb of bashy
		}
	case name == "sh" && !script:
		opts = []string{"--posix"}
	case name == "bash" && !script:
	case script:
		if fi, err := os.Stat(pathconv.ToOS(dir, pathconv.JoinAbs(dir, args[0]))); err != nil || fi.Mode()&0o111 == 0 {
			return nil, false
		}
		if len(shebang) > 0 && shebang[0] == "sh" {
			opts = []string{"--posix"}
		}
		if len(shebang) > 1 {
			rest = append(slices.Clone(shebang[1:]), args...)
		} else {
			rest = args
		}
	default:
		return nil, false
	}
	operand, text, ok := scriptOperand(rest)
	if !ok {
		return nil, false
	}
	if text && len(rest) == operand+1 && name != "bashy" && !script {
		called := args[0]
		if as := interp.HandlerCtx(ctx).ExecAs; as != "" {
			called = as // args[0] is where the shell remembers it to be
		}
		rest = append(slices.Clone(rest), called) // $0 is the name it was called by
	}
	told := slices.Clone(runClaims)
	told[0].Tell = tell
	claims, err := json.Marshal(told)
	if err != nil {
		return nil, false
	}
	return slices.Concat([]string{self}, opts, []string{"--writes-only=" + string(claims)}, rest), true
}

// underClaim returns where the command begins in `claim NAME [--wait D] --
// COMMAND`, and 0 for any other call.
func underClaim(args []string) int {
	dash := slices.Index(args, "--")
	if dash < 2 || dash+1 == len(args) || args[0] != "claim" {
		return 0
	}
	names := 0
	for i := 1; i < dash; i++ {
		switch a := args[i]; {
		case slices.Contains([]string{"--wait", "--intent", "--story", "--kind"}, a) && i+1 < dash:
			i++
		case strings.HasPrefix(a, "--wait="), strings.HasPrefix(a, "--intent="), strings.HasPrefix(a, "--story="), strings.HasPrefix(a, "--kind="):
		case strings.HasPrefix(a, "-"):
			return 0
		default:
			names++
		}
	}
	if names != 1 {
		return 0
	}
	return dash + 1
}

// scriptOperand finds, in the arguments of a shell, its script file or the text
// after -c, and is not ok where an option says something about the grammar or
// the limit that is not known here.
func scriptOperand(args []string) (at int, text, ok bool) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case !strings.HasPrefix(a, "-"):
			return i, text, true
		case a == "--":
			return i + 1, text, true
		case a == "--bashsharp", a == "--posix":
		case len(a) > 1 && strings.HasSuffix(a, "o") && strings.Trim(a[1:len(a)-1], "euxvf") == "" && i+1 < len(args) && slices.Contains(plainSettings, args[i+1]):
			i++
		case strings.Trim(a[1:], "euxvfnc") == "":
			text = text || strings.Contains(a, "c")
		default:
			return 0, false, false
		}
	}
	return len(args), text, true
}

// onlyParsed reports whether the options of a shell, which scriptOperand knows,
// have it read the script without running it (-n).
func onlyParsed(opts []string) (parsed bool) {
	named := "" // the -o or +o whose name comes next
	for _, a := range opts {
		if named != "" {
			if a == "noexec" {
				parsed = named == "-"
			}
			named = ""
			continue
		}
		if len(a) < 2 || a[0] != '-' && a[0] != '+' || strings.HasPrefix(a, "--") {
			continue
		}
		if strings.Contains(a[1:], "n") {
			parsed = a[0] == '-'
		}
		if strings.Contains(a[1:], "o") {
			named = a[:1]
		}
	}
	return parsed
}

// startsShell reports whether the system would run the file with a bash or sh,
// and the shell and options that its first line names.
func startsShell(dir, file string) (is bool, shebang []string) {
	path := pathconv.ToOS(dir, pathconv.JoinAbs(dir, file))
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, nil
	}
	defer f.Close()
	head := make([]byte, 256)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if slices.Contains(head, 0) {
		return false, nil
	}
	first, _, _ := strings.Cut(string(head), "\n")
	if !strings.HasPrefix(first, "#!") {
		return true, nil
	}
	words := strings.Fields(first[2:])
	if len(words) > 1 && baseName(words[0]) == "env" {
		words = words[1:]
		if words[0] == "-S" {
			words = words[1:]
		}
	}
	if len(words) == 0 {
		return false, nil
	}
	words[0] = baseName(words[0])
	return slices.Contains([]string{"sh", "bash", "bashy"}, words[0]), words
}

func namesShellScript(dir, file string) bool {
	is, _ := startsShell(dir, file)
	return is
}

// countLimitStop records a refused step in every scope around it.
func countLimitStop(ctx context.Context) {
	tellRefused() // now: a signal can end this process before its last lines
	s, _ := ctx.Value(limitStopsKey{}).(*limitStops)
	if s == nil {
		s = &scriptLimitStops
	}
	for ; s != nil; s = s.parent {
		s.n.Add(1)
	}
}

// startWritesOnly sets the claims of this process before the shell starts. It
// ends the process when a claim cannot be read or the script contradicts it.
func startWritesOnly() {
	file, source, mode, parsed := startLimits(nil)
	if parsed {
		return
	}
	if code := takeTurn(file, scriptSource, os.Stderr); code != 0 {
		recordRefusedScript(source, mode)
		EndWritesOnly()
		FinishScript(code)
		os.Exit(code)
	}
}

// CheckScriptLimits applies the execution preflight to the bytes already
// collected by --check. It never takes a turn or starts a runner.
func CheckScriptLimits(in front.GoSourceInput) {
	if len(in.Files) == 1 {
		startLimits(&in.Files[0])
	}
}

// startLimits returns the script, and whether it is only read and not run.
func startLimits(checked *front.GoSourceFile) (file string, source []byte, mode front.BashPPResolution, parsed bool) {
	stop := func(code int, format string, a ...any) {
		if code == capDeniedStatus && reportsToParent() {
			fmt.Fprintf(os.Stderr, "bashy: "+format+"; nothing was run.\n", a...)
		} else {
			fmt.Fprintf(os.Stderr, "bashy: "+format+"; NOT COMPLETE, nothing was run. Report this; do not run its steps another way.\n", a...)
		}
		if code == capDeniedStatus {
			countLimitStop(context.Background())
			tellRefused()
		}
		EndWritesOnly()
		if !parsed && !flagOn("n") {
			recordRefusedScript(source, mode)
		}
		FinishScript(code)
		os.Exit(code)
	}
	dir, err := os.Getwd()
	if !flagGiven("c") && !flagOn("s") && flag.NArg() > 0 {
		file = flag.Arg(0)
	}
	var readable bool
	if checked != nil {
		file, source, readable, parsed = checked.Name, checked.Data, true, true
	} else {
		path := pathconv.ToOS(dir, pathconv.JoinAbs(dir, file))
		source, readable = readScript(path)
	}
	mode = startDialect(file)
	if !parsed && len(startArgs) > 0 {
		if at := slices.Index(startArgs[1:], file); file != "" && at >= 0 {
			parsed = onlyParsed(startArgs[1 : at+1])
		}
	}
	if name, found := strings.CutPrefix(os.Getenv(bodyNameEnv), file+":"); found && file != "" {
		bodyName = name
		os.Unsetenv(bodyNameEnv)
	}
	if flagGiven("writes-only") {
		if list := *writesOnlyFlag; strings.HasPrefix(list, "[") {
			if err := json.Unmarshal([]byte(list), &runClaims); err != nil || len(runClaims) == 0 {
				stop(2, "--writes-only: cannot be read")
			}
			inheritedClaims = len(runClaims)
		} else {
			c, perr := parseClaim(list, dir)
			if err = errors.Join(err, perr); err != nil {
				stop(2, "--writes-only: %v", err)
			}
			runClaims = append(runClaims, c)
		}
	}
	if file != "" && readable {
		if mode.Enabled && mode.Source != front.BashPPSourceBinaryDefault {
			if text, found := headerClaim(source, turnLine); found {
				scriptSource = source
				if err == nil {
					scriptTurn, err = parseTurn(text, dir)
				}
				if err == nil && headerCount(source, turnLine) > 1 {
					err = errors.New("the line stands there twice; a script has one turn")
				}
				if err != nil {
					stop(2, "%s: One at a time: %v", shownScript(file), err)
				}
			}
		}
		if list, found := headerClaim(source, claimLine); found {
			c, perr := parseClaim(list, dir)
			if err = errors.Join(err, perr); err != nil {
				stop(2, "%s: Writes only: %v", shownScript(file), err)
			}
			runClaims = append(runClaims, c)
		}
		if _, short := headerClaim(source, shortClaimLine); short && len(runClaims) == 0 && mode.Enabled && mode.Source != front.BashPPSourceBinaryDefault {
			fmt.Fprintf(os.Stderr, "bashy: %s: \"# writes:\" sets no limit; \"# Writes only: FILES\" does\n", shownScript(file))
		}
		if len(runClaims) > 0 || scriptTurn != nil || atLine.Match(source) {
			f, msg := parseScript(shownScript(file), source, mode)
			if msg == "" {
				msg = unusedChecks(shownScript(file), f)
			}
			if msg != "" {
				stop(2, "%s", msg)
			}
			scriptChecks.declare(file, f)
		} else if atWord.Match(source) {
			if f, err := syntax.NewParser(mode.ParserOptions(syntax.LangBash)...).Parse(bytes.NewReader(source), ""); err == nil {
				scriptChecks.declare(file, f)
			}
		}
	}
	if len(runClaims) == 0 {
		return file, source, mode, parsed
	}
	judged := runClaims
	if parsed {
		judged = runClaims[inheritedClaims:] // it breaks no claim of others, and its own can be judged
	}
	if file != "" && readable && len(judged) > 0 {
		if code, msg := contradiction(judged, dir, file, source, mode); msg != "" {
			stop(code, "%s", msg)
		}
	}
	if checked != nil {
		return
	}
	tmp, err := filepath.Abs(os.TempDir())
	if err == nil {
		tmp, err = realPath(tmp, true)
	}
	if err != nil {
		stop(1, "no folder for temporary files: %v", err)
	}
	if slices.ContainsFunc(runClaims, func(c writeClaim) bool { return c.Temp == tmp }) {
		for i := range runClaims { // the temporary folder of the run that started this one
			runClaims[i].Temp = tmp
		}
		return file, source, mode, parsed
	}
	// The script has a folder in it; what is beside that folder is bashy's.
	if ownTemp, err = os.MkdirTemp(tmp, "bashy-run-"); err != nil {
		stop(1, "no folder for temporary files: %v", err)
	}
	tmp = filepath.Join(ownTemp, "tmp")
	if err = os.Mkdir(tmp, 0o700); err != nil {
		stop(1, "no folder for temporary files: %v", err)
	}
	os.Setenv("TMPDIR", tmp)
	for i := range runClaims {
		runClaims[i].Temp = tmp
	}
	return file, source, mode, parsed
}

// readScript reads a script that can be read twice: a pipe can not.
func readScript(path string) ([]byte, bool) {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	source, err := os.ReadFile(path)
	return source, err == nil
}

// startArgs are the arguments that this process was started with: the shell
// takes some of them away as it reads them.
var startArgs []string

// StartArgs keeps the arguments and returns them with --writes-only LIST
// written as one word, since not every reader of options knows that it has a
// value.
func StartArgs(args []string) []string {
	args = slices.Clone(args)
	for i := 1; i+1 < len(args) && strings.HasPrefix(args[i], "-") && args[i] != "-c" && args[i] != "--"; i++ {
		if args[i] == "--writes-only" {
			args[i] += "=" + args[i+1]
			args = slices.Delete(args, i+1, i+2)
		}
	}
	startArgs = slices.Clone(args)
	return args
}

// startDialect is the grammar that the shell will read the script with.
func startDialect(file string) front.BashPPResolution {
	_, correct := os.LookupEnv("POSIXLY_CORRECT")
	_, pedantic := os.LookupEnv("POSIX_PEDANTIC")
	posix := flagOn("posix") || correct || pedantic || slices.Contains(strings.Split(os.Getenv("SHELLOPTS"), ":"), "posix")
	mode, err := front.ResolveBashPP(front.BashPPSelector{Binary: front.BashPPBinaryBashy, Args: startArgs, LookupEnv: os.LookupEnv, Filename: file, Posix: posix})
	if err != nil {
		return front.BashPPResolution{Posix: posix}
	}
	return mode
}

// ownTemp is the folder for temporary files that this process made.
var ownTemp string

// EndWritesOnly removes the temporary files of a run held to a claim, and gives
// back the turn of a script that takes turns.
func EndWritesOnly() {
	defer giveTurnBack()
	// A shell that ended early could not pass on what its own children told.
	if len(runClaims) > 0 && scriptLimitStops.n.Load() == 0 && toldRefused(tellBase()) {
		countLimitStop(context.Background())
	}
	if ownTemp == "" || os.RemoveAll(ownTemp) == nil {
		return
	}
	// The script may have closed a folder of its own to itself.
	_ = filepath.WalkDir(ownTemp, func(path string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(path, 0o700) // before it is read
		}
		return nil
	})
	if err := os.RemoveAll(ownTemp); err != nil {
		fmt.Fprintf(os.Stderr, "\nbashy: temporary files of this run are left: %v\n", err)
	}
}

func reportsToParent() bool {
	return inheritedClaims > 0 && runClaims[0].Tell != ""
}

// tellRefused says to the run that started this one that a step was refused: the
// exit status alone does not tell. The file is outside every claim, and one that
// is there already is left alone.
func tellRefused() {
	if reportsToParent() {
		if f, err := os.OpenFile(runClaims[0].Tell, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
			f.Close()
		}
	}
}

var tells atomic.Int64

// tellBase begins the name of the file of every child, and of theirs: the file
// that this run was given, or else one beside its own temporary folder. All
// runs under one claim so tell in one folder, where each finds what any run
// below it was refused, also when a shell between them is gone.
func tellBase() string {
	if reportsToParent() {
		return runClaims[0].Tell
	}
	if ownTemp == "" {
		return ""
	}
	return filepath.Join(ownTemp, "refused")
}

// nextTell names the file for one child.
func nextTell() string {
	base := tellBase()
	if base == "" {
		return ""
	}
	return fmt.Sprintf("%s-%d", base, tells.Add(1))
}

// toldRefused reports whether the run with this file, or one below it, was
// refused a step.
func toldRefused(tell string) bool {
	if tell == "" {
		return false
	}
	files, _ := os.ReadDir(filepath.Dir(tell))
	name := filepath.Base(tell)
	return slices.ContainsFunc(files, func(f fs.DirEntry) bool { return f.Name() == name || strings.HasPrefix(f.Name(), name+"-") })
}

// writesOnlyReceipt ends a script that kept to its claim.
func writesOnlyReceipt() string {
	if len(runClaims) == inheritedClaims {
		return "" // the script that started this one says it
	}
	still := ""
	if scriptChecks.jobsRun() {
		still = "; a background job still runs, held to it as well"
	}
	return fmt.Sprintf("bashy: the limit held: this run could write %s%s\n", allowed(runClaims), still)
}
