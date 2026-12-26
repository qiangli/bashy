package agentos

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/feedback"
	"github.com/qiangli/yoke/pkg/flagwish"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func init() {
	flagwish.Capture = captureFlagWish
}

func captureFlagWish(stderr io.Writer, tool, flag string) {
	feedback.Capture(stderr, tool, []string{flag}, 2, "flag-wish", "unknown flag")
}

// noInputEnv is an externally supplied switch; prompt helpers fail fast while
// it is set. --no-input itself never touches the environment: it raises
// noInputDepth for the duration of the command body only. Piped stdin payloads
// are untouched either way.
const noInputEnv = "BASHY_NO_INPUT"

var noInputDepth atomic.Int32

// normalizeFlagName makes "-" and "_" interchangeable in long flag names.
func normalizeFlagName(_ *pflag.FlagSet, name string) pflag.NormalizedName {
	return pflag.NormalizedName(strings.ReplaceAll(name, "_", "-"))
}

func noInputRequested() bool { return noInputDepth.Load() > 0 || os.Getenv(noInputEnv) != "" }

// OutputFlags is the one binder for the --json/--plain/--quiet triple on
// bashy-owned cobra commands (weave, dag and peers).
type OutputFlags struct{ cmd *cobra.Command }

// BindOutputFlags declares --json, --plain and --quiet on cmd where the
// command does not already own them, and returns the resolver.
func BindOutputFlags(cmd *cobra.Command) *OutputFlags {
	fs := cmd.Flags()
	for _, f := range []struct{ name, usage string }{
		{"json", "Machine-readable JSON output"},
		{"plain", "Plain-text output, no banners"},
		{"quiet", "Suppress non-essential output"},
	} {
		if !ownFlag(cmd, f.name) {
			fs.Bool(f.name, false, f.usage)
		}
	}
	return &OutputFlags{cmd: cmd}
}

// Mode resolves the output mode the way weavecli does.
func (o *OutputFlags) Mode() weavecli.OutputMode {
	boolFlag := func(name string) (set, val bool) {
		f := o.cmd.Flags().Lookup(name)
		if f == nil {
			return false, false
		}
		return f.Changed, f.Value.String() == "true"
	}
	jsonSet, jsonVal := boolFlag("json")
	_, plain := boolFlag("plain")
	_, quiet := boolFlag("quiet")
	return weavecli.ResolveOutputModeEx(jsonSet, jsonVal, plain, quiet)
}

// NormalizeOptionKey maps a YAML or environment key (dry_run, DRY_RUN,
// dryrun, dry-run) to its canonical flag name (dry-run).
func NormalizeOptionKey(key string) string {
	k := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(key)), "_", "-")
	if k == "dryrun" {
		return "dry-run"
	}
	return k
}

// OptionKey is the official YAML/env spelling of a flag name (dry-run -> dry_run).
func OptionKey(flag string) string {
	return strings.ReplaceAll(NormalizeOptionKey(flag), "-", "_")
}

// disableCobraCompletion is the ONE place bashy suppresses cobra's default
// `completion` subcommand. Generated completion scripts are for
// old-fashioned shells; bashy does discovery through its own surface
// (--skill, help --format=mcp, the manifest, hints, and the shell's
// built-in completion from command metadata), so the default command is
// noise on every verb. Cobra adds it at Execute time on the root unless
// told not to, so every in-process root passes through here:
// setCobraArgs for the mounted verbs, and this helper directly at the few
// dispatch sites that set argv without the common-options pass
// (adapt, the engine/obs passthroughs).
func disableCobraCompletion(cmd *cobra.Command) {
	cmd.CompletionOptions.DisableDefaultCmd = true
}

// setCobraArgs is the single chokepoint for bashy-owned cobra verbs: it
// installs the separator normalizer and the engine common options, then sets
// argv. Both are off in the cert profile.
func setCobraArgs(cmd *cobra.Command, args []string) {
	disableCobraCompletion(cmd)
	if certProfile() {
		cmd.SetArgs(args)
		return
	}
	cmd.SetGlobalNormalizationFunc(normalizeFlagName)
	out, err := applyCommonOptions(cmd, args)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "bashy: %v\n", err)
		dispatchExit(2)
		return
	}
	// An unknown flag stays a usage error; its text names the nearest flag,
	// the corrected command and the recorded wish (yoke docs/flag-wishes.md).
	flagwish.Cobra(cmd, out)
	cmd.SetArgs(out)
}

type commonOpts struct {
	explain bool
}

func ownFlag(c *cobra.Command, name string) bool {
	return c.Flags().Lookup(name) != nil || c.PersistentFlags().Lookup(name) != nil || c.InheritedFlags().Lookup(name) != nil
}

func findDeepestSubcommand(root *cobra.Command, args []string) *cobra.Command {
	cur := root
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			break
		}
		if strings.HasPrefix(tok, "-") {
			if strings.HasPrefix(tok, "--") && !strings.Contains(tok, "=") {
				fname := string(normalizeFlagName(nil, tok[2:]))
				if f := cur.Flags().Lookup(fname); f != nil && f.Value.Type() != "bool" {
					i++
					continue
				}
				if f := cur.InheritedFlags().Lookup(fname); f != nil && f.Value.Type() != "bool" {
					i++
					continue
				}
			}
			continue
		}
		var matched *cobra.Command
		for _, sub := range cur.Commands() {
			if sub.Name() == tok || sub.HasAlias(tok) {
				matched = sub
				break
			}
		}
		if matched == nil {
			break
		}
		cur = matched
	}
	return cur
}

// nativeFlagPassthrough lists, per front-door tool, the long flags that
// tool defines itself even though they collide with bashy's common-option
// vocabulary. Such flags must reach the tool unchanged: gh's --json takes
// a field list (not a bool) on its view/list subcommands, and --jq /
// --template shape that output, so refusing or rewriting them breaks the
// documented upstream interface. Generalise by adding a tool entry here,
// never by special-casing a single call site.
var nativeFlagPassthrough = map[string]map[string]bool{
	"gh": {"json": true, "jq": true, "template": true},
	"rg": {"json": true, "null": true},
}

// passthroughFlag reports whether norm is a native flag of the tool named
// by the first element of path (the resolved command path).
func passthroughFlag(path, norm string) bool {
	tool, _, _ := strings.Cut(path, " ")
	flags, ok := nativeFlagPassthrough[tool]
	return ok && flags[norm]
}

// applyCommonOptions strips engine-handled common options from args (a
// command's own flag of the same name always wins) and arranges their
// behaviour on the resolved command. A non-nil error is a native exit 2.
func applyCommonOptions(root *cobra.Command, args []string) ([]string, error) {
	target, _, err := root.Find(args)
	if err != nil || target == nil {
		target = findDeepestSubcommand(root, args)
	}
	path := target.CommandPath()
	var o commonOpts
	noInput := false
	nullFlag := ""
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			out = append(out, args[i:]...)
			break
		}
		if !strings.HasPrefix(a, "--") {
			out = append(out, a)
			continue
		}
		name, val, hasVal := strings.Cut(a[2:], "=")
		norm := string(normalizeFlagName(nil, name))
		switch norm {
		case "explain", "no-input", "json", "fields", "null":
		default:
			out = append(out, a)
			continue
		}
		if ownFlag(target, norm) || passthroughFlag(path, norm) {
			out = append(out, a)
			continue
		}
		switch norm {
		case "explain":
			on := true
			if hasVal {
				b, perr := strconv.ParseBool(val)
				if perr != nil {
					return nil, fmt.Errorf("--explain: invalid value %q", val)
				}
				on = b
			}
			o.explain = on
		case "no-input":
			on := true
			if hasVal {
				b, perr := strconv.ParseBool(val)
				if perr != nil {
					return nil, fmt.Errorf("--no-input: invalid value %q", val)
				}
				on = b
			}
			noInput = on
		case "json":
			if hasVal {
				b, perr := strconv.ParseBool(val)
				if perr != nil {
					return nil, fmt.Errorf("--json: invalid value %q", val)
				}
				if !b {
					continue
				}
			}
			return nil, fmt.Errorf("--json unsupported for %s: %s does not define --json; drop --json, or for a foreign command use 'bashy adapt --json -- %s ...' (see 'bashy adapter list')", path, path, path)
		case "fields":
			if hasVal && val == "" {
				continue
			}
			return nil, fmt.Errorf("--fields unsupported for %s (no native --fields or declared lens parser)", path)
		case "null":
			for _, n := range []string{"zero", "print0"} {
				if target.Flags().Lookup(n) != nil {
					nullFlag = n
					break
				}
			}
			if nullFlag == "" {
				return nil, fmt.Errorf("--null unsupported for %s (no native -z/--zero/--print0)", path)
			}
			out = append(out, "--"+nullFlag)
		}
	}
	if noInput {
		wrapRun(target, func(inner func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
			return func(c *cobra.Command, a []string) error {
				noInputDepth.Add(1)
				defer noInputDepth.Add(-1)
				return inner(c, a)
			}
		})
	}
	installGraphStreams(target)
	if o.explain {
		explainOnly(target)
	}
	return out, nil
}

func wrapRun(c *cobra.Command, wrap func(func(*cobra.Command, []string) error) func(*cobra.Command, []string) error) {
	switch {
	case c.RunE != nil:
		c.RunE = wrap(c.RunE)
	case c.Run != nil:
		run := c.Run
		c.Run = nil
		c.RunE = wrap(func(c *cobra.Command, a []string) error { run(c, a); return nil })
	}
}

// explainOnly replaces the command body (and every hook above it) with a
// description of the parsed argv; flag and operand validation still runs.
func explainOnly(c *cobra.Command) {
	for p := c; p != nil; p = p.Parent() {
		p.PersistentPreRun, p.PersistentPreRunE = nil, nil
		p.PersistentPostRun, p.PersistentPostRunE = nil, nil
	}
	c.PreRun, c.PreRunE, c.PostRun, c.PostRunE = nil, nil, nil, nil
	body := func(c *cobra.Command, args []string) error {
		w := c.OutOrStdout()
		fmt.Fprintf(w, "explain: %s (not executed)\n", c.CommandPath())
		if c.Short != "" {
			fmt.Fprintf(w, "  summary: %s\n", c.Short)
		}
		fmt.Fprintf(w, "  usage: %s\n", c.UseLine())
		if len(args) > 0 {
			fmt.Fprintf(w, "  operands: %s\n", strings.Join(args, " "))
		}
		c.Flags().Visit(func(f *pflag.Flag) {
			fmt.Fprintf(w, "  --%s=%s  %s\n", f.Name, f.Value.String(), f.Usage)
		})
		return nil
	}
	if c.Runnable() {
		c.Run = nil
		c.RunE = body
	}
}
