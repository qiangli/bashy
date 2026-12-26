// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Shipped tools on first use (Sprint 958, story ec184e194b6c).
//
// Every tool bashy ships — an example app with its own register.sh, a
// DEFAULT_COMMANDS row of bashy-defaults, an adapted verb — is runnable by
// name. The adapted verbs always were: adaptedVerbs resolves them before the
// front door gives up. The examples were not: `bashy viewer` on a host where
// nobody had run register.sh or bashy-defaults exited 127, although the tool
// is in this release's source and the binary knows how to set it up.
//
// So, at the last step before the 127, the front door looks NAME up in an
// index of shipped tools. On a hit it says on stderr what it is setting up,
// materializes the release-pinned source under BASHY_HOME the way Go adapters
// do (resolveAdapterScript / adapterSourceFetch), registers the tool with the
// mechanism the tool already has (its register.sh, or `bashy-defaults apply`
// for a DEFAULT_COMMANDS row), and runs the record through
// runRegisteredFrontDoor with the original arguments, stdio and exit status.
//
// Rules this file enforces rather than documents:
//
//   - The index is DERIVED from what is shipped and embedded in the binary:
//     the register.sh files the adapter mirror carries as data, the
//     DEFAULT_COMMANDS table of the embedded bashy-defaults.bsh, and the
//     adaptedVerbs map. There is no hand-kept second list; shipped_test.go
//     fails when the embedded copies drift from the source tree or when a
//     register.sh registers in a shape the parser cannot read.
//   - The user's own registration always wins and is never overwritten: the
//     ring is consulted before this file is reached, and again under the lock
//     right before registering (a record that appears meanwhile wins too).
//   - Only names in the index are ever set up — never the current directory,
//     PATH or the network catalog — so a typed name can never fetch and run
//     an arbitrary package.
//   - Registration runs from the persistent release source under BASHY_HOME,
//     never from a temporary directory, and only what the tool's own
//     mechanism declares: effects and requirements are the tool's; nothing is
//     granted here.
//   - A certification run (VSC_PROFILE=cert) keeps the 127; the plain bash
//     drop-in never wires this dispatch at all.
//   - Setup output goes to stderr only. A failed setup exits non-zero, names
//     the cause and the command that fixes it, and removes a registration the
//     failed setup itself created.
//   - Two first runs at the same time serialize on a per-tool file lock.
//   - A host without `go` still builds and runs Go-backed tools: the setup
//     child and every registered-command run see bashy's managed Go through
//     one PATH shim (withManagedGo), so no shipped script changes.
package agentos

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/src"
)

// shippedKind says which shipped mechanism sets a tool up.
type shippedKind string

const (
	// shippedRegister: an example app's own register.sh (Source is its
	// repository-relative path).
	shippedRegister shippedKind = "register"
	// shippedDefault: a DEFAULT_COMMANDS row; `bashy-defaults apply` is the
	// mechanism (Source is the row's script path).
	shippedDefault shippedKind = "default"
	// shippedAdapter: an adapted verb (Source is folder/entry). Never reaches
	// the fallback — lookupAdaptedVerb dispatches it first — but it IS a
	// shipped tool, so the index carries it and the table test proves it runs.
	shippedAdapter shippedKind = "adapter"
)

// shippedTool is one entry of the index.
type shippedTool struct {
	Name   string
	Kind   shippedKind
	Source string
}

// shippedOperatorOnly names the register.sh files that cannot run unattended
// and why. Their names STAY in the index (the test names each and says why);
// a first use reports the reason and the command that completes the setup
// instead of guessing an argument.
var shippedOperatorOnly = map[string]string{
	"examples/transcribe/adapters/register.sh":  "its register.sh takes the absolute path of a reviewed transcribe adapter executable",
	"examples/transcribe/webm-opus/register.sh": "its register.sh takes the absolute path of a reviewed decoder executable",
}

var (
	shippedOnce  sync.Once
	shippedIndex map[string]shippedTool
)

// externalExampleShipped lists tools that moved to dhnt/examples and do not
// have a row in bundled/defaults/bashy-defaults.bsh. First use fetches the
// release-pinned source (including examples/); offline without it fails with
// the command to retry.
var externalExampleShipped = map[string]shippedTool{
	"table":                {Name: "table", Kind: shippedRegister, Source: "examples/table/register.sh"},
	"site-check":           {Name: "site-check", Kind: shippedRegister, Source: "examples/site-check/register.sh"},
	"sentence-exam":        {Name: "sentence-exam", Kind: shippedRegister, Source: "examples/sentence-exam/sentence-exam.bsh"},
	"transcribe-whisper":   {Name: "transcribe-whisper", Kind: shippedRegister, Source: "examples/transcribe/adapters/register.sh"},
	"transcribe-webm-opus": {Name: "transcribe-webm-opus", Kind: shippedRegister, Source: "examples/transcribe/webm-opus/register.sh"},
}

// shippedTools returns the index, built once from the embedded sources.
// Precedence on a name two sources claim: adapter, then default, then
// register — the order the front door itself consults them.
func shippedTools() map[string]shippedTool {
	shippedOnce.Do(func() {
		idx := map[string]shippedTool{}
		for n, t := range externalExampleShipped {
			idx[n] = t
		}
		for rel, names := range shippedRegisterIndex() {
			for _, n := range names {
				idx[n] = shippedTool{Name: n, Kind: shippedRegister, Source: rel}
			}
		}
		for n, rel := range embeddedDefaultCommands() {
			idx[n] = shippedTool{Name: n, Kind: shippedDefault, Source: layout.ResolveBundledPath(rel)}
		}
		for n, fe := range adaptedVerbs {
			idx[n] = shippedTool{Name: n, Kind: shippedAdapter, Source: fe[0] + "/" + fe[1]}
		}
		shippedIndex = idx
	})
	return shippedIndex
}

// shippedNames returns every indexed name, sorted.
func shippedNames() []string {
	idx := shippedTools()
	out := make([]string, 0, len(idx))
	for n := range idx {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// lookupShippedTool resolves a bare front-door name to a shipped tool the
// fallback may set up. Adapted verbs are excluded here: they never miss.
func lookupShippedTool(name string) (shippedTool, bool) {
	if certProfile() {
		return shippedTool{}, false
	}
	t, ok := shippedTools()[name]
	if !ok || t.Kind == shippedAdapter {
		return shippedTool{}, false
	}
	if t.Kind == shippedRegister {
		// A register.sh whose default name bashy already ships a verb for
		// (`site`) is only ever registered by hand under another name: its
		// `commands add` would be refused, so do not start it.
		if _, reserved := reservedCommandName(name); reserved {
			return shippedTool{}, false
		}
	}
	return t, true
}

// shippedRegisterScripts lists the register.sh files the mirror carries:
// repository-relative slash path → content.
func shippedRegisterScripts() map[string][]byte {
	out := map[string][]byte{}
	for _, root := range []string{"bundled"} {
		_ = fs.WalkDir(adapterembed.FS, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !layout.IsShippedRegisterScript(p) {
				return nil
			}
			if data, rerr := fs.ReadFile(adapterembed.FS, p); rerr == nil {
				out[p] = data
			}
			return nil
		})
	}
	return out
}

// shippedRegisterIndex maps each embedded register.sh to the command names
// it registers (none for a script that registers only an app or a skill).
func shippedRegisterIndex() map[string][]string {
	out := map[string][]string{}
	for rel, data := range shippedRegisterScripts() {
		out[rel] = registerScriptNamesWith(data, shippedEmbeddedSiblings(rel))
	}
	return out
}

// shippedEmbeddedSiblings returns the data files (YAML) the mirror carries
// beside a register.sh, by base name: the companions layout.Companions
// declares for it.
func shippedEmbeddedSiblings(rel string) map[string][]byte {
	out := map[string][]byte{}
	entries, err := fs.ReadDir(adapterembed.FS, path.Dir(rel))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		if data, err := fs.ReadFile(adapterembed.FS, path.Join(path.Dir(rel), e.Name())); err == nil {
			out[e.Name()] = data
		}
	}
	return out
}

// The shapes a shipped register.sh spells `commands add` in. Anything else
// is a parser miss, which shipped_test.go reports by file so a new shape is
// added here rather than silently dropped from the index.
var (
	reCommandsAdd  = regexp.MustCompile(`commands add\s+("?\$\{?[A-Za-z_][A-Za-z0-9_]*\}?"?|[a-z0-9][a-z0-9._-]*)`)
	reLiteralName  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	reDefaultParam = regexp.MustCompile(`(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)=\$\{1:-([a-z0-9][a-z0-9._-]*)\}`)
	reAssignment   = regexp.MustCompile(`(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)=([a-z0-9][a-z0-9._-]*)\s*$`)
	reForSpec      = regexp.MustCompile(`(?s)for spec in ([^;]+);\s*do.*?IFS=: read -r ([A-Za-z_][A-Za-z0-9_]*)`)
	reWrapperFn    = regexp.MustCompile(`(?m)^([a-z_][a-z0-9_]*)\(\)\s*\{\s*\n\s*([A-Za-z_][A-Za-z0-9_]*)=\$1`)
	// VAR=$(reader "$here/LIST.yaml" …) … while IFS=… read -r NAME … done <<< "$VAR"
	reYamlRead = regexp.MustCompile(`(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)=\$\([a-z_]+ "\$here/([a-z0-9_-]+\.yaml)"`)
	reYamlName = regexp.MustCompile(`(?m)^-\s+name:\s*([a-z0-9][a-z0-9._-]*)\s*$`)
)

// registerScriptNames extracts the names a register.sh registers through
// `commands add`. It reads the script statically, so it is portable and
// never runs anything; the shapes are the ones the shipped scripts use.
func registerScriptNames(data []byte) []string {
	return registerScriptNamesWith(data, nil)
}

// registerScriptNamesWith is registerScriptNames with the script's sibling
// data files (name → content) for the shape that reads its names from a
// YAML list beside it.
func registerScriptNamesWith(data []byte, siblings map[string][]byte) []string {
	text := string(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if reLiteralName.MatchString(n) && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, m := range reCommandsAdd.FindAllStringSubmatch(text, -1) {
		tok := m[1]
		if reLiteralName.MatchString(tok) {
			add(tok)
			continue
		}
		variable := strings.Trim(tok, `"${}`)
		for _, n := range resolveRegisterVariable(text, variable, siblings) {
			add(n)
		}
	}
	return names
}

// resolveRegisterVariable finds the literal values a script's variable takes
// before `commands add "$variable"`: a positional default, a plain
// assignment, the first field of each word of a `for spec in …` loop, the
// literal first argument of a wrapper function that assigns it from $1, or
// the `name:` entries of the sibling YAML list a `while read` loop over it
// consumes.
func resolveRegisterVariable(text, variable string, siblings map[string][]byte) []string {
	var out []string
	for _, m := range reDefaultParam.FindAllStringSubmatch(text, -1) {
		if m[1] == variable {
			out = append(out, m[2])
		}
	}
	for _, m := range reAssignment.FindAllStringSubmatch(text, -1) {
		if m[1] == variable {
			out = append(out, m[2])
		}
	}
	for _, m := range reForSpec.FindAllStringSubmatch(text, -1) {
		if m[2] != variable {
			continue
		}
		for _, word := range strings.Fields(m[1]) {
			first, _, _ := strings.Cut(word, ":")
			out = append(out, first)
		}
	}
	for _, m := range reWrapperFn.FindAllStringSubmatch(text, -1) {
		if m[2] != variable {
			continue
		}
		call := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(m[1]) + `\s+([a-z0-9][a-z0-9._-]*)`)
		for _, c := range call.FindAllStringSubmatch(text, -1) {
			out = append(out, c[1])
		}
	}
	if len(out) == 0 {
		// The loop `while … read -r VARIABLE … done <<< "$LIST"` over a list a
		// sibling YAML provides: the names are that YAML's `- name:` entries.
		loop := regexp.MustCompile(`(?s)while IFS=\S* read -r ` + regexp.QuoteMeta(variable) + `\b.*?done <<< "\$([A-Za-z_][A-Za-z0-9_]*)"`)
		for _, l := range loop.FindAllStringSubmatch(text, -1) {
			for _, m := range reYamlRead.FindAllStringSubmatch(text, -1) {
				if m[1] != l[1] {
					continue
				}
				if yaml, ok := siblings[m[2]]; ok {
					for _, y := range reYamlName.FindAllStringSubmatch(string(yaml), -1) {
						out = append(out, y[1])
					}
				}
			}
		}
	}
	return out
}

// Seams: tests replace these so no test reaches the network.
var (
	shippedSourceFetch = func(home string) error { return adapterSourceFetch(home) }
	// shippedCheckout returns the release source checkout that holds rel,
	// fetching it first when it is absent.
	shippedCheckout = shippedCheckoutDefault
)

func shippedCheckoutDefault(home, rel string) (string, error) {
	_ = refreshSrcPinForAdapters(home)
	dir, err := src.ResolveCheckout(home, "bashy")
	if err == nil && isRegularFile(filepath.Join(dir, filepath.FromSlash(rel))) {
		return dir, nil
	}
	if ferr := shippedSourceFetch(home); ferr != nil {
		return "", ferr
	}
	dir, err = src.ResolveCheckout(home, "bashy")
	if err != nil {
		return "", err
	}
	if !isRegularFile(filepath.Join(dir, filepath.FromSlash(rel))) {
		return "", fmt.Errorf("%s is not in this release's source (%s)", rel, dir)
	}
	return dir, nil
}

// shippedMechanismLabel names the mechanism the notice announces.
func shippedMechanismLabel(t shippedTool) string {
	if t.Kind == shippedDefault {
		return "bashy-defaults apply"
	}
	return t.Source
}

// shippedSetupCommand is the command a person runs to finish or redo the
// setup by hand; it is what every failure names.
func shippedSetupCommand(t shippedTool, checkout string) string {
	switch t.Kind {
	case shippedDefault:
		return "bashy-defaults apply"
	default:
		if checkout == "" {
			return "bashy src fetch bashy, then bashy \"$(bashy src path bashy)\"/" + t.Source
		}
		return "bashy " + filepath.Join(checkout, filepath.FromSlash(t.Source))
	}
}

// runShippedTool is the fallback: set the tool up from the release source,
// then run the record exactly as `bashy NAME args…` would have.
func runShippedTool(t shippedTool, args []string) int {
	w := os.Stderr
	home := strings.TrimSpace(src.Home())
	if home == "" {
		fmt.Fprintf(w, "bashy: %s: cannot set it up: no bashy home (set BASHY_HOME)\n", t.Name)
		return 1
	}
	if reason, ok := shippedOperatorOnly[t.Source]; t.Kind == shippedRegister && ok {
		fmt.Fprintf(w, "bashy: %s is shipped with bashy but not registered, and %s.\n  to register it: %s ARG\n",
			t.Name, reason, shippedSetupCommand(t, ""))
		return 1
	}
	fmt.Fprintf(w, "bashy: %s is shipped with bashy but not registered; setting it up from the release source (%s)\n",
		t.Name, shippedMechanismLabel(t))

	checkout, err := shippedCheckout(home, shippedMechanismPath(t))
	if err != nil {
		fmt.Fprintf(w, "bashy: %s: cannot get this release's source: %v\n  to retry: bashy src fetch bashy, then bashy %s\n", t.Name, err, t.Name)
		return 1
	}

	lockKey := t.Name
	if t.Kind == shippedDefault {
		lockKey = "bashy-defaults"
	}
	lock, err := lockfile.AcquireWithin(filepath.Join(home, "shipped", lockKey+".lock"), 10*time.Minute,
		lockfile.Holder{Name: "bashy", Intent: "set up " + t.Name + " on first use"})
	if err != nil {
		fmt.Fprintf(w, "bashy: %s: another setup of it is still running (%v)\n  to retry: bashy %s\n", t.Name, err, t.Name)
		return 1
	}
	record, ok := func() (fleet.Command, bool) {
		defer lock.Release()
		// A record that appeared while this process waited wins, whoever wrote it.
		resetRegisteredIndex()
		if r, ok := registeredLookup(t.Name); ok {
			fmt.Fprintf(w, "bashy: %s: registered meanwhile; running it\n", t.Name)
			return r, true
		}
		if err := shippedRunMechanism(t, checkout, w); err != nil {
			resetRegisteredIndex()
			if _, made := registeredLookup(t.Name); made {
				// Only a record the failed setup itself created is removed:
				// nothing was registered under the lock before it ran.
				_ = registeredCatalog().RemoveCommand(t.Name)
				resetRegisteredIndex()
			}
			fmt.Fprintf(w, "bashy: %s: setup failed: %v\n  to retry by hand: %s\n", t.Name, err, shippedSetupCommand(t, checkout))
			return fleet.Command{}, false
		}
		resetRegisteredIndex()
		r, ok := registeredLookup(t.Name)
		if !ok {
			fmt.Fprintf(w, "bashy: %s: setup finished but %s is still not registered\n  to see why: %s\n", t.Name, t.Name, shippedSetupCommand(t, checkout))
			return fleet.Command{}, false
		}
		return r, true
	}()
	if !ok {
		return 1
	}
	return runRegisteredFrontDoor(record, args)
}

// shippedMechanismPath is the repository-relative file the mechanism needs
// in the checkout: the register.sh, or the row's script for a default.
func shippedMechanismPath(t shippedTool) string {
	return t.Source
}

// shippedRunMechanism runs the tool's own registration from the checkout.
// Everything it prints goes to w (stderr): setup output never reaches the
// tool's stdout. Tests replace it for the default kind.
var shippedRunMechanism = func(t shippedTool, checkout string, w io.Writer) error {
	self := bashySelfPath()
	var cmd *exec.Cmd
	switch t.Kind {
	case shippedDefault:
		cmd = exec.Command(self, "bashy-defaults", "apply")
	default:
		cmd = exec.Command(self, filepath.Join(checkout, filepath.FromSlash(t.Source)))
	}
	cmd.Dir = checkout
	env := appendAdapterEnv(os.Environ(), t.Name, true)
	env = append(stripEnvKey(stripEnvKey(env, "BASHY_BIN"), "BASHY_HINTS"), "BASHY_BIN="+self, "BASHY_HINTS=off")
	cmd.Env = withManagedGo(env)
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("%s exited %d", filepath.Base(cmd.Args[len(cmd.Args)-1]), ee.ExitCode())
		}
		return err
	}
	return nil
}

// withManagedGo makes bashy's managed Go reachable as `go` for a child when
// the host has none on PATH: it appends one shim directory whose `go` execs
// `bashy go`. The shim is the ONE place this is fixed — no shipped script
// changes — and it is a no-op whenever a host go exists. It never shadows a
// host toolchain: the directory goes last.
func withManagedGo(env []string) []string {
	pathValue := ""
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
			pathValue = v
			break
		}
	}
	if lookPathIn("go", pathValue) {
		return env
	}
	dir, err := managedGoShimDir(bashySelfPath())
	if err != nil {
		return env
	}
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
			found = true
			if v == "" {
				kv = k + "=" + dir
			} else {
				kv = k + "=" + v + string(os.PathListSeparator) + dir
			}
		}
		out = append(out, kv)
	}
	if !found {
		out = append(out, "PATH="+dir)
	}
	return out
}

// lookPathIn reports whether an executable NAME is on the given PATH value.
func lookPathIn(name, pathValue string) bool {
	if pathValue == "" {
		return false
	}
	for _, dir := range filepath.SplitList(pathValue) {
		if dir == "" {
			continue
		}
		candidates := []string{filepath.Join(dir, name)}
		if runtime.GOOS == "windows" {
			candidates = append(candidates, filepath.Join(dir, name+".exe"), filepath.Join(dir, name+".cmd"), filepath.Join(dir, name+".bat"))
		}
		for _, c := range candidates {
			if isExecutableFile(c) {
				return true
			}
		}
	}
	return false
}

// managedGoShimDir writes (or refreshes) the shim directory under BASHY_HOME
// and returns it. The shim execs the given bashy by absolute path, so it is
// the running release's Go whatever PATH says.
func managedGoShimDir(self string) (string, error) {
	home := strings.TrimSpace(src.Home())
	if home == "" {
		return "", errors.New("no bashy home")
	}
	// Not $BASHY_HOME/shims: agent sessions put that directory first on PATH,
	// where this shim would hide a go the user installs later.
	dir := filepath.Join(home, "managed-go", "bin")
	if self == "" || !filepath.IsAbs(self) {
		if p, err := exec.LookPath(self); err == nil {
			self = p
		}
	}
	var name string
	var body []byte
	if runtime.GOOS == "windows" {
		name = "go.cmd"
		body = []byte("@echo off\r\n\"" + self + "\" go %*\r\n")
	} else {
		name = "go"
		body = []byte("#!/bin/sh\n# bashy's managed Go for hosts without one; written by bashy, safe to delete.\nexec " + shellQuote(self) + " go \"$@\"\n")
	}
	if _, err := writeEmbeddedCacheFile(filepath.Join(dir, name), body, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// shippedRegisterPathOf returns the register.sh the index derived name from,
// for diagnostics and tests.
func shippedRegisterPathOf(name string) string {
	if t, ok := shippedTools()[name]; ok && t.Kind == shippedRegister {
		return path.Clean(t.Source)
	}
	return ""
}
