// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"strings"

	"github.com/qiangli/yoke/pkg/atlas"
)

// sedEffects reads a sed call that prints: options -n, -E, -r, -s, -u and
// scripts of the plain commands. For -i, -f, w, e, r and all it does not know
// it answers nil.
func sedEffects(args []string) []string {
	var scripts []string
	given := false
	i := 0
options:
	for ; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			i++
			break options
		case a == "-e" || a == "-ne" || a == "-Ee" || a == "-nEe" || a == "-re" || a == "-nre":
			if i++; i >= len(args) {
				return nil
			}
			scripts, given = append(scripts, args[i]), true
		case len(a) > 1 && a[0] == '-' && strings.Trim(a[1:], "nErsu") == "":
		case strings.HasPrefix(a, "-"):
			return nil
		default:
			break options
		}
	}
	if !given {
		if i >= len(args) {
			return nil
		}
		scripts = args[i : i+1]
		i++
	}
	for _, a := range args[i:] { // an option may also follow the files
		if len(a) > 1 && a[0] == '-' {
			return nil
		}
	}
	if !sedOnlyPrints(strings.Join(scripts, "\n")) {
		return nil
	}
	return []string{atlas.EffRead}
}

// sedOnlyPrints reports whether every command of a sed script is one that can
// neither name a file nor start a program.
func sedOnlyPrints(s string) bool {
	i := 0
	skip := func(set string) {
		for i < len(s) && strings.IndexByte(set, s[i]) >= 0 {
			i++
		}
	}
	// bracket passes a [...] list. Whether a delimiter or a backslash inside one
	// counts depends on the sed, so a list with either is not understood.
	bracket := func(delim byte) bool {
		if i++; i < len(s) && s[i] == '^' {
			i++
		}
		for first := true; i < len(s); first = false {
			switch {
			case s[i] == delim, s[i] == '\\', s[i] == '\n':
				return false
			case s[i] == ']' && !first:
				return true
			case strings.HasPrefix(s[i:], "[."), strings.HasPrefix(s[i:], "[="):
				return false
			case strings.HasPrefix(s[i:], "[:"):
				n := strings.Index(s[i:], ":]")
				if n < 0 || strings.IndexByte(s[i:i+n], delim) >= 0 {
					return false
				}
				i += n + 2
				continue
			}
			i++
		}
		return false
	}
	// part passes text up to the delimiter, which a backslash escapes.
	part := func(delim byte, pattern bool) bool {
		for ; i < len(s); i++ {
			switch c := s[i]; {
			case c == delim:
				i++
				return true
			case c == '\\':
				if i++; i >= len(s) || s[i] == '\n' {
					return false
				}
			case c == '\n', pattern && c == '[' && !bracket(delim):
				return false
			}
		}
		return false
	}
	address := func() bool {
		if i < len(s) && s[i] == '/' {
			i++
			return part('/', true)
		}
		skip("0123456789$")
		return true
	}
	for {
		skip(" \t\n;{}")
		if i >= len(s) {
			return true
		}
		if s[i] == '#' {
			return false
		}
		if !address() {
			return false
		}
		if skip(" \t"); i < len(s) && s[i] == ',' {
			i++
			if skip(" \t"); !address() {
				return false
			}
		}
		if skip(" \t!"); i >= len(s) {
			return false
		}
		c := s[i]
		i++
		switch c {
		case '{':
			continue
		case 'p', 'P', 'd', 'D', 'q', 'n', 'N', 'g', 'G', 'h', 'H', 'x', '=':
		case 's', 'y':
			if i >= len(s) || s[i] != '/' && s[i] != '|' && s[i] != ',' && s[i] != '#' && s[i] != ':' && s[i] != '@' {
				return false
			}
			delim := s[i]
			i++
			if !part(delim, true) || !part(delim, false) {
				return false
			}
			if c == 's' {
				skip("gpI0123456789")
			}
		default:
			return false
		}
		if skip(" \t"); i < len(s) && strings.IndexByte("\n;}", s[i]) < 0 {
			return false
		}
	}
}
