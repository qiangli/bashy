// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/qiangli/bash/interp"
	outgit "github.com/qiangli/yoke/git"
)

// Under a claim, bashy's own git may run where its arguments show what it
// writes: the records of the repository, which the claim names as .git, and the
// files that the call names. It runs no hook, filter or helper program. A form
// that changes files it does not name needs a claim on the whole folder.

// gitReads are the verbs that only read, whatever their arguments: options that
// write a file or start a program are refused for all verbs.
var gitReads = []string{"status", "log", "diff", "show", "rev-parse", "rev-list", "ls-files", "ls-tree", "merge-base", "blame",
	"grep", "cat-file", "for-each-ref", "show-ref", "describe", "diff-tree", "diff-index", "diff-files", "check-ignore", "cherry", "version"}

// gitSettings are the settings given by -c that lead git to no other place.
var gitSettings = regexp.MustCompile(`(?i)^(user\.(name|email)|commit\.gpgsign=(false|0|no)$|color\.|advice\.|core\.quotepath|init\.defaultbranch|gc\.auto|log\.|status\.)`)

var gitElsewhere = regexp.MustCompile(`(?im)^\s*(\[[^\]]*\]\s*)?worktree\s*=|^\s*\[include`)

// ownGit returns the arguments after git, if args runs bashy's own git: by its
// name in a script, a function that calls this program.
func ownGit(dir string, args []string) ([]string, bool) {
	own := normalizeCommandName(baseName(args[0])) == "bashy" && (!strings.ContainsAny(args[0], `/\`) || ownBinary(dir, args[0])) ||
		strings.ContainsAny(args[0], `/\`) && ownBinary(dir, args[0])
	if !own || len(args) < 3 || args[1] != "git" {
		return nil, false
	}
	return args[2:], true
}

// gitPlain reports whether no setting of the environment leads git elsewhere.
func gitPlain(ctx context.Context, configRead bool) bool {
	env := interp.HandlerCtx(ctx).Env
	// A host hook can export its index to children. Config queries do not use it.
	if v := env.Get("GIT_INDEX_FILE"); !configRead && v.IsSet() && v.String() != "" {
		return false
	}
	for _, name := range []string{outgit.HostFallbackEnv, "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE"} {
		if v := env.Get(name); v.IsSet() && v.String() != "" {
			return false
		}
	}
	settings, err := outgit.EnvironmentConfig(func(key string) (string, bool) { v := env.Get(key); return v.String(), v.IsSet() })
	if err != nil {
		return false
	}
	for k, v := range settings {
		if !gitSettings.MatchString(k + "=" + v) {
			return false
		}
	}
	return true
}

// gitTargets returns what a call of git writes; args begin after the name git.
func gitTargets(args []string, native func(string) string) (targets []writeTarget, ok bool) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch {
		case args[0] == "-C" && len(args) > 1:
			if args[1] == "" {
				args = args[2:]
				continue
			}
			prev, from := native, args[1]
			native = func(p string) string { return prev(inFolder(from, p)) }
			args = args[2:]
		case args[0] == "-c" && len(args) > 1 && gitSettings.MatchString(args[1]):
			args = args[2:]
		case args[0] == "--no-pager", args[0] == "-P", args[0] == "--no-optional-locks", args[0] == "--literal-pathspecs":
			args = args[1:]
		default:
			return nil, false
		}
	}
	if len(args) == 0 {
		return nil, false
	}
	verb, rest := args[0], args[1:]
	for _, a := range rest {
		if a == "--" {
			break
		}
		name, _, _ := strings.Cut(a, "=")
		if slices.Contains([]string{"--external", "--output", "--ext-diff", "--textconv", "--open-files-in-pager", "--filters", "--template", "--separate-git-dir"}, name) ||
			verb == "grep" && strings.HasPrefix(a, "-O") {
			return nil, false
		}
	}
	first := ""
	if len(rest) > 0 {
		first = rest[0]
	}
	switch {
	case slices.Contains(gitReads, verb),
		verb == "branch" && (len(rest) == 0 || slices.Contains([]string{"--show-current", "--list", "-l", "-a", "-r", "-v", "-vv", "--contains", "--merged", "--no-merged"}, first)),
		verb == "tag" && (len(rest) == 0 || first == "-l" || first == "--list"),
		verb == "worktree" && first == "list", verb == "stash" && (first == "list" || first == "show"),
		verb == "config" && (first == "--get" || first == "--get-all" || first == "--list" || first == "-l" || first == "get"),
		verb == "remote" && (len(rest) == 0 || first == "-v" || first == "get-url"),
		verb == "symbolic-ref" && !slices.Contains(rest, "-d") && !slices.Contains(rest, "--delete") && operandCount(rest) == 1:
		return nil, true
	}

	add := func(paths ...string) {
		for _, p := range paths {
			targets = append(targets, writeTarget{native(p), false})
		}
	}
	if verb == "init" {
		opts, dirs, ok := options(rest, "q", "b", "quiet", "initial-branch=", "bare")
		if !ok || len(dirs) > 1 {
			return nil, false
		}
		to := append(dirs, ".")[0]
		if _, bare := opts["bare"]; !bare {
			to = inFolder(to, ".git")
		}
		dest := native(to)
		out := []writeTarget{{dest, true}}
		if places, err := realPaths(".", dest, true); err == nil {
			for _, p := range places {
				if _, err := os.Lstat(p); err == nil {
					records, ok := gitRecords(p)
					if !ok {
						return nil, false
					}
					for _, r := range records {
						out = append(out, writeTarget{r, true})
					}
				}
			}
		}
		return out, true
	}
	root, records, ok := gitPlaces(native("."))
	if !ok {
		return nil, false
	}
	for _, r := range records {
		targets = append(targets, writeTarget{r, true})
	}
	// Names with these signs are patterns, which git reads for itself.
	plain := func(paths []string) bool {
		return !slices.ContainsFunc(paths, func(p string) bool { return p == "" || strings.HasPrefix(p, ":") || strings.ContainsAny(p, "*?[") })
	}
	switch verb {
	case "add", "commit", "branch", "tag", "update-ref", "symbolic-ref", "update-index", "hash-object", "write-tree", "commit-tree", "mktree":
		return targets, true
	case "read-tree":
		if !slices.ContainsFunc(rest, func(a string) bool { return strings.HasPrefix(a, "-") }) {
			return targets, true
		}
	case "worktree":
		if first == "prune" {
			return targets, true
		}
		if first != "add" && first != "remove" {
			return nil, false
		}
		_, operands, ok := options(rest[1:], "fqd", "bB", "force", "quiet", "detach", "checkout", "no-checkout")
		if !ok || len(operands) == 0 {
			return nil, false
		}
		add(operands[0])
		return targets, true
	case "reset":
		if !slices.ContainsFunc(rest, func(a string) bool { return a == "--hard" || a == "--merge" || a == "--keep" }) {
			return targets, true
		}
	case "restore":
		opts, paths, ok := options(rest, "qSW", "s", "quiet", "staged", "worktree", "source=")
		if !ok || !plain(paths) {
			return nil, false
		}
		has := func(names ...string) bool {
			return slices.ContainsFunc(names, func(n string) bool { _, given := opts[n]; return given })
		}
		if has("W", "worktree") || !has("S", "staged") {
			add(paths...)
		}
		return targets, true
	case "rm":
		opts, paths, ok := options(rest, "rfq", "", "cached", "force", "quiet")
		if !ok || !plain(paths) {
			return nil, false
		}
		if _, cached := opts["cached"]; !cached {
			add(paths...)
		}
		return targets, true
	case "mv":
		_, paths, ok := options(rest, "fkv", "", "force", "verbose")
		if !ok || !plain(paths) {
			return nil, false
		}
		add(paths...)
		return targets, true
	case "checkout":
		if i := slices.Index(rest, "--"); i >= 0 && i+1 < len(rest) {
			if !plain(rest[i+1:]) {
				return nil, false
			}
			add(rest[i+1:]...)
			return targets, true
		}
	case "switch", "merge", "cherry-pick", "revert", "stash":
	default:
		return nil, false
	}
	return append(targets, writeTarget{root, false}), true
}

func inFolder(dir, p string) string {
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
		return p
	}
	return dir + "/" + p
}

func operandCount(args []string) (n int) {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			n++
		}
	}
	return n
}

// gitPlaces finds the repository that dir is in: its folder, and the places of
// its records, of which a linked worktree has two.
func gitPlaces(dir string) (root string, records []string, ok bool) {
	var err error
	dir, err = outgit.ResolvePath("", dir, false)
	if err != nil {
		return "", nil, false
	}
	for {
		dot := filepath.Join(dir, ".git")
		if _, err := os.Stat(dot); err == nil {
			records, ok = gitRecords(dot)
			return dir, records, ok
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", nil, false
		}
		dir = up
	}
}

// gitRecords follows a .git file to the folders it stands for. It is not ok
// where the settings of the repository put its files elsewhere.
func gitRecords(dot string) (records []string, ok bool) {
	if fi, err := os.Stat(dot); err != nil {
		return nil, false
	} else if !fi.IsDir() {
		text, err := os.ReadFile(dot)
		to, isLink := strings.CutPrefix(strings.TrimSpace(string(text)), "gitdir:")
		if err != nil || !isLink {
			return nil, false
		}
		if to = strings.TrimSpace(to); !filepath.IsAbs(to) {
			to, err = outgit.ResolvePath(filepath.Dir(dot), to, false)
			if err != nil {
				return nil, false
			}
		}
		dot = to
	}
	var err error
	dot, err = outgit.ResolvePath("", dot, false)
	if err != nil {
		return nil, false
	}
	records = []string{dot}
	common := dot
	if text, err := os.ReadFile(filepath.Join(dot, "commondir")); err == nil {
		if common = strings.TrimSpace(string(text)); !filepath.IsAbs(common) {
			common, err = outgit.ResolvePath(dot, common, false)
			if err != nil {
				return nil, false
			}
		}
		records = append(records, common)
	}
	for _, settings := range []string{filepath.Join(common, "config"), filepath.Join(dot, "config.worktree")} {
		if text, err := os.ReadFile(settings); err == nil && gitElsewhere.Match(text) {
			return nil, false
		}
	}
	return records, true
}

// gitName is how a refusal names what git would have changed.
func gitName(args []string, dir, path string) string {
	name, err := filepath.Rel(dir, path)
	if err != nil {
		name = path
	}
	if strings.Contains(filepath.ToSlash(path)+"/", "/.git/") {
		return "git " + strings.Join(args[:min(len(args), 3)], " ") + " writes " + name + ", which the script does not name"
	}
	if name == "." {
		return "git " + strings.Join(args[:min(len(args), 3)], " ") + " may change any file of the folder"
	}
	return name
}
