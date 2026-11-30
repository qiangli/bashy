package main

import "strings"

// respellPathEnv returns env with an inherited search path named PATH.
//
// Windows spells the variable "Path". The engine reads the name
// case-insensitively from the inherited list, but a non-last pipeline stage
// and an `&` job get a case-sensitive copy of it, where "PATH" then misses
// and every external command is "not found". Naming it PATH before the shell
// starts gives every stage the same lookup.
//
// On goos "windows" the first entry whose name matches PATH in any case
// supplies the value; it is replaced in place by PATH=value and any other
// spelling is dropped. An env whose first match is already PATH, an env
// without one, and every other goos are returned unchanged (changed false).
func respellPathEnv(goos string, env []string) (out []string, changed bool) {
	if goos != "windows" {
		return env, false
	}
	first := -1
	for i, kv := range env {
		if name, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(name, "PATH") {
			if name == "PATH" {
				return env, false
			}
			first = i
			break
		}
	}
	if first < 0 {
		return env, false
	}
	out = make([]string, 0, len(env))
	for i, kv := range env {
		name, value, ok := strings.Cut(kv, "=")
		switch {
		case i == first:
			out = append(out, "PATH="+value)
		case ok && strings.EqualFold(name, "PATH"):
			// a second spelling of the same variable: the first one won
		default:
			out = append(out, kv)
		}
	}
	return out, true
}
