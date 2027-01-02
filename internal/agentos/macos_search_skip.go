package agentos

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/yoke/pkg/fleet"
	"golang.org/x/term"
)

var (
	searchSkipGOOS      = runtime.GOOS
	macosPrivateFolders = []string{"Desktop", "Documents", "Downloads", "Pictures", "Movies", "Music", "Library"}
	globEscaper         = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)
)

func hasWord(list, w string) bool { return w != "" && strings.Contains(" "+list+" ", " "+w+" ") }

func macosSearchSkipHandler() func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			hc := interp.HandlerCtx(ctx)
			if searchSkipGOOS != "darwin" || len(args) == 0 || hc.DryRun() {
				return next(ctx, args)
			}
			prefix, toolName, toolArgs := args[:0], args[0], args[1:]
			if (strings.TrimSuffix(filepath.Base(toolName), ".exe") == "bashy" || toolName == bashySelfPath()) && len(args) >= 2 {
				prefix, toolName, toolArgs = args[:1], args[1], args[2:]
			}
			if strings.ContainsAny(toolName, `/\`) || !hasWord("find grep rg du ls", toolName) || !isAgentCommandLine(hc, len(prefix) == 1 && toolName == "rg") {
				return next(ctx, args)
			}
			if rewritten, notice := rewriteMacOSSearch(toolName, toolArgs, hc.Dir, hc.Env.Get("HOME").String(), hc.Stdin); notice != "" {
				if hc.Stderr != nil {
					fmt.Fprintln(hc.Stderr, notice)
				}
				args = append(append(slices.Clone(prefix), toolName), rewritten...)
			}
			return next(ctx, args)
		}
	}
}

func isAgentCommandLine(hc interp.HandlerContext, shimmedRG bool) bool {
	desc := func(k string) interp.ValueDescription { d, _ := hc.DescribeValue(k); return d }
	env := func(k string) string { return strings.TrimSpace(hc.Env.Get(k).String()) }
	fn, src := desc("FUNCNAME"), desc("BASH_SOURCE")
	if !((fn.Len == 0 && src.Len == 0) || (shimmedRG && fn.Len == 2 && src.Len == 1)) ||
		strings.Contains(":"+desc("BASHOPTS").Value+":", ":expand_aliases:") || strings.Contains(":"+desc("SHELLOPTS").Value+":", ":posix:") ||
		hc.Env.Get("POSIXLY_CORRECT").Set || hc.Env.Get("POSIX_PEDANTIC").Set || env("VSC_PROFILE") == "cert" {
		return false
	}
	if v := strings.ToLower(env("BASHY_AGENTIC")); v != "" {
		return !hasWord("0 false off no", v)
	}
	a := env("BASHY_AGENT")
	return slices.ContainsFunc(fleet.MarkerEnvs(), func(k string) bool { return env(k) != "" }) ||
		(a != "" && a != "owner") || env("WEAVE_AGENT") != "" || env("BASHY_AGENT_ID") != "" || strings.HasPrefix(env("BASHY_PRINCIPAL"), "dhnt:agent/")
}

func rewriteMacOSSearch(tool string, args []string, cwd, home string, stdin io.Reader) ([]string, string) {
	if searchSkipGOOS != "darwin" || strings.TrimSpace(home) == "" {
		return nil, ""
	}
	cwdAbs, homeAbs := canonMacPath("/", cwd), canonMacPath(canonMacPath("/", cwd), strings.TrimSpace(home))
	rewritten, skipped := rewriteFind(args, cwdAbs, homeAbs)
	if tool != "find" {
		rewritten, skipped = rewriteFlagTool(tool, args, flagSpecs[tool], cwdAbs, homeAbs, stdin)
	}
	if len(skipped) == 0 {
		return nil, ""
	}
	if tool == "find" || tool == "du" {
		return rewritten, fmt.Sprintf("bashy: %s left out macOS private folders (~/%s); name a folder explicitly (e.g. ~/%s) to search it",
			tool, strings.Join(skipped, ", ~/"), skipped[0])
	}
	kind := "files and directories"
	if tool == "grep" {
		kind = "directories"
	}
	return rewritten, fmt.Sprintf("bashy: %s skipped %s named %s anywhere below the search roots; search a specific project folder or path directly by naming it (e.g. ~/proj or ~/%s)",
		tool, kind, strings.Join(skipped, ", "), skipped[0])
}

func canonMacPath(baseDir, p string) string {
	s := path.Clean(filepath.ToSlash(p))
	if !strings.HasPrefix(filepath.ToSlash(p), "/") {
		s = path.Join("/"+strings.TrimPrefix(filepath.ToSlash(baseDir), "/"), filepath.ToSlash(p))
	}
	if s == "/var" || s == "/tmp" || s == "/etc" || strings.HasPrefix(s, "/var/") || strings.HasPrefix(s, "/tmp/") || strings.HasPrefix(s, "/etc/") {
		return "/private" + s
	}
	return s
}

func matchHomeOrRoot(ops []string, cwdAbs, homeAbs string) (pats, skipped []string) {
	if len(ops) == 0 {
		ops = []string{"."}
	}
	abs := make([]string, len(ops))
	for i, op := range ops {
		abs[i] = canonMacPath(cwdAbs, op)
	}
	if !strings.HasPrefix(homeAbs, "/") || homeAbs == "/" || slices.Contains(ops, "-") || (!slices.Contains(abs, homeAbs) && !slices.Contains(abs, "/")) {
		return nil, nil
	}
	for _, name := range macosPrivateFolders {
		if f := path.Join(homeAbs, name); !slices.ContainsFunc(abs, func(a string) bool { return a == f || strings.HasPrefix(a, f+"/") }) {
			skipped = append(skipped, name)
		}
	}
	for i, op := range ops {
		for _, name := range skipped {
			if pat := globEscaper.Replace(strings.TrimSuffix(filepath.ToSlash(op), "/") + "/" + strings.TrimPrefix(path.Join(homeAbs, name), strings.TrimSuffix(abs[i], "/")+"/")); (abs[i] == homeAbs || abs[i] == "/") && !slices.Contains(pats, pat) {
				pats = append(pats, pat)
			}
		}
	}
	return pats, skipped
}

func rewriteFind(args []string, cwdAbs, homeAbs string) ([]string, []string) {
	i := 0
	for i < len(args) && hasWord("-P --agentic --", args[i]) {
		i++
	}
	lead, start := args[:i], i
	for i < len(args) && !strings.HasPrefix(args[i], "-") && !hasWord("( ) ! ,", args[i]) {
		i++
	}
	rawPaths, expr, parens, hasAction := args[start:i], args[i:], 0, false
	for j := 0; j < len(expr); j++ {
		switch t := expr[j]; {
		case t == "(":
			parens++
		case t == ")":
			parens--
		case t == "-print" || t == "-print0":
			hasAction = true
		case hasWord("-maxdepth -name -iname -path -ipath -wholename -type -mtime -atime -ctime -mmin -amin -cmin -newer -size -perm -links -user -group", t) || t == "-mindepth":
			if j++; t == "-mindepth" && (j >= len(expr) || (expr[j] != "0" && expr[j] != "1")) {
				parens = -1
			}
		case t == "-exec":
			hasAction, start = true, j
			for j++; j < len(expr) && expr[j] != ";" && !(expr[j] == "+" && j > start+2 && expr[j-1] == "{}"); j++ {
			}
		case !hasWord("! -not -a -and -o -or -true -false -empty -xdev -prune -quit --agentic", t):
			parens = -1
		}
		if parens < 0 || j >= len(expr) {
			return nil, nil
		}
	}
	pats, skipped := matchHomeOrRoot(rawPaths, cwdAbs, homeAbs)
	if parens != 0 || len(skipped) == 0 {
		return nil, nil
	}
	if len(rawPaths) == 0 {
		rawPaths = []string{"."}
	}
	out := append(append(slices.Clone(lead), rawPaths...), "(", "-path", pats[0])
	for _, pat := range pats[1:] {
		out = append(out, "-o", "-path", pat)
	}
	if len(expr) > 0 {
		expr = append(append([]string{"("}, expr...), ")")
	}
	if !hasAction {
		expr = append(expr, "-print")
	}
	return append(append(out, ")", "-prune", "-o"), expr...), skipped
}

type toolFlagSpec struct{ excl, shortBool, shortArg, longBool, longArg string }

var flagSpecs = map[string]toolFlagSpec{
	"grep": {"--exclude-dir=", "rEFGivwxcloqsnhHaI", "efmABC", "recursive extended-regexp fixed-strings basic-regexp ignore-case invert-match word-regexp line-regexp count files-with-matches files-without-match only-matching quiet silent no-messages line-number no-filename with-filename text color colour agentic", "regexp file max-count before-context after-context context include exclude exclude-dir binary-files label"},
	"rg":   {"--glob=!**/", "iSsFvwxclnNHIoqauUP0bp.", "efgtTmABCdMEjr", "files ignore-case smart-case case-sensitive fixed-strings invert-match word-regexp line-regexp count count-matches files-with-matches files-without-match line-number no-line-number with-filename no-filename only-matching quiet hidden text binary multiline multiline-dotall pcre2 json vimgrep null heading no-heading column no-column no-ignore no-ignore-vcs no-ignore-parent unrestricted one-file-system passthru pretty stats trim byte-offset block-buffered line-buffered include-zero sort-files", "regexp file glob iglob type type-not type-add type-clear max-count max-depth max-filesize after-context before-context context color colors replace threads encoding engine ignore-file path-separator sort sortr max-columns"},
	"du":   {"--exclude=", "aAbkmMclSxvh0sP", "dBtX", "all apparent-size bytes kilobytes megabytes megabytes-short total count-links inodes separate-dirs one-file-system verbose human-readable si null summarize no-dereference time", "max-depth block-size threshold time-style exclude exclude-from"},
	"ls":   {"--ignore=", "RaAhirlGnBFNQbsk1tSvgoCxpfUXqcum", "IwT", "recursive all almost-all human-readable inode reverse long no-group numeric-uid-gid ignore-backups zero file-type classify color colour hyperlink literal quote-name escape hide-control-chars show-control-chars group-directories-first full-time si size kibibytes", "format sort hide ignore indicator-style quoting-style width tabsize time time-style block-size"},
}

func rewriteFlagTool(tool string, args []string, spec toolFlagSpec, cwdAbs, homeAbs string, stdin io.Reader) ([]string, []string) {
	if spec.excl == "" {
		return nil, nil
	}
	rec, hasPat, filesMode, pos := false, false, false, []string(nil)
	for i := 0; i < len(args); i++ {
		if a := args[i]; a == "--" || (tool == "du" && (a == "-" || !strings.HasPrefix(a, "-"))) {
			if a == "--" {
				i++
			}
			pos = append(pos, args[i:]...)
			break
		} else if a == "-" || !strings.HasPrefix(a, "-") {
			pos = append(pos, a)
		} else if strings.HasPrefix(a, "--") {
			name, _, hasEq := strings.Cut(a[2:], "=")
			rec, hasPat, filesMode = rec || name == "recursive", hasPat || name == "regexp" || name == "file", filesMode || name == "files"
			needVal := hasWord(spec.longArg, name)
			if needVal && !hasEq {
				i++
			}
			if (!needVal && !hasWord(spec.longBool, name)) || i >= len(args) {
				return nil, nil
			}
		} else {
			for j := 1; j < len(a); j++ {
				c := a[j]
				rec = rec || (tool == "grep" && c == 'r') || (tool == "ls" && c == 'R')
				hasPat = hasPat || ((tool == "rg" || tool == "grep") && (c == 'e' || c == 'f'))
				if strings.IndexByte(spec.shortArg, c) >= 0 {
					if j+1 >= len(a) {
						i++
					}
					j = len(a)
				} else if !(tool == "grep" && c >= '0' && c <= '9') && strings.IndexByte(spec.shortBool, c) < 0 {
					return nil, nil
				}
			}
			if i >= len(args) {
				return nil, nil
			}
		}
	}
	if takesPat := (tool == "rg" && !hasPat && !filesMode) || (tool == "grep" && !hasPat); ((tool == "grep" || tool == "ls") && !rec) || (takesPat && len(pos) == 0) {
		return nil, nil
	} else if takesPat {
		pos = pos[1:]
	}
	if f, ok := stdin.(*os.File); tool == "rg" && len(pos) == 0 && !filesMode && ok && f != nil && !term.IsTerminal(int(f.Fd())) {
		if st, err := f.Stat(); err == nil && (st.Mode()&(os.ModeNamedPipe|os.ModeSocket) != 0 || st.Mode().IsRegular()) {
			return nil, nil
		}
	}
	pats, skipped := matchHomeOrRoot(pos, cwdAbs, homeAbs)
	if len(skipped) == 0 {
		return nil, nil
	}
	items, prefix := skipped, []string(nil)
	if tool == "du" {
		items = pats
	}
	for _, item := range items {
		prefix = append(prefix, spec.excl+item)
		if tool == "rg" {
			prefix = append(prefix, spec.excl+item+"/**")
		}
	}
	return append(prefix, args...), skipped
}
