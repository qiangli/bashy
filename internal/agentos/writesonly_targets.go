// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// options splits the arguments of a command into its options and operands. flags are the
// letters that take no value, values those that do; long names an option in
// full, with "=" at its end if it takes a value and "=?" if it may be given one
// after an "=". Anything else is not ok.
func options(args []string, flags, values string, long ...string) (opts map[string]string, operands []string, ok bool) {
	opts = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return opts, append(operands, args[i+1:]...), true
		case strings.HasPrefix(a, "--"):
			name, value, given := strings.Cut(a[2:], "=")
			known := slices.Contains(long, name) && !given || slices.Contains(long, name+"=?")
			if slices.Contains(long, name+"=") {
				if known = true; !given {
					if i++; i >= len(args) {
						return nil, nil, false
					}
					value = args[i]
				}
			}
			if !known {
				return nil, nil, false
			}
			opts[name] = value
		case len(a) > 1 && a[0] == '-':
			for j := 1; j < len(a); j++ {
				c := string(a[j])
				if strings.Contains(flags, c) {
					opts[c] = ""
					continue
				}
				if !strings.Contains(values, c) {
					return nil, nil, false
				}
				value := a[j+1:]
				if value == "" {
					if i++; i >= len(args) {
						return nil, nil, false
					}
					value = args[i]
				}
				opts[c] = value
				break
			}
		default:
			operands = append(operands, a)
		}
	}
	return opts, operands, true
}

// tempFolder stands for the folder that mktemp takes when none is named, known
// only when it runs. No file can have this name.
const tempFolder = "\x00TMPDIR"

// newName marks a name that is chosen only when the command runs.
const newName = "\x00new "

var chmodMode = regexp.MustCompile(`^-[rwxXst]+$`)

// writeTargets returns the paths that a call of one of bashy's own file
// commands changes, or not ok where the arguments do not say. native gives the
// system's spelling of a path, to look at what is there now.
func writeTargets(args []string, native func(string) string) (targets []writeTarget, ok bool) {
	add := func(follow bool, paths ...string) {
		for _, p := range paths {
			targets = append(targets, writeTarget{p, follow})
		}
	}
	name, rest := normalizeCommandName(baseName(args[0])), args[1:]
	switch name {
	case "touch":
		_, files, ok := options(rest, "acmh", "drt", "no-create", "date=", "reference=")
		add(true, files...)
		return targets, ok
	case "tee":
		_, files, ok := options(rest, "ai", "", "append", "ignore-interrupts")
		add(true, files...)
		return targets, ok
	case "truncate":
		_, files, ok := options(rest, "co", "sr", "no-create", "size=", "reference=")
		add(true, files...)
		return targets, ok
	case "mkdir":
		_, dirs, ok := options(rest, "pv", "m", "parents", "verbose", "mode=")
		add(true, dirs...)
		return targets, ok
	case "rmdir":
		_, dirs, ok := options(rest, "v", "", "verbose")
		add(false, dirs...)
		return targets, ok
	case "rm", "unlink":
		_, files, ok := options(rest, "rRfivdI", "", "recursive", "force", "verbose", "dir")
		add(false, files...)
		return targets, ok
	case "chmod":
		var mode []string
		if len(rest) > 0 && chmodMode.MatchString(rest[0]) {
			mode, rest = rest[:1], rest[1:]
		}
		opts, files, ok := options(rest, "Rvfc", "", "recursive", "verbose", "quiet", "silent", "changes", "reference=")
		if _, like := opts["reference"]; mode == nil && !like && len(files) > 0 {
			files = files[1:]
		}
		add(true, files...)
		_, all := opts["R"]
		if _, long := opts["recursive"]; all || long {
			return targets, ok && allInside(files, native) && allInside(files, func(p string) string { return filepath.Clean(native(p)) })
		}
		return targets, ok
	case "mv", "cp", "ln":
		targets, ok = moveTargets(name, rest, native)
		if !ok {
			return targets, false
		}
		// Directory destinations add the source basename. Check both spellings
		// before deciding whether the command writes that child or the entry itself.
		cleanTargets, ok := moveTargets(name, rest, func(p string) string { return filepath.Clean(native(p)) })
		for _, target := range cleanTargets {
			if !slices.Contains(targets, target) {
				targets = append(targets, target)
			}
		}
		return targets, ok
	case "mktemp":
		opts, names, ok := options(rest, "dqut", "p", "directory", "quiet", "dry-run", "tmpdir=", "suffix=")
		if !ok || len(names) > 1 || strings.Contains(opts["suffix"], "/") {
			return nil, false
		}
		at, ok := either(opts, "p", "tmpdir")
		if !ok {
			return nil, false
		}
		if _, there := opts["t"]; there && at == "" {
			at = tempFolder
		}
		template := "tmp.XXXXXXXXXX"
		if len(names) == 1 {
			template = names[0]
		} else if at == "" { // under TMPDIR, which is the run's own unless the script set another
			at = tempFolder
		}
		if at != "" {
			template = at + "/" + template
		}
		// What it makes has a name that nobody knows yet: not the template's,
		// even if a claim or a link has that.
		cut := strings.LastIndex(filepath.ToSlash(template), "/") + 1
		add(false, template[:cut]+newName+template[cut:])
		return targets, true
	case "sort":
		opts, _, ok := options(rest, "bdfghiMnRrVcCmsuz", "koSt", "output=", "reverse", "numeric-sort", "unique", "key=", "field-separator=", "stable", "version-sort", "human-numeric-sort")
		file, one := either(opts, "o", "output")
		add(true, file)
		return targets, ok && one && file != ""
	case "sed":
		return sedTargets(rest)
	case "env": // alone it prints; what it starts is not known here
		return nil, len(rest) == 0
	}
	return nil, false
}

// either returns the value of an option with two names. A call that uses both
// leaves it to the command which one counts, and an empty value may mean
// anything: not ok.
func either(opts map[string]string, short, long string) (value string, ok bool) {
	a, s := opts[short]
	b, l := opts[long]
	return a + b, !(s && l) && (a+b != "" || !s && !l)
}

// moveTargets reads mv, cp and ln: SOURCE DEST, or SOURCES FOLDER.
func moveTargets(name string, rest []string, native func(string) string) (targets []writeTarget, ok bool) {
	isDir := func(p string) bool {
		fi, err := os.Stat(native(p))
		return err == nil && fi.IsDir()
	}
	flags := map[string]string{"mv": "finv", "cp": "afinpPLRrvHd", "ln": "sfinvr"}[name]
	opts, files, ok := options(rest, flags, "t", "force", "verbose", "no-clobber", "recursive", "archive", "symbolic", "target-directory=", "preserve=?", "no-dereference", "dereference")
	into, one := either(opts, "t", "target-directory")
	if ok = ok && one; ok && into != "" {
		if len(files) == 0 || !isDir(into) {
			return nil, false
		}
		files = append(files, into)
	}
	if !ok || len(files) == 0 || len(files) == 1 && name != "ln" {
		return nil, false
	}
	if len(files) == 1 { // ln -s FILE: a link of that name here
		files = append(files, ".")
	}
	sources, dest := files[:len(files)-1], files[len(files)-1]
	has := func(short, long string) bool {
		_, s := opts[short]
		_, l := opts[long]
		return s || l
	}
	if name == "mv" || name == "ln" && !has("s", "symbolic") {
		for _, s := range sources { // it is taken away there, or gets a second name
			targets = append(targets, writeTarget{s, false})
		}
	}
	replaces := name != "cp" // a link at the destination is replaced, not followed
	places := []string{dest}
	if isDir(dest) {
		places = nil
		for _, s := range sources {
			base := filepath.Base(filepath.Clean(s))
			if base == ".." {
				return nil, false
			}
			places = append(places, dest+"/"+base)
		}
	}
	for _, d := range places {
		targets = append(targets, writeTarget{d, !replaces})
	}
	if name == "cp" && (has("r", "recursive") || has("R", "") || has("a", "archive")) {
		return targets, allInside(places, native)
	}
	return targets, true
}

// allInside reports whether no link lies in the folders, and no file with a
// second name, through which a command that goes through them could change
// something elsewhere.
func allInside(paths []string, native func(string) string) bool {
	seen := 0
	for _, p := range paths {
		err := filepath.WalkDir(native(p), func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if seen++; d.Type()&fs.ModeSymlink != 0 || seen > 100000 {
				return fs.ErrInvalid
			}
			if d.Type().IsRegular() {
				if fi, err := d.Info(); err != nil || otherNames(fi) > 1 {
					return fs.ErrInvalid
				}
			}
			return nil
		})
		if err != nil {
			return false
		}
	}
	return true
}

var sedInPlace = regexp.MustCompile(`^-[nErsu]*i`)

// sedTargets reads `sed -i`, with a script that itself writes no file.
func sedTargets(rest []string) (targets []writeTarget, ok bool) {
	suffix, inPlace, scripts := "", false, 0
	var others, files []string
	for i := 0; i < len(rest); i++ {
		switch a := rest[i]; {
		case sedInPlace.MatchString(a):
			flags, rest2, _ := strings.Cut(a[1:], "i")
			if flags != "" {
				others = append(others, "-"+flags)
			}
			suffix, inPlace = rest2, true
			if suffix == "" && i+1 < len(rest) && rest[i+1] == "" {
				i++ // sed -i '' ...: no copy, as macOS writes it
			}
		case a == "--in-place", strings.HasPrefix(a, "--in-place="):
			suffix, inPlace = strings.TrimPrefix(a[len("--in-place"):], "="), true
		case strings.HasPrefix(a, "-e") && len(a) > 2, strings.HasPrefix(a, "--expression="):
			_, code, _ := strings.Cut(a, "=")
			if a[1] == 'e' {
				code = a[2:]
			}
			others, scripts = append(others, "-e", code), scripts+1
		case a == "-e":
			if i++; i >= len(rest) {
				return nil, false
			}
			others, scripts = append(others, "-e", rest[i]), scripts+1
		case a == "-n" || a == "-E" || a == "-r" || a == "-s":
			others = append(others, a)
		case strings.HasPrefix(a, "-"):
			return nil, false
		default:
			files = append(files, a)
		}
	}
	if scripts == 0 && len(files) > 0 {
		others, files = append(others, files[0]), files[1:]
	}
	if !inPlace || len(files) == 0 || strings.ContainsAny(suffix, `/\*`) || !onlyReads(sedEffects(others)) {
		return nil, false
	}
	for _, f := range files {
		targets = append(targets, writeTarget{f, true}, writeTarget{f, false})
		if suffix != "" {
			targets = append(targets, writeTarget{f + suffix, true})
		}
	}
	return targets, true
}
