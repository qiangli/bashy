package agentos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/qiangli/bash/interp"

	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/external/registry"
	"github.com/qiangli/yoke/pkg/assetring"
	"github.com/qiangli/yoke/pkg/atlas"
	corefleet "github.com/qiangli/yoke/pkg/core/fleet"
	"github.com/qiangli/yoke/pkg/core/registered"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/telemetry"
	"github.com/qiangli/yoke/pkg/toolcmd"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// The registered-command ring (`bashy commands add`), as bashy consumes it.
//
// A registered command is the operator's own rung in the dispatch ladder —
// builtin → applet → front-door verb → REGISTERED → PATH — and it takes that
// rung in every mode, `--posix` included: resolution is shared, the agentic
// chrome (advisor, learn, audit, reduction) is not. The one exclusion is a
// certification run (VSC_PROFILE=cert), which must measure the host and never
// the operator's ring.
//
// Three rules, each enforced here rather than documented:
//
//   - A registered name may shadow a PATH program (that is the point) but
//     never a command bashy ships. `add` refuses the collision through
//     reservedCommandName, and a ring entry a NEWER bashy has since claimed
//     is reported as shadowed and skipped at dispatch — never silently won.
//   - The rung is innermost, after the coreutils applet handler, so every
//     observing/advising middleware sees argv[0] = the REGISTERED name, and a
//     record can never pre-empt an applet.
//   - The hot path never pays for an empty ring: the index loads lazily on
//     the first builtin/applet miss and is fingerprinted by the ring dirs'
//     mtimes and entry names. Every lookup checks the ring dirs; records
//     are re-read only when their fingerprint changes — no time window, no cache to
//     reason about: `commands add x` followed by `x` in the same shell
//     resolves, and `commands rm x` stops it. A lookup that resolves is
//     about to start a process; checking the small ring directory is noise
//     next to that.

type registeredIndex struct {
	byName   map[string]fleet.Command // canonical name AND every alias
	shadowed map[string]string        // record name → holder that now owns it
	names    []string                 // visible canonical names, sorted
	hidden   []string                 // hidden canonical names, sorted
	fp       string
}

var (
	registeredMu  sync.Mutex
	registeredIdx *registeredIndex
)

// A vendor record (tool:) is checked again when it runs, against the same
// reserved names as `commands add`.
func init() { toolcmd.RecordCatalog = registeredCatalog }

// registeredCatalog is the fleet catalog with bashy's holes filled: the
// command surface (for the collision filter) and the script syntax probe.
func registeredCatalog() *fleet.Catalog {
	return fleet.New(fleet.WithReservedNames(reservedCommandName), fleet.WithCommandProbe(scriptSyntaxProbe))
}

// registeredFingerprint includes directory entries because a directory mtime
// alone may not change promptly after add/rm on Windows.
func registeredFingerprint(cat *fleet.Catalog) string {
	var b strings.Builder
	for _, d := range cat.CommandDirs() {
		fi, err := os.Stat(d)
		if err != nil {
			b.WriteString(d + ":-;")
			continue
		}
		fmt.Fprintf(&b, "%s:%d;", d, fi.ModTime().UnixNano())
		entries, err := os.ReadDir(d)
		if err != nil {
			fmt.Fprintf(&b, "error:%q;", err)
			continue
		}
		for _, entry := range entries { // os.ReadDir sorts by name.
			fmt.Fprintf(&b, "%q;", entry.Name())
		}
	}
	return b.String()
}

func loadRegistered(cat *fleet.Catalog, fp string) *registeredIndex {
	idx := &registeredIndex{byName: map[string]fleet.Command{}, shadowed: cat.CommandShadows(), fp: fp}
	cmds, _ := cat.Commands()
	for _, r := range cmds {
		if _, taken := idx.shadowed[r.Name]; taken {
			continue // reported by `commands list`/`verify`, never dispatched
		}
		if r.Mode() == "" {
			continue // a broken record is reported by the CRUD verbs, not run
		}
		r = hostRegisteredMode(r, registeredWindows)
		for _, n := range r.Names() {
			idx.byName[n] = r
		}
		if r.Hidden {
			idx.hidden = append(idx.hidden, r.Name)
		} else {
			idx.names = append(idx.names, r.Name)
		}
	}
	sort.Strings(idx.names)
	sort.Strings(idx.hidden)
	return idx
}

// registeredIndexFor returns the cached index, reloading when the ring
// changed. fresh=true re-stats the ring dirs now (every lookup and every
// listing/CRUD path do); fresh=false returns whatever is cached.
func registeredIndexFor(fresh bool) *registeredIndex {
	registeredMu.Lock()
	defer registeredMu.Unlock()
	if registeredIdx != nil && !fresh {
		return registeredIdx
	}
	cat := registeredCatalog()
	fp := registeredFingerprint(cat)
	if registeredIdx != nil && registeredIdx.fp == fp {
		return registeredIdx
	}
	registeredIdx = loadRegistered(cat, fp)
	return registeredIdx
}

// resetRegisteredIndex drops the cache (tests; and the CRUD verbs after a write).
func resetRegisteredIndex() {
	registeredMu.Lock()
	registeredIdx = nil
	registeredMu.Unlock()
}

// registeredLookup resolves a registered command by name or alias, against
// the ring as it is on disk right now (see registeredIndexFor).
func registeredLookup(name string) (fleet.Command, bool) {
	return registeredRuntime().Lookup(name)
}

// TodayAlias resolves a first-page alias only when no script or personal
// command has that name. CLI and capped dispatch share this precedence.
func TodayAlias(name string) bool {
	if name != "brief" && name != "Today" {
		return false
	}
	if _, err := os.Stat(name); err == nil {
		return false
	}
	_, registered := registeredLookup(name)
	return !registered
}

// registeredNames returns the visible registered command names, sorted.
func registeredNames() []string {
	if certProfile() {
		return nil
	}
	return append([]string(nil), registeredIndexFor(true).names...)
}

// registeredHiddenNames returns the hidden registered command names, sorted.
func registeredHiddenNames() []string {
	if certProfile() {
		return nil
	}
	return append([]string(nil), registeredIndexFor(true).hidden...)
}

// registeredShadowed reports the ring entries this bashy now ships a command
// for: record name → holder.
func registeredShadowed() map[string]string {
	out := map[string]string{}
	for k, v := range registeredIndexFor(true).shadowed {
		out[k] = v
	}
	return out
}

// certProfile reports a POSIX certification run (VSC_PROFILE=cert): the one
// mode that must measure the host and never the operator's ring — the same
// override output reduction honours.
func certProfile() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("VSC_PROFILE")), "cert")
}

// dispatchOnlyNames are front-door words the dispatch switch owns without an
// atlas or shim entry.
var dispatchOnlyNames = []string{"help", "serve", "steward", "conductor", "jobs", "fg", "bg", "kill", "login", "mirror"}

// reservedCommandName is the collision filter: does name already resolve to
// something bashy SHIPS, and what. It reads the static surfaces only —
// never the catalog that includes the ring itself — so the ring cannot
// reserve names from itself. The holder's class is what the refusal prints.
func reservedCommandName(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if interp.IsBuiltin(name) {
		return "bash builtin", true
	}
	if t := tool.Lookup(name); t != nil {
		if e, ok := atlas.Lookup(name); ok {
			return atlas.OriginLabel(e.Origin) + " applet", true
		}
		return "coreutils applet", true
	}
	for _, list := range [][]string{alwaysShimVerbs, directFrontDoorVerbs, agentModeShimVerbs, hiddenFrontDoorVerbs, curatedHiddenVerbs, {"docker", "sandbox"}, dispatchOnlyNames} {
		if slices.Contains(list, name) {
			return "yoke command (bashy " + name + ")", true
		}
	}
	if slices.Contains(registry.Names(), name) {
		return "bin-managed external (bashy " + name + ")", true
	}
	// A steerable tool session (`bashy <tool>`, toolshortcut.go): the ring
	// resolves before the shortcut, so a record here would silently swallow
	// it. Refuse by holder instead. (The fleet tools catalog, not the
	// commands ring, so the ring still cannot reserve names from itself.)
	if _, ok := lookupSteerTool(name); ok {
		return "steerable tool session (bashy " + name + ")", true
	}
	// Sprint 781 B10: `apps` was retired as the hidden plural alias of
	// `app` so the apps skill-script can register under it; the shared
	// atlas still carries the old alias row, so exempt it here.
	if name == "apps" {
		return "", false
	}
	if e, ok := atlas.Lookup(name); ok {
		if e.AliasOf != "" {
			return "alias of " + e.AliasOf, true
		}
		return atlas.OriginLabel(e.Origin), true
	}
	if isSkillDocName(name) {
		return "embedded skill", true
	}
	if slices.Contains(fleet.ReservedCommandWords(), name) {
		return "a word bashy commands keeps for itself", true
	}
	return "", false
}

// runRegisteredFrontDoor runs `bashy NAME args…`: the same argv the rung
// builds, as a direct child with inherited stdio and status passthrough —
// the shape every bin-managed external's front door has.
func runRegisteredFrontDoor(rec fleet.Command, args []string) (code int) {
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	ctx, finish := telemetry.BeginInvocation(context.Background(), rec.Name, verb)
	defer func() { finish(code) }()
	bound, err := bindRegisteredFrontDoor(rec.Name, registered.Schema(rec.Args), args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy: %v\n", err)
		return 2
	}
	args = bound[1:]
	rec = healRegisteredScript(rec, os.Stderr)
	if registeredScriptGone(rec) {
		return 127 // said above; --help must not end well either
	}
	delegate, err := nextDelegation(rec.Name)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 126
	}
	if usage, ok := registeredUsage(rec, args); ok {
		if _, err := fmt.Fprintln(os.Stdout, usage); err != nil {
			return 1
		}
		return 0
	}
	argv, err := registeredRuntime().Argv(context.Background(), rec, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy: %s: %v\n", rec.Name, err)
		return 126
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	// A host without go still runs a Go-backed shipped tool (shipped.go).
	cmd.Env = delegate.env(withManagedGo(withTodayStewardDir(append(os.Environ(), rec.Env...), rec.Name)))
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	if parent := carrier.Get("traceparent"); parent != "" {
		cmd.Env = append(cmd.Env, "BASHY_STAGE_TRACEPARENT="+parent)
	}
	if rec.Cwd != "" {
		cmd.Dir = rec.Cwd
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "bashy: %s: %v\n", rec.Name, err)
		return 126
	}
	return 0
}

// registeredUsage is the text a leading --help or -h prints, when HelpArgv
// would only hand it to a second bashy to print (`-c PRINTF NAME TEXT`). The
// front door has the text, so it prints it here: on a command line, an install
// line such as `irm URL | iex` makes Windows Defender refuse to start it.
func registeredUsage(rec fleet.Command, args []string) (string, bool) {
	argv := rec.HelpArgv(bashySelfPath(), args)
	if len(argv) != 6 || argv[2] != "-c" {
		return "", false // not help, or a tool record's `commands show`
	}
	return argv[5], true
}

// scriptSyntaxProbe parses a script body without running it (`bashy -n -c
// BODY NAME`), for `commands verify`.
func scriptSyntaxProbe(rec fleet.Command) (string, bool) {
	if rec.Mode() != atlas.RegisteredScript {
		return "", true
	}
	argv := []string{bashySelfPath()}
	if rec.Dialect == fleet.DialectBash {
		argv = append(argv, "--no-bashpp")
	}
	argv = append(argv, "-n", "-c", rec.Script, rec.Name)
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return msg, false
	}
	return "", true
}

// registeredCommands returns every dispatchable record (fresh read), for
// the listing and diagnostic paths.
func registeredCommands() []fleet.Command {
	if certProfile() {
		return nil
	}
	idx := registeredIndexFor(true)
	seen := map[string]bool{}
	out := make([]fleet.Command, 0, len(idx.names)+len(idx.hidden))
	for _, n := range append(append([]string(nil), idx.names...), idx.hidden...) {
		if r, ok := idx.byName[n]; ok && !seen[r.Name] {
			seen[r.Name] = true
			out = append(out, r)
		}
	}
	return out
}

// registeredStatus is the doctor row for one record, network-free.
func registeredStatus(r fleet.Command) (status, detail string) {
	switch r.Mode() {
	case atlas.RegisteredExec:
		if p, ok := r.Executable(); ok {
			return "ok", "exec: " + p
		}
		return "warn", "exec: " + r.Exec[0] + " is not on PATH"
	case atlas.RegisteredDownload:
		st, detail := externalToolStatus(r.Name)
		return st, "download: " + detail
	case atlas.RegisteredScript:
		return "ok", "script (" + r.Dialect + ")"
	}
	return "warn", "no runnable implementation"
}

// registeredFeatureFields adds the ring-only fields to a one-command report:
// how the record runs, which ring it came from, and where it lives on disk.
func registeredFeatureFields(out map[string]any, name string) {
	rec, ok := registeredLookup(name)
	if !ok {
		return
	}
	out["resolver"] = "bashy-registered"
	out["mode"] = rec.Mode()
	out["ring"] = rec.Ring.String()
	if rec.Ring == assetring.RingLocal {
		if p, err := registeredCatalog().MaterializeCommand(rec.Name); err == nil {
			out["path"] = p
		}
	}
}

func registeredRuntime() registered.Commands {
	return registered.Commands{
		Find: func(name string) (fleet.Command, bool) {
			// `bashy -c SCRIPT` asks for "-c": an option is never a command
			// name, so do not read every record for it at each start.
			if strings.HasPrefix(name, "-") {
				return fleet.Command{}, false
			}
			record, ok := registeredIndexFor(true).byName[name]
			return record, ok
		},
		Installer:     corefleet.InstallCommandFunc(fleet.EnsureCommand),
		SelfPath:      bashySelfPath,
		ShapeArgv:     shapedRegisteredArgv,
		Certification: certProfile,
	}
}

func commandResolverFor(posix bool) interp.CommandResolverFunc {
	return registeredRuntime().Resolver(posix)
}

func registeredResolver(name string) (interp.ResolvedCommand, bool) {
	return registeredRuntime().Resolve(name)
}

func registeredHandler() func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return registeredRuntime().Handler()
}
