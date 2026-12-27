// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bufio"
	"bytes"
	"context"
	"slices"
	"strings"

	"github.com/benhoyt/goawk/parser"
	"github.com/benhoyt/goawk/regex"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// limitEffects is what a limit (@guard, @effects) holds against a command. The
// atlas classifies a command by its name, for the most it can do: find, xargs
// and awk can start any program. A call that starts none, or one the limit
// allows, is not refused for that. The arguments can only show that a call fits
// the limit; when they do not, the classification by name stands.
func limitEffects(ctx context.Context, args []string) []string {
	byName := effectsForCtx(ctx, args)
	if limit, limited := advice.CapFrom(ctx); !limited || len(limit.Exceeded(byName)) == 0 {
		return byName
	}
	if read := argumentsFit(ctx, args); read != nil {
		return read
	}
	return byName
}

// argumentsFit returns what a call does as its arguments show it, if that is
// known and within the limit of the script; otherwise nil.
func argumentsFit(ctx context.Context, args []string) []string {
	limit, limited := advice.CapFrom(ctx)
	if !limited || len(args) == 0 {
		return nil
	}
	r := readerFor(ctx)
	r.limit, r.uncapped = true, true // a program started here does not know the limit
	if read := r.effects(args, 0, false); read != nil && len(limit.Exceeded(read)) == 0 {
		return read
	}
	return nil
}

// hostReaders are programs of the system that bashy has no tool of its own for
// and that only read, whatever their arguments.
var hostReaders = []string{"md5", "shasum", "column", "rev"}

// hostReads reports whether argv starts one of them. shasum is a perl script,
// so a script that changes what perl loads first is not covered.
func (r effectReader) hostReads(name string) bool {
	return slices.Contains(hostReaders, name) && !(name == "shasum" && r.changed([]string{"PERL*"}))
}

// anyRegex takes every regular expression. Which ones awk takes depends on the
// locale, and says nothing about what a program writes.
type anyRegex struct{}

func (anyRegex) Compile(string) (regex.Regexp, error) { return regex.DefaultCompiler().Compile("x") }

// awkEffects reads an awk call by its program: system() and pipes start a
// program, print > FILE writes. It is for the shell's own awk, whose parser
// this is, and answers nil for a program it was not given in full.
func awkEffects(args []string) []string {
	source, ok := awkProgram(args)
	if !ok {
		return nil
	}
	prog, err := parser.ParseProgram([]byte(source), &parser.ParserConfig{RegexCompiler: anyRegex{}})
	if err != nil {
		return []string{atlas.EffRead} // it does not start, and says why
	}
	var code bytes.Buffer
	if prog.Disassemble(&code) != nil {
		return nil
	}
	out := []string{atlas.EffRead}
	lines := bufio.NewScanner(&code)
	lines.Buffer(nil, code.Len()+1)
	for lines.Scan() {
		f := strings.Fields(lines.Text())
		if len(f) > 0 { // the address
			f = f[1:]
		}
		if len(f) < 2 {
			continue
		}
		switch op := f[0]; {
		case op == "CallNative", op == "CallBuiltin" && strings.Contains(strings.ToLower(f[1]), "system"),
			strings.HasPrefix(op, "Getline") && f[1] == "|":
			return nil
		case (op == "Print" || op == "Printf") && len(f) > 2:
			if f[2] != ">" && f[2] != ">>" {
				return nil
			}
			if !slices.Contains(out, atlas.EffWrite) {
				out = append(out, atlas.EffWrite)
			}
		}
	}
	if lines.Err() != nil {
		return nil
	}
	return out
}

// awkProgram returns the program text of an awk call that has it as an operand.
func awkProgram(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", false
		case a == "-F" || a == "-v":
			i++
		case strings.HasPrefix(a, "-F"), strings.HasPrefix(a, "-v"):
		case strings.HasPrefix(a, "-"):
			return "", false
		default:
			return a, true
		}
	}
	return "", false
}
