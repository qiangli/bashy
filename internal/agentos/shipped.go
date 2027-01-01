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
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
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
	shippedAsked map[string]shippedTool // known, but only set up when asked for
)

// shippedOutReasons reads the "out" lines of examples-scope.txt: the names a
// new computer does not get by itself, and why.
func shippedOutReasons() map[string]string {
	out := map[string]string{}
	data, _ := fs.ReadFile(adapterembed.FS, "examples-scope.txt")
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if f := strings.SplitN(line, "|", 3); len(f) == 3 && f[1] == "out" && !strings.HasPrefix(line, "#") {
			out[f[0]] = f[2]
		}
	}
	return out
}

// shippedOnRequest answers a name that is not set up on first use: why, and
// the command that sets it up. A registered one never gets here.
func shippedOnRequest(name string) (string, bool) {
	if certProfile() {
		return "", false
	}
	shippedTools()
	t, ok := shippedAsked[name]
	if !ok {
		return "", false
	}
	setup := shippedSetupCommand(t, "")
	if t.Kind == shippedDefault {
		setup = "bashy bashy-defaults apply --only " + name
	}
	return fmt.Sprintf("bashy: %s is not set up on this computer: %s, so bashy does not set it up by itself.\n  to set it up: %s\n",
		name, shippedOutReasons()[name], setup), true
}

// externalExampleIndex reads the generated examples-index.txt embedded from
// the pinned dhnt/examples register.sh files. There is no hand-kept list.
func externalExampleIndex() map[string]shippedTool {
	out := map[string]shippedTool{}
	data, err := fs.ReadFile(adapterembed.FS, "examples-index.txt")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, src, ok := strings.Cut(line, "|")
		if !ok || name == "" || src == "" {
			continue
		}
		out[name] = shippedTool{Name: name, Kind: shippedRegister, Source: src}
	}
	return out
}

// shippedTools returns the index, built once from the embedded sources.
// Precedence on a name two sources claim: adapter, then default, then
// register — the order the front door itself consults them.
func shippedTools() map[string]shippedTool {
	shippedOnce.Do(func() {
		idx := map[string]shippedTool{}
		for n, t := range externalExampleIndex() {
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
		shippedAsked = map[string]shippedTool{}
		for n := range shippedOutReasons() {
			if t, ok := idx[n]; ok && t.Kind != shippedAdapter {
				shippedAsked[n] = t
				delete(idx, n)
			}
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

// registerScriptNames extracts the names a register.sh registers through
// `commands add`. Delegates to layout.RegisterScriptNames so sync.go and
// shipped.go share one parser.
func registerScriptNames(data []byte) []string {
	return layout.RegisterScriptNames(data)
}

// registerScriptNamesWith delegates to layout.RegisterScriptNamesWith.
func registerScriptNamesWith(data []byte, siblings map[string][]byte) []string {
	return layout.RegisterScriptNamesWith(data, siblings)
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
		return "bashy " + scriptArg(filepath.Join(checkout, filepath.FromSlash(t.Source)))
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
		cmd = exec.Command(self, scriptArg(filepath.Join(checkout, filepath.FromSlash(t.Source))))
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

// slashScriptPath is the spelling of a shipped script's path that bashy is
// started with, on a system whose path separator is sep. A script finds its
// own folder from BASH_SOURCE or $0 by cutting at "/", so a path written with
// backslashes leaves it working in the current folder.
func slashScriptPath(p string, sep rune) string {
	if sep == '/' {
		return p
	}
	return strings.ReplaceAll(p, string(sep), "/")
}

// scriptArg is slashScriptPath for this system.
func scriptArg(p string) string { return slashScriptPath(p, filepath.Separator) }
