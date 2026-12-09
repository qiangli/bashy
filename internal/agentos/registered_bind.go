package agentos

import (
	"slices"
	"strings"

	"github.com/qiangli/bash/interp"
)

// bindRegisteredFrontDoor binds `bashy NAME args…` against the command's
// declared schema, with two front-door allowances the engine binder lacks
// (todo 63ee9295; the engine stays at its frozen baseline):
//
//   - -h, --help and --help=X before "--" reach the command unbound when the
//     schema declares no help flag itself: every tool answers its own help.
//   - a declared flag may be repeated (`--asset a --asset b`). The first
//     occurrence binds as before; every extra value is checked by the same
//     engine binder against that one flag and kept, in order, right after
//     the first.
//
// The in-shell path (`NAME args…` inside bashy) still uses the engine binder
// alone.
func bindRegisteredFrontDoor(name string, schema *interp.CommandSchema, args []string) ([]string, error) {
	argv := append([]string{name}, args...)
	if schema == nil {
		return interp.BindCommandSchema(name, schema, argv)
	}
	if registeredHelpRequested(schema, args) {
		return argv, nil
	}
	first, extras := splitRepeatedFlags(schema, args)
	bound, err := interp.BindCommandSchema(name, schema, append([]string{name}, first...))
	if err != nil || len(extras) == 0 {
		return bound, err
	}
	for _, flag := range schema.Flags {
		values := extras[flag.Name]
		if len(values) == 0 {
			continue
		}
		one := flag
		one.Required, one.Default = false, ""
		var add []string
		for _, v := range values {
			b, err := interp.BindCommandSchema(name, &interp.CommandSchema{Flags: []interp.CommandFlag{one}}, []string{name, "--" + flag.Name + "=" + v})
			if err != nil {
				return nil, err
			}
			add = append(add, b[1:]...)
		}
		at := slices.IndexFunc(bound, func(s string) bool { return strings.HasPrefix(s, "--"+flag.Name+"=") })
		if at < 0 { // unreachable: the first occurrence is bound
			bound = append(bound, add...)
			continue
		}
		bound = slices.Insert(bound, at+1, add...)
	}
	return bound, nil
}

// registeredHelpRequested reports a help flag before "--" that the schema
// does not declare as its own.
func registeredHelpRequested(schema *interp.CommandSchema, args []string) bool {
	for _, f := range schema.Flags {
		if f.Name == "help" || f.Shorthand == "h" {
			return false
		}
	}
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-h" || a == "--help" || strings.HasPrefix(a, "--help=") {
			return true
		}
	}
	return false
}

// splitRepeatedFlags keeps the first occurrence of each declared flag in
// args and returns the later occurrences' values per flag name. Tokens it
// does not recognise are left for the engine binder to judge.
func splitRepeatedFlags(schema *interp.CommandSchema, args []string) ([]string, map[string][]string) {
	long := map[string]interp.CommandFlag{}
	short := map[string]interp.CommandFlag{}
	for _, f := range schema.Flags {
		long[f.Name] = f
		if f.Shorthand != "" {
			short[f.Shorthand] = f
		}
	}
	seen := map[string]bool{}
	var extras map[string][]string
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			out = append(out, args[i:]...)
			break
		}
		var flag interp.CommandFlag
		var ok bool
		var rest string
		switch {
		case strings.HasPrefix(a, "--") && len(a) > 2:
			rest = a[2:]
			n, _, _ := strings.Cut(rest, "=")
			flag, ok = long[n]
		case strings.HasPrefix(a, "-") && len(a) > 1:
			rest = a[1:]
			n, _, _ := strings.Cut(rest, "=")
			flag, ok = short[n]
		}
		if !ok {
			out = append(out, a)
			continue
		}
		_, value, hasValue := strings.Cut(rest, "=")
		tokens := []string{a}
		if !hasValue {
			if flag.Type == "bool" {
				value = "true"
			} else if i+1 < len(args) {
				value = args[i+1]
				tokens = append(tokens, value)
			} else {
				out = append(out, a) // missing value: the engine reports it
				continue
			}
		}
		i += len(tokens) - 1
		if !seen[flag.Name] {
			seen[flag.Name] = true
			out = append(out, tokens...)
			continue
		}
		if extras == nil {
			extras = map[string][]string{}
		}
		extras[flag.Name] = append(extras[flag.Name], value)
	}
	return out, extras
}
