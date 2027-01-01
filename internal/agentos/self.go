// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/mod/modfile"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/coreutils/pkg/schedule"
	outgit "github.com/qiangli/yoke/git"
	"github.com/qiangli/yoke/pkg/artifact"
	"github.com/qiangli/yoke/pkg/assetring"
	"github.com/qiangli/yoke/pkg/binmgr"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/src"
)

const bashyReleaseRepo = "qiangli/bashy"

func selfCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "self",
		Short: "Manage bashy's own released binary",
		Long: `bashy self fetches and caches a released bashy binary using the same
download -> checksum -> cache path as bashy's managed external tools.

It does not replace the running executable unless you explicitly install to a
destination path.`,
		SilenceUsage: true,
	}
	cmd.AddCommand(
		selfFetchCmd(),
		selfBuildCmd(),
		selfInstallCmd(),
		selfCheckCmd(),
		selfImageCmd(),
		selfSeedCmd(),
		selfBootstrapCmd(),
		selfSealCmd(),
		selfVerifyCmd(),
		selfStatusCmd(),
		selfExportCmd(),
		selfImportCmd(),
		selfPruneCmd(),
		selfOCICmd(),
		selfFixedPointCmd(), selfRunnerStageCmd(),
		selfRefreshSrcCmd(),
		selfUpdateCmd(),
		selfHealCmd(),
	)
	return cmd
}

func selfCheckCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check the self-contained bashy bootstrap/build path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			checks := collectSelfChecks()
			warns := countDoctorWarnings(checks)
			if asJSON {
				b, _ := json.Marshal(map[string]any{
					"schema_version": "bashy-self-check-v1",
					"checks":         checks,
					"warnings":       warns,
				})
				fmt.Fprintln(cmd.OutOrStdout(), string(b))
				return nil
			}
			printDoctorChecks(cmd.OutOrStdout(), checks, "bashy self check")
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit JSON")
	return cmd
}

func selfFetchCmd() *cobra.Command {
	var version string
	var printURL bool
	cmd := &cobra.Command{
		Use:   "fetch",
		Short: "Download and cache a released bashy binary",
		Long: `Download and cache a released bashy binary.

--print-url prints the release download base for --version instead of
downloading (assets are <base>/<asset>, e.g. <base>/checksums.txt). Scripts
and recipes use it so they never hard-code where bashy is published.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if printURL {
				fmt.Fprintln(cmd.OutOrStdout(), bashyReleaseBaseURL(version))
				return nil
			}
			path, err := ensureBashyRelease(cmd.Context(), version)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), path)
			return nil
		},
	}
	cmd.Flags().StringVar(&version, "version", envOr("BASHY_SELF_VERSION", "latest"), "Release tag to fetch (default latest)")
	cmd.Flags().BoolVar(&printURL, "print-url", false, "Print the release download base URL for --version and exit")
	return cmd
}

// bashyReleaseBaseURL is the download base for a release tag: assets live at
// <base>/<asset>. "latest" (or empty) follows the repository's latest release.
func bashyReleaseBaseURL(version string) string {
	v := strings.TrimSpace(version)
	if v == "" || v == "latest" {
		return "https://github.com/" + bashyReleaseRepo + "/releases/latest/download"
	}
	return "https://github.com/" + bashyReleaseRepo + "/releases/download/" + v
}

// Pinned from the checked checksum module (github.com/dhnt/yoke-hashes v0.1.0).
// An empty value means that this build brings no pack.
var firstPackSHA256 = "3dbbc4f85cd8608d69913e1aab1af19adf08cfb674ac8801b89c5895e0c6f40a"

func installFirstPack(stderr io.Writer) {
	if firstPackSHA256 == "" {
		return
	}
	if err := yokeStore.InstallFirst(firstPackSHA256); err != nil {
		fmt.Fprintf(stderr, "bashy: first yoke pack refused (%q), continuing with built-in commands. Stage the pack and cache its checksums, then run bashy yoke update %s\n", err, fleet.PackFloor)
	}
}

func selfInstallCmd() *cobra.Command {
	var version, dir, seed string
	var source, service, userMode, systemMode, noDefaults, allowDowngrade bool
	cmd := &cobra.Command{Use: "install [path]", Short: "Install bashy, bash, sh, and a dormant outpost", Long: `Install bashy, outpost, bash and sh together. By default, use the four files
beside this executable and the embedded first yoke pack (works offline). --version fetches a verified release.
--dir selects the install directory (default $DHNT_BIN_DIR, else
%LOCALAPPDATA%\outpost on Windows and ~/.local/bin elsewhere); [path] selects
the bashy executable path.
--source preserves the developer-only single-binary build/install workflow.

The default install leaves outpost unconfigured: outpost installed, dormant until ` + "`bashy login`" + `.
--service registers the Outpost supervisor to start at boot. On macOS and Linux
only registration runs through sudo. On Windows, run it as the account that
will run Outpost. Where that account may not register a boot service, --user
starts Outpost at login instead.

On a first install (no source pin yet), the installed bashy sets up the
default Bash# commands and kb pages from its release source pin (bashy src
fetch bashy, then bundled/defaults/bashy-defaults.bsh apply). An upgrade or
reinstall leaves an existing setup alone. Best effort: offline or on failure
the install still succeeds and prints the command to run later.
--no-defaults (or BASHY_SELF_NO_DEFAULTS=1) skips it.`, Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if dir != "" && len(args) > 0 {
			return errors.New("--dir and a target path are mutually exclusive")
		}
		if userMode && systemMode {
			return errors.New("--user and --system are mutually exclusive")
		}
		if (userMode || systemMode) && !service {
			return errors.New("--user and --system require --service")
		}
		if source && service {
			return errors.New("--source builds only bashy; use the paired release to install a service")
		}
		if service {
			// A modified-protected build is never started as a service:
			// guard-rail rewrites may run in the foreground under their
			// approval, but the installed service stays on release
			// provenance until the tree is pristine again.
			if err := serviceSrcGuard(srcProvenance("")); err != nil {
				return err
			}
		}
		if service && selfInstallEUID() == 0 {
			return errors.New("refusing --service as root: a root install writes root-owned files the non-root service user cannot use.\n" +
				"Install as the regular user, then register the service:\n" +
				"  bashy self install --service --user\n" +
				"  or: bashy self install && sudo ~/.local/bin/outpost service install --system --run-as <user>")
		}
		if seed != "" {
			if err := binmgr.ImportSeed(cmd.Context(), seed); err != nil {
				return err
			}
		}
		target := ""
		if len(args) == 1 {
			target = args[0]
		}
		if len(args) == 0 && dir == "" && !source {
			// Default to the standard per-user location rather than "in
			// place": a release extracted to Downloads must not end up running
			// from Downloads.
			d, err := defaultSelfInstallDir()
			if err != nil {
				return err
			}
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
			dir = d
		}
		if dir != "" {
			target = filepath.Join(dir, releaseBinaryName())
		}
		target, err := resolveSelfInstallTarget(target)
		if err != nil {
			return err
		}
		_, targetErr := os.Stat(target)
		fresh := errors.Is(targetErr, os.ErrNotExist)
		if source {
			if !cmd.Flags().Changed("version") {
				version = "dev"
			}
			tmp, err := os.MkdirTemp("", "bashy-self-build-*")
			if err != nil {
				return err
			}
			defer os.RemoveAll(tmp)
			cached := filepath.Join(tmp, releaseBinaryName())
			if err := buildSelfBinary(cmd.Context(), cached, version); err != nil {
				return err
			}
			if err := installExecutable(cached, target); err != nil {
				return err
			}
		} else {
			if filepath.Base(target) != releaseBinaryName() {
				return errors.New("paired install target must be named " + releaseBinaryName() + "; use --dir")
			}
			var members map[string]string
			if !cmd.Flags().Changed("version") && os.Getenv("BASHY_SELF_VERSION") == "" {
				exe, err := os.Executable()
				if err != nil {
					return err
				}
				members, err = adjacentProduct(exe)
				if err != nil {
					return err
				}
			}
			if members == nil {
				tool, err := resolveBashyRelease(cmd.Context(), version)
				if err != nil {
					return err
				}
				members, err = binmgr.EnsureMembers(cmd.Context(), tool, productMemberNames())
				if err != nil {
					return err
				}
			}
			if err := refuseSelfDowngrade(target, members[releaseBinaryName()], allowDowngrade); err != nil {
				return err
			}
			if err := installProduct(cmd.Context(), members, target, cmd.OutOrStdout(), cmd.ErrOrStderr()); err != nil {
				return err
			}
		}
		if fresh && !source {
			installFirstPack(cmd.ErrOrStderr())
		}
		if serviceArgs := selfInstallServiceArgs(service, userMode, systemMode); serviceArgs != nil {
			outpost := filepath.Join(filepath.Dir(target), binmgr.BinaryName("outpost"))
			name, args := selfInstallServiceCommand(runtime.GOOS, outpost, serviceArgs, userMode)
			child := exec.CommandContext(cmd.Context(), name, args...)
			child.Stdin, child.Stdout, child.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
			if err := child.Run(); err != nil {
				return fmt.Errorf("register service: %w", err)
			}
		}
		fmt.Fprint(cmd.OutOrStdout(), selfInstallSummary(target, service))
		if !source && !noDefaults && os.Getenv("BASHY_SELF_NO_DEFAULTS") != "1" {
			selfDefaultsStep(cmd.Context(), target, cmd.OutOrStdout(), cmd.ErrOrStderr(), selfDefaultsTimeout)
		}
		selfInstallWakeup(cmd.Context(), target, fresh, cmd.OutOrStdout())
		return nil
	}}
	cmd.Flags().StringVar(&version, "version", envOr("BASHY_SELF_VERSION", "latest"), "Release tag to fetch instead of using adjacent files")
	cmd.Flags().StringVar(&dir, "dir", "", "Install all product executables into this directory")
	cmd.Flags().StringVar(&seed, "seed", "", "Import a verified offline tool seed before installation")
	cmd.Flags().BoolVar(&source, "source", false, "Build only bashy from the current source checkout")
	cmd.Flags().BoolVar(&service, "service", false, "Register and start the Outpost boot service")
	cmd.Flags().BoolVar(&userMode, "user", false, "Register a per-user service")
	cmd.Flags().BoolVar(&systemMode, "system", false, "Register a system service")
	cmd.Flags().BoolVar(&allowDowngrade, "allow-downgrade", false, "Install even when the installed bashy is newer than the release")
	cmd.Flags().BoolVar(&noDefaults, "no-defaults", false, "Skip setting up the default commands and kb pages from the release source pin")
	return cmd
}

// selfDefaultsTimeout bounds the best-effort defaults step so an install
// never hangs. The step can fetch the source and a Go toolchain, so it leaves
// room for a slow network.
const selfDefaultsTimeout = 15 * time.Minute

var selfProcessTree = resources.ProcessTree // replaced in tests

// selfDefaultsStep runs the defaults step of an install within limit.
func selfDefaultsStep(parent context.Context, bashy string, out, errOut io.Writer, limit time.Duration) {
	fmt.Fprintln(out, "defaults: setting up the default commands and apps; this can take several minutes on a slow connection")
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	selfInstallDefaultsOrWarn(bashy, out, errOut, func(name string, arg ...string) error {
		c := exec.Command(name, arg...)
		c.Env = selfDefaultsEnv(os.Environ(), bashy)
		c.Stdout, c.Stderr = out, errOut
		// A descendant that keeps the output open does not hold up the install.
		c.WaitDelay = limitKillGrace
		if err := c.Start(); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		select {
		case err := <-done:
			if errors.Is(err, exec.ErrWaitDelay) { // it ended well itself
				return nil
			}
			return err
		case <-ctx.Done():
		}
		// The whole tree: a git or go left running would go on writing. Not by a
		// process group of its own, which Ctrl-C in the terminal would not reach.
		sample, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		u, err := selfProcessTree(sample, c.Process.Pid)
		stop()
		tree, rest := u.PIDs, ""
		if err != nil || len(tree) == 0 {
			tree, rest = []int{c.Process.Pid}, "; parts of the setup may still run"
		}
		killLimitTree(c.Process, false, tree, done)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("stopped after the time limit of %s%s", limit, rest)
		}
		return fmt.Errorf("%w%s", ctx.Err(), rest)
	})
}

// selfDefaultsScript is the defaults command inside the bashy source tree.
const selfDefaultsScript = "bundled/defaults/bashy-defaults.bsh"

// selfInstallDefaultsOrWarn runs the defaults step of an install that is
// already in place. Its failure is a warning: an installer that stopped here
// would leave a working bashy off the PATH. The installers read the parts from
// "WARNING defaults: missing: PARTS. bashy is installed and works" on stderr
// and end with them. The repeat command needs no registration:
// `bashy bashy-defaults` runs the embedded script without one.
func selfInstallDefaultsOrWarn(bashy string, out, errOut io.Writer, run func(name string, arg ...string) error) {
	if err := selfInstallDefaults(bashy, out, run); err != nil {
		left := selfDefaultsLeft{"the default commands and apps", selfDefaultsRetry(bashy, runtime.GOOS)}
		errors.As(err, &left)
		fmt.Fprintf(errOut, "WARNING defaults: missing: %s. bashy is installed and works; this is not set up yet. To try again: %s\n", left.parts, left.retry)
	}
}

// selfDefaultsLeft names the parts that could not be set up and the command
// that tries only them again.
type selfDefaultsLeft struct{ parts, retry string }

func (e selfDefaultsLeft) Error() string { return e.parts + " not set up" }

// selfDefaultsRetry is the command that repeats the defaults step, by full
// path: this session may not find bashy by name yet.
func selfDefaultsRetry(bashy, goos string) string {
	return selfDefaultsCommand(goos, bashy, "bashy-defaults", "apply")
}

// selfDefaultsCommand is a command line for a person's terminal; it quotes the
// paths in it.
func selfDefaultsCommand(goos, bashy string, args ...string) string {
	quote, call := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }, ""
	if goos == "windows" {
		quote, call = func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }, "& "
	}
	line := call + quote(bashy)
	for _, arg := range args {
		if strings.Contains(arg, "/") {
			arg = quote(arg)
		}
		line += " " + arg
	}
	return line
}

// selfDefaultsRegistered reports whether defaults were set up before:
// bashy-defaults registers itself last.
var selfDefaultsRegistered = func() bool {
	resetRegisteredIndex()
	_, ok := registeredLookup("bashy-defaults")
	return ok
}

// selfDefaultsIncomplete names the parts whose setup failed, as bashy-defaults
// noted them in the bashy home: "today (app setup), media (registration)".
func selfDefaultsIncomplete(home string) []string {
	b, _ := os.ReadFile(filepath.Join(home, "defaults-incomplete"))
	var names []string
	for _, part := range strings.Split(string(b), ",") {
		if name, _, ok := strings.Cut(strings.TrimSpace(part), " ("); ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// selfDefaultsMissing names the parts of an existing setup that are not there:
// what a setup noted as failed, a registered default whose shipped script is
// gone, and an app of Today or Tasks that was never set up. Releases up to
// rc.63 registered the command although the app failed, and noted nothing. An
// app the person removed still has its checkout; it and every command that runs
// the person's own script are left alone, also when a setup noted them. Today
// without its scheduled push is not all there. It only looks at files.
func selfDefaultsMissing(home, pin string) []string {
	names := selfDefaultsIncomplete(home)
	resetRegisteredIndex()
	apps := fleet.New()
	for name := range embeddedDefaultCommands() {
		rec, ok := registeredLookup(name)
		if !ok {
			continue
		}
		i := registeredScriptIndex(rec.Exec)
		script := ""
		if i >= 0 {
			script = filepath.ToSlash(rec.Exec[i])
		}
		if !strings.HasPrefix(strings.ToLower(script), strings.ToLower(filepath.ToSlash(pin))+"/") && !strings.Contains(script, "/embedded-adapters/") {
			names = slices.DeleteFunc(names, func(n string) bool { return n == name })
			continue
		}
		if slices.Contains(names, name) {
			continue
		}
		missing := !isRegularFile(rec.Exec[i])
		if name == "today" || name == "tasks" {
			app, there := apps.App(name)
			_, flat := os.Lstat(filepath.Join(home, "src", name))
			_, local := os.Lstat(filepath.Join(home, "src", "local", name))
			missing = missing || !there && flat != nil && local != nil || there && name == "today" && !selfTodayScheduled(home, app.Source)
		}
		if missing {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// selfTodayScheduled reports whether the shipped Today app in source has its
// scheduled push, in the store `bashy today install` uses for this home, and
// the service that runs it where that install would turn it on: nobody chose
// before, and no other job would start with it. What cannot be read, and an
// app of the person's own, count as in order.
func selfTodayScheduled(home, source string) bool {
	mod, _ := os.ReadFile(filepath.Join(source, "go.mod"))
	if !strings.HasPrefix(string(mod), "module github.com/qiangli/bashy/examples/today/app\n") {
		return true
	}
	load, own := schedule.LoadJobs, os.Getenv("BASHY_SCHEDULE_STATE") == ""
	if user, _ := os.UserHomeDir(); own && filepath.Clean(home) != filepath.Join(user, ".bashy") {
		load, own = schedule.NewStore(filepath.Join(home, "schedule.json")).LoadJobs, false
	}
	jobs, err := load()
	if err != nil {
		return true
	}
	push, others := false, false
	for _, j := range jobs {
		switch {
		case j == nil:
		case j.Name == "today-push":
			// Before rc.62 the job had no --scheduled: a full push each minute.
			push = push || slices.Contains(j.Command, "--scheduled")
		case j.Name != "today-views" && j.Name != "today-heartbeat":
			others = others || j.Enabled
		}
	}
	unit, ok := fleet.New().Service("schedule")
	return push && (!own || others || !ok || unit.Enabled || unit.Ring != assetring.RingEmbedded)
}

// selfRepairDefaults sets up only the missing parts of an existing setup, from
// the source checkout when it is at this release, else from the copy in this
// bashy. What was repaired gets one plain line; the error names what is left.
func selfRepairDefaults(bashy, home, pin string, missing []string, out io.Writer, run func(name string, arg ...string) error) error {
	args, tail := []string{"bashy-defaults", "apply"}, ""
	lf := func(b []byte) string { return strings.ReplaceAll(string(b), "\r\n", "\n") }
	shipped, _ := fs.ReadFile(adapterembed.FS, selfDefaultsScript)
	if have, err := os.ReadFile(filepath.Join(pin, filepath.FromSlash(selfDefaultsScript))); err != nil || lf(have) != lf(shipped) {
		embedded, err := materializeEmbeddedDefaults()
		if err != nil {
			fmt.Fprintf(out, "defaults: not repaired (%v)\n", err)
			return err
		}
		args, tail = []string{"--bashsharp", filepath.ToSlash(embedded), "apply", "--embedded"}, " --embedded"
	}
	runErr := run(bashy, append(args, "--only", strings.Join(missing, ","))...)
	if runErr != nil {
		fmt.Fprintf(out, "defaults: not repaired (%v)\n", runErr)
	}
	still := selfDefaultsMissing(home, pin)
	var done, failed, labels []string
	for _, name := range missing {
		label := strings.ToUpper(name[:1]) + name[1:]
		if name == "today" {
			label = "Brief"
		}
		if runErr == nil && !slices.Contains(still, name) {
			done = append(done, label)
			continue
		}
		failed, labels = append(failed, name), append(labels, label)
	}
	for _, label := range done {
		fmt.Fprintf(out, "%s was missing and is set up now.\n", label)
	}
	if len(failed) == 0 {
		return nil
	}
	retry := selfDefaultsRetry(bashy, runtime.GOOS)
	if tail != "" {
		retry = selfDefaultsCommand(runtime.GOOS, bashy, "--bashsharp", args[1], "apply")
	}
	return selfDefaultsLeft{strings.Join(labels, ", "), retry + tail + " --only " + strings.Join(failed, ",")}
}

// selfDefaultsHome is the bashy home the defaults are set up in.
func selfDefaultsHome() (string, error) {
	if home := strings.TrimSpace(os.Getenv("BASHY_HOME")); home != "" {
		return home, nil
	}
	h, err := os.UserHomeDir()
	return filepath.Join(h, ".bashy"), err
}

// selfApplyDefaults applies the defaults command in script and checks that it
// set them all up: apply names what failed and still exits 0.
func selfApplyDefaults(bashy, script string, run func(name string, arg ...string) error) error {
	if err := run(bashy, "--bashsharp", scriptArg(script), "apply"); err != nil {
		return err
	}
	home, _ := selfDefaultsHome()
	if !selfDefaultsRegistered() {
		return errors.New("the setup is not complete")
	}
	if names := selfDefaultsIncomplete(home); len(names) > 0 {
		return selfDefaultsLeft{strings.Join(names, ", "), selfDefaultsRetry(bashy, runtime.GOOS)}
	}
	return nil
}

// selfInstallDefaults sets up the default commands and kb pages with the
// freshly installed bashy: prefer its release source pin, then use the
// embedded defaults when the source cannot be fetched. It prints the cause of
// a failure and returns it; selfInstallDefaultsOrWarn says how to repeat.
func selfInstallDefaults(bashy string, out io.Writer, run func(name string, arg ...string) error) error {
	home, err := selfDefaultsHome()
	if err != nil {
		fmt.Fprintf(out, "defaults: skipped (%v)\n", err)
		return fmt.Errorf("defaults: home unavailable: %w; set BASHY_HOME and run bashy-defaults apply", err)
	}
	pin, err := src.CheckoutDestination(home, "bashy")
	if err != nil {
		fmt.Fprintf(out, "source pin: not refreshed (%v); later: bashy self refresh-src\n", err)
		if selfDefaultsRegistered() {
			return nil
		}
		return err
	}
	script := filepath.Join(pin, filepath.FromSlash(selfDefaultsScript))
	// Only a first install sets defaults up. When they are already there (an
	// upgrade, a reinstall), leave the host's setup alone; refreshing is a
	// deliberate `bashy-defaults merge --upgrade`. Of a setup that failed in
	// part, only the missing parts are set up. With nothing missing there is
	// nothing to wait for: the first adapter use moves the checkout to the
	// installed release. Before a setup it is moved here; a checkout that cannot
	// be moved without losing work is left alone and the installed bashy says why.
	_, pinErr := os.Stat(pin)
	registered := selfDefaultsRegistered()
	if registered && len(selfDefaultsMissing(home, pin)) == 0 {
		fmt.Fprint(out, "defaults: already set up; skipped. To take this release's defaults: bashy bashy-defaults merge --upgrade\n")
		return nil
	}
	if pinErr == nil {
		if err := run(bashy, "self", "refresh-src"); err != nil {
			fmt.Fprintf(out, "source pin: not refreshed (%v); later: bashy self refresh-src\n", err)
		}
	}
	if registered {
		// Again: the checkout may have moved, and a script with it.
		return selfRepairDefaults(bashy, home, pin, selfDefaultsMissing(home, pin), out, run)
	}
	if pinErr == nil {
		// The source is there: apply from it.
	} else if err := run(bashy, "src", "fetch", "bashy"); err != nil {
		embedded, embeddedErr := materializeEmbeddedDefaults()
		if embeddedErr != nil {
			fmt.Fprintf(out, "defaults: source fetch failed (%v) and embedded defaults could not be materialized (%v)\n", err, embeddedErr)
			return fmt.Errorf("defaults: source fetch failed: %w; embedded defaults unavailable: %v", err, embeddedErr)
		}
		if applyErr := selfApplyDefaults(bashy, embedded, run); applyErr != nil {
			fmt.Fprintf(out, "defaults: source fetch failed (%v); embedded defaults apply failed (%v)\n", err, applyErr)
			return fmt.Errorf("defaults: embedded apply failed: %w", applyErr)
		}
		return nil
	}
	pin, err = src.ResolveCheckout(home, "bashy")
	if err != nil {
		fmt.Fprintf(out, "defaults: not applied (%v)\n", err)
		return err
	}
	script = filepath.Join(pin, filepath.FromSlash(selfDefaultsScript))
	if _, err := os.Stat(script); err != nil {
		fmt.Fprintln(out, "defaults: this release's source has no defaults command; nothing to set up")
		return errors.New("defaults: source has no defaults command")
	}
	if err := selfApplyDefaults(bashy, script, run); err != nil {
		fmt.Fprintf(out, "defaults: not applied (%v)\n", err)
		return fmt.Errorf("defaults: apply failed: %w", err)
	}
	return nil
}

// selfDefaultsEnv is the environment of the defaults step's child commands.
// bashy-defaults registers commands through a `bashy` it resolves itself;
// without BASHY_DEFAULTS_BASHY_BIN that was the first `bashy` on PATH: none on a
// fresh machine (the install directory is not on PATH yet), or an older copy on
// a host that already has one. Point it at the bashy just installed, unless
// the caller chose one on purpose.
//
// An inherited BASHY_SCRIPT_PATH names the caller's own script (set for an
// adapter, or by `bashy dag`), not bashy-defaults; the script prefers it over
// $0 to find the embedded defaults, so offline installs from inside a bashy
// script failed with "no embedded defaults are available". It is dropped.
func selfDefaultsEnv(env []string, bashy string) []string {
	out := make([]string, 0, len(env)+1)
	chosen := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "BASHY_SCRIPT_PATH=") {
			continue
		}
		if v, ok := strings.CutPrefix(kv, "BASHY_DEFAULTS_BASHY_BIN="); ok && v != "" {
			chosen = true
		}
		out = append(out, kv)
	}
	if chosen {
		return out
	}
	return append(out, "BASHY_DEFAULTS_BASHY_BIN="+bashy)
}

func selfInstallSummary(target string, service bool) string {
	if service {
		return fmt.Sprintf("installed %s\n", target)
	}
	return fmt.Sprintf("installed %s; outpost installed, dormant until `bashy login`\n", target)
}

// selfInstallServiceArgs keeps service registration an explicit opt-in. A nil
// result means the product install must not start or configure outpost.
func selfInstallServiceArgs(service, userMode, systemMode bool) []string {
	if !service {
		return nil
	}
	args := []string{"service", "install"}
	if userMode {
		args = append(args, "--user")
	}
	if systemMode {
		args = append(args, "--system")
	}
	return args
}

func selfInstallServiceCommand(goos, outpost string, args []string, userMode bool) (string, []string) {
	if !userMode && (goos == "darwin" || goos == "linux") {
		return "sudo", append([]string{"--", outpost}, args...)
	}
	return outpost, args
}

// selfInstallEUID is a seam so the root refusal is testable unprivileged.
var selfInstallEUID = os.Geteuid

func selfBuildCmd() *cobra.Command {
	var version, repo string
	var fromLocal bool
	cmd := &cobra.Command{
		Use:   "build [path]",
		Short: "Build bashy from the current source checkout",
		Long: `Build bashy from the current source checkout using this bashy binary's
managed Go toolchain. With no path, writes bin/bashy or bin/bashy.exe.

With --local, build the ` + "`local`" + ` branch tip into the src build cache
($BASHY_HOME/src/.builds/<repo>/<short-local>/) and record a manifest the
run-local dispatcher (` + "`bashy src run`" + `) trusts only while it matches
the live State. --repo selects the source: bashy (this checkout's own local
branch, the default) or a fetched src repo (yoke, coreutils, sh,
filebrowser), whose local tip is applied through a Go replace. A diff that
touches core paths refuses the build.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if fromLocal {
				if len(args) == 1 {
					return fmt.Errorf("--local builds into the src build cache; drop the path argument")
				}
				out, err := runSelfBuildLocal("", repo)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), out)
				return nil
			}
			target := selfBuildDefaultTarget()
			if len(args) == 1 {
				target = args[0]
			}
			target, err := filepath.Abs(target)
			if err != nil {
				return err
			}
			if err := buildSelfBinary(cmd.Context(), target, version); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), target)
			return nil
		},
	}
	cmd.Flags().StringVar(&version, "version", envOr("BASHY_SELF_BUILD_VERSION", "dev"), "Version suffix for the built binary")
	cmd.Flags().BoolVar(&fromLocal, "local", false, "Build the `local` branch tip into the src build cache")
	cmd.Flags().StringVar(&repo, "repo", "bashy", "Source repo for --local: bashy, yoke, coreutils, sh, filebrowser")
	return cmd
}

func selfBuildDefaultTarget() string {
	return filepath.Join("bin", releaseBinaryName())
}

func buildSelfBinary(ctx context.Context, target, version string) error {
	if strings.TrimSpace(version) == "" {
		version = "dev"
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return errors.New("cannot resolve current executable for managed Go build")
	}
	ldflags := "-s -w -X github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-" + version +
		" -X github.com/bashsharp/bashsharp/cli.buildID=" + selfBuildID(ctx)
	if version := selfShellRuntimeStamp(); version != "" {
		ldflags += " -X github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=" + version
	}
	c := newSelfGoBuildCmd(ctx, exe, "", target, ldflags)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}

func selfBuildID(ctx context.Context) string {
	if _, err := os.Stat(".git"); err != nil {
		return ""
	}
	// One door (sprint 252 S252.6): describe stays on the host binary
	// through the door (unrouted); every step keeps the old tolerate-
	// absence shape ("" on any failure, -dirty on any diff complaint).
	gitOut := func(args ...string) (string, bool) {
		out, err := outgit.RunChecked(ctx, "", args)
		if err != nil {
			return "", false
		}
		return strings.TrimSpace(out), true
	}
	if _, ok := gitOut("rev-parse", "--is-inside-work-tree"); !ok {
		return ""
	}
	id, ok := gitOut("describe", "--tags", "--exact-match", "HEAD")
	if !ok {
		id, ok = gitOut("rev-parse", "--short=7", "HEAD")
	}
	if !ok || id == "" {
		return ""
	}
	if _, err := outgit.RunChecked(ctx, "", []string{"diff", "--quiet", "--ignore-submodules", "--"}); err != nil {
		id += "-dirty"
	} else if _, err := outgit.RunChecked(ctx, "", []string{"diff", "--cached", "--quiet", "--ignore-submodules", "--"}); err != nil {
		id += "-dirty"
	}
	return id
}

// selfShellRuntimeStamp is the sh fork version bashy pins in go.mod
// (replace mvdan.cc/sh/v3 => github.com/qiangli/sh/v3 VERSION): the
// transpiler writes it verbatim into a standalone program's go.mod.
func selfShellRuntimeStamp() string {
	data, err := os.ReadFile("go.mod")
	if err != nil {
		return ""
	}
	f, err := modfile.ParseLax("go.mod", data, nil)
	if err != nil {
		return ""
	}
	for _, r := range f.Replace {
		if r.Old.Path == "mvdan.cc/sh/v3" && r.New.Path == "github.com/qiangli/sh/v3" {
			return r.New.Version
		}
	}
	return ""
}

func ensureBashyRelease(ctx context.Context, version string) (string, error) {
	tool, err := resolveBashyRelease(ctx, version)
	if err != nil {
		if artifact.IsSealed("") && !errors.Is(err, artifact.ErrSealedNetworkDenied) {
			return "", fmt.Errorf("%w: %v", artifact.ErrSealedNetworkDenied, err)
		}
		return "", err
	}
	members, err := binmgr.EnsureMembers(ctx, tool, productMemberNames())
	if err != nil {
		if artifact.IsSealed("") && !errors.Is(err, artifact.ErrSealedNetworkDenied) {
			return "", fmt.Errorf("%w: %v", artifact.ErrSealedNetworkDenied, err)
		}
		return "", err
	}
	return members[releaseBinaryName()], nil
}

func resolveBashyRelease(ctx context.Context, version string) (binmgr.Tool, error) {
	if strings.TrimSpace(version) == "" {
		version = "latest"
	}
	tool, err := binmgr.ResolveGitHub(ctx, binmgr.GitHubSpec{
		Name:           "bashy",
		RequireArchive: true,
		Repo:           bashyReleaseRepo,
		Version:        version,
		Member:         releaseBinaryName(),
		AssetMatch:     bashyArchiveMatch,
	})
	if err != nil && artifact.IsSealed("") && !errors.Is(err, artifact.ErrSealedNetworkDenied) {
		return binmgr.Tool{}, fmt.Errorf("%w: %v", artifact.ErrSealedNetworkDenied, err)
	}
	return tool, err
}

func releaseBinaryName() string {
	if runtime.GOOS == "windows" {
		return "bashy.exe"
	}
	return "bashy"
}

func bashyArchiveMatch(name, goos, goarch string) bool {
	n := strings.ToLower(name)
	if !strings.HasPrefix(n, "bashy-") || strings.HasPrefix(n, scratchAssetPrefix) {
		return false // bashy-scratch-linux-<arch> is the image artifact (self image), not a shell release
	}
	if !strings.Contains(n, strings.ToLower(goos)) {
		return false
	}
	return strings.Contains(n, strings.ToLower(goarch))
}

// defaultSelfInstallDir is where `bashy self install` puts the product when
// neither a path nor --dir is given: $DHNT_BIN_DIR (the same knob `make
// install` honors), else %LOCALAPPDATA%\outpost on Windows and ~/.local/bin
// elsewhere.
func defaultSelfInstallDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("DHNT_BIN_DIR")); v != "" {
		return filepath.Abs(v)
	}
	if runtime.GOOS == "windows" {
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			return filepath.Join(la, "outpost"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("cannot resolve the home directory; pass --dir")
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "AppData", "Local", "outpost"), nil
	}
	return filepath.Join(home, ".local", "bin"), nil
}

func resolveSelfInstallTarget(target string) (string, error) {
	if strings.TrimSpace(target) != "" {
		return filepath.Abs(target)
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "", errors.New("cannot resolve current executable; pass an install path")
	}
	return exe, nil
}

func installExecutable(src, dst string) error {
	if src == "" || dst == "" {
		return errors.New("source and destination are required")
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	removeTmp := true
	defer func() {
		if removeTmp {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		// Windows refuses to replace a running image ("Access is denied") —
		// and with no path given, dst IS the bashy that is running this
		// command. A running image may still be RENAMED, so move it aside and
		// put the new file in its place (the Windows self-update idiom).
		if runtime.GOOS != "windows" {
			return err
		}
		if err := replaceAside(tmpName, dst); err != nil {
			return err
		}
	}
	removeTmp = false
	return nil
}

// replaceAside installs tmp at dst by renaming the existing dst to a
// sibling `.old` name first. The `.old` left behind is the image that may
// still be executing; it is removed on the next install (a stale one that
// is no longer running deletes fine, one that is still running gets a
// unique name instead). If the second rename fails the original is put
// back, so dst never disappears.
func replaceAside(tmp, dst string) error {
	old := dst + ".old"
	if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
		// still running from a previous upgrade — park this one beside it
		f, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".old-*")
		if err != nil {
			return err
		}
		old = f.Name()
		_ = f.Close()
		_ = os.Remove(old)
	}
	if err := os.Rename(dst, old); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Rename(old, dst)
		return err
	}
	return nil
}

func envOr(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

// selfHealCmd runs the self-heal skill-script from the copy embedded in this
// binary, so it works when the registrations or the release source are gone.
func selfHealCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "heal [check|fix|rebuild] [flags]",
		Short: "Say what is wrong with this install and which command fixes it; repair what is safe",
		Long: `bashy self heal checks this install and directs the repair.

  bashy self heal check [--json]   one row per item: status, detail, next command
  bashy self heal fix              run the safe repairs (release source, default commands)
  bashy self heal fix --binary     also update bashy, bash and sh (ask the person first)
  bashy self heal fix --outpost    also bring a never-paired outpost level (ask the person first)
  bashy self heal rebuild          rebuild bashy from source instead of fetching a release

It runs a Bash# skill-script compiled into bashy; bashy self heal --skill
prints it.`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return cmd.Help()
			}
			if code := runCommandAdapter("examples", "self-heal", "self-heal", args); code != 0 {
				dispatchExit(code)
			}
			return nil
		},
	}
	// Declared so the common-options layer lets it through; the skill-script
	// parses its own arguments.
	cmd.Flags().Bool("json", false, "With check: emit JSON")
	return cmd
}
