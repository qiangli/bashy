//go:build windows

package main

import (
	"os"
	"runtime"
	"strings"
)

// respellInheritedPath renames the process's inherited Path to PATH (see
// respellPathEnv). The old spelling is unset first: setting PATH over an
// existing Path keeps the existing name.
func respellInheritedPath() {
	env := os.Environ()
	out, changed := respellPathEnv(runtime.GOOS, env)
	if !changed {
		return
	}
	for _, kv := range env {
		if name, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(name, "PATH") {
			os.Unsetenv(name)
		}
	}
	for _, kv := range out {
		if value, ok := strings.CutPrefix(kv, "PATH="); ok {
			os.Setenv("PATH", value)
			return
		}
	}
}
