// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Self-heal for registered commands (Sprint 806). A default command's
// registration records the path of its script in the release source under
// BASHY_HOME. That tree can go away: a cleared cache when the disk is low, a
// deleted checkout, a temporary home. When it has, the next call repairs
// itself: fetch the release source, run the command from it, and put the
// registrations right in the background. A command bashy cannot restore says
// why, and names the commands that fix it.
package agentos

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/src"
)

const (
	defaultsScriptRel  = "bundled/defaults/bashy-defaults.bsh"
	healRepairInterval = 10 * time.Minute
)

// Seams: tests replace these so no test reaches the network or starts a child.
var (
	healSourceFetch  = func(home string) error { return adapterSourceFetch(home) }
	healRepairSpawn  = spawnDefaultsRepair
	healDefaultsList = embeddedDefaultCommands
)

// embeddedDefaultCommands reads the default command list from the copy of
// bashy-defaults.bsh compiled into this binary: name -> path in the source.
func embeddedDefaultCommands() map[string]string {
	data, err := fs.ReadFile(adapterembed.FS, defaultsScriptRel)
	if err != nil {
		return nil
	}
	const marker = "DEFAULT_COMMANDS=\""
	_, body, ok := strings.Cut(string(data), marker)
	if !ok {
		return nil
	}
	body, _, _ = strings.Cut(body, "\"\n")
	out := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		// A leading + marks a command only set up when asked for by name.
		fields := strings.Split(strings.TrimPrefix(line, "+"), "|")
		if len(fields) >= 2 && fields[0] != "" && strings.HasSuffix(fields[1], ".bsh") {
			out[fields[0]] = fields[1]
		}
	}
	return out
}

// registeredScriptIndex is the position of the script path in a registered
// command of the shape `bashy --bashsharp SCRIPT ...`, or -1.
func registeredScriptIndex(execv []string) int {
	for i := 1; i+1 < len(execv) && i <= 2; i++ {
		if execv[i] == "--bashsharp" {
			return i + 1
		}
	}
	return -1
}

// registeredScriptGone reports whether the script rec would start is not
// there, after following a moved source checkout as the run does. A relative
// path is left to the run, which knows the directory.
func registeredScriptGone(rec fleet.Command) bool {
	i := registeredScriptIndex(rec.Exec)
	if i < 0 {
		return false
	}
	script := rec.Exec[i]
	if argv := rec.Argv("", "", nil); i < len(argv) {
		script = argv[i]
	}
	return filepath.IsAbs(script) && !isRegularFile(script)
}

// movedDefaultsScript reports whether script is where our own source kept
// bashy-defaults.bsh before it moved to bundled/.
func movedDefaultsScript(script string) bool {
	pin, err := src.CheckoutDestination(strings.TrimSpace(src.Home()), "bashy")
	return err == nil && strings.EqualFold(filepath.ToSlash(script), filepath.ToSlash(pin)+"/examples/defaults/bashy-defaults.bsh") // legacy-bundled-alias
}

// healRegisteredScript returns rec ready to run. When its script is gone and
// the command is a default, the returned copy points at the release source,
// fetched first if needed. Every outcome is said on w, with the next command.
func healRegisteredScript(rec fleet.Command, w io.Writer) fleet.Command {
	i := registeredScriptIndex(rec.Exec)
	if i < 0 {
		return rec
	}
	old := rec.Exec[i]
	if rec.Name == "bashy-defaults" && movedDefaultsScript(old) {
		// The old copy cannot follow the move of the defaults, itself included.
		if script := materializeEmbeddedAdapter(defaultsScriptRel); script != "" {
			rec.Exec = append([]string(nil), rec.Exec...)
			rec.Exec[i] = script
			return rec
		}
	}
	if isRegularFile(old) {
		return rec
	}
	rel := healDefaultsList()[rec.Name]
	if rel == "" {
		fmt.Fprintf(w, "bashy: %s: its script is gone (%s). It is not a default command, so bashy cannot restore it.\n"+
			"  register it again: bashy commands add %s --set exec.0=bashy --set exec.1=--bashsharp --set exec.2=/path/to/script\n"+
			"  or remove it:      bashy commands rm %s\n", rec.Name, old, rec.Name, rec.Name)
		return rec
	}
	home := strings.TrimSpace(src.Home())
	dir, err := src.CheckoutDestination(home, "bashy")
	if err == nil && !isRegularFile(filepath.Join(dir, filepath.FromSlash(rel))) {
		if err = healSourceFetch(home); err == nil {
			dir, err = src.ResolveCheckout(home, "bashy")
		}
	}
	want := filepath.Join(dir, filepath.FromSlash(rel))
	if err == nil && !isRegularFile(want) {
		err = fmt.Errorf("%s is not in the fetched source", rel)
	}
	if err != nil {
		fmt.Fprintf(w, "bashy: %s: its script is gone (%s), and the release source is unavailable: %v\n"+
			"  to repair: bashy self heal fix\n", rec.Name, old, err)
		return rec
	}
	healed := rec
	healed.Exec = append([]string(nil), rec.Exec...)
	healed.Exec[i] = want
	if filepath.Clean(old) == filepath.Clean(want) {
		fmt.Fprintf(w, "bashy: %s: the release source was missing; fetched it again (%s)\n", rec.Name, filepath.Dir(want))
		return healed
	}
	fmt.Fprintf(w, "bashy: %s: its script was gone (%s); running it from the release source and repairing the registrations in the background (see: bashy self heal check)\n", rec.Name, old)
	_ = healRepairSpawn(home)
	return healed
}

// spawnDefaultsRepair runs `bashy-defaults merge` detached, at most once per
// healRepairInterval, so one broken command repairs all of them.
func spawnDefaultsRepair(home string) error {
	dir := filepath.Join(home, "update")
	stamp := filepath.Join(dir, "heal.stamp")
	if st, err := os.Stat(stamp); err == nil && time.Since(st.ModTime()) < healRepairInterval {
		return nil
	}
	checkout, err := src.ResolveCheckout(home, "bashy")
	if err != nil {
		return err
	}
	script := filepath.Join(checkout, filepath.FromSlash(defaultsScriptRel))
	if !isRegularFile(script) {
		return fmt.Errorf("no defaults script at %s", script)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(stamp, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		return err
	}
	logf, err := os.OpenFile(filepath.Join(dir, "heal.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(exe, "--bashsharp", scriptArg(script), "merge")
	cmd.Env = append(os.Environ(), "BASHY_HINTS=off", updateCheckChildEnv+"=1")
	cmd.Stdout, cmd.Stderr = logf, logf
	stewardDetach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
