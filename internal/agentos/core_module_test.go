package agentos

import (
	"os/exec"
	"sort"
	"strings"
	"testing"
)

// coreModule is the bashy core (Sprint 749): the core verbs and the shell
// builtin table. It may depend only on the standard library, the Bash#
// binary's module graph and the one listed exception below, so a change or
// pin bump in any other package never rebuilds it or invalidates its cache.
const coreModule = "github.com/qiangli/yoke/pkg/core"

// coreAllowedExtra is the owner-approved exception (Sprint 749 D1).
var coreAllowedExtra = []string{"gopkg.in/yaml.v3"}

// bshEntryImports are the non-standard packages the Bash# binary's main
// (bashsharp cmd/bsh/main.go) imports. cmd/bsh is its own module, which
// bashy does not require, so the allowed set is the import closure of these
// packages at bashy's pinned versions: exactly what bsh links.
var bshEntryImports = []string{
	"github.com/bashsharp/bashsharp/cli",
	"github.com/bashsharp/bashsharp/transpile",
	"github.com/qiangli/bash/interp",
	"github.com/qiangli/bash/interp/ownedexec",
	"github.com/qiangli/coreutils/cmds/all",
	"github.com/qiangli/coreutils/multicall",
	"github.com/qiangli/coreutils/pkg/schedule",
	"github.com/qiangli/coreutils/shell",
	"github.com/qiangli/coreutils/tool",
}

// TestCoreModuleWithinBashSharpGraph pins the command-kinds feature
// core-module-boundary: every module the core's packages import is the core
// itself, a module the Bash# binary (bashsharp cmd/bsh) already links, or a
// listed exception. The allowed set is derived at test time from the
// packages bsh's main imports, never as a list of modules.
func TestCoreModuleWithinBashSharpGraph(t *testing.T) {
	allowed := map[string]bool{coreModule: true}
	for m := range listDepModules(t, bshEntryImports...) {
		allowed[m] = true
	}
	for _, m := range coreAllowedExtra {
		allowed[m] = true
	}
	deps := listDepModules(t, coreModule+"/...")
	if _, ok := deps[coreModule]; !ok {
		t.Fatalf("go list found no packages of %s; is it required by bashy's go.mod?", coreModule)
	}
	var bad []string
	for m, pkgs := range deps {
		if !allowed[m] {
			bad = append(bad, m+" (imported as "+strings.Join(pkgs, ", ")+")")
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("the core depends on modules outside the Bash# graph:\n  %s", strings.Join(bad, "\n  "))
	}
}

// listDepModules returns the non-standard modules in the import closure of
// patterns, each with the packages that belong to it.
func listDepModules(t *testing.T, patterns ...string) map[string][]string {
	t.Helper()
	args := append([]string{"list", "-deps",
		"-f", "{{if not .Standard}}{{with .Module}}{{.Path}}{{end}}\t{{.ImportPath}}{{end}}"}, patterns...)
	out, err := exec.Command("go", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps %s: %v\n%s", strings.Join(patterns, " "), err, out)
	}
	mods := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		mod, pkg, ok := strings.Cut(line, "\t")
		if !ok || mod == "" {
			continue
		}
		mods[mod] = append(mods[mod], pkg)
	}
	return mods
}
