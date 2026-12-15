// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// `bashy self update`: the release check, its once-a-day reminder, and the
// bashy-only update (Sprint 805).
//
// The check never blocks a command. A front-door verb reads a small state
// file; when the file is a day old it stamps it and starts a detached child
// that asks for the latest release and writes the answer for a later run. The
// reminder is one stderr line, at most once a day. Nothing here touches
// outpost: its versions are rolled out by the hosted plane.
package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/artifact"
	"github.com/qiangli/yoke/pkg/binmgr"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"
	"golang.org/x/term"
)

const (
	updateCheckEnv      = "BASHY_UPDATE_CHECK"       // off|notify|fetch|apply, for one process
	updateCheckChildEnv = "BASHY_UPDATE_CHECK_CHILD" // set on the detached check
	updateInterval      = 24 * time.Hour
	updateLookupTimeout = 20 * time.Second
	updateSchema        = "bashy-self-update-v1"

	updateModeOff    = "off"
	updateModeNotify = "notify"
	updateModeFetch  = "fetch"
)

// updateState is everything the check remembers between runs.
type updateState struct {
	Mode       string    `json:"mode,omitempty"`
	CheckedAt  time.Time `json:"checked_at,omitzero"`
	Latest     string    `json:"latest,omitempty"`
	Fetched    string    `json:"fetched,omitempty"` // tag whose archive is verified in the cache
	NotifiedAt time.Time `json:"notified_at,omitzero"`
	Error      string    `json:"error,omitempty"`
}

// Seams: tests replace these so no test reaches the network, the clock, a
// terminal or a child process.
var (
	updateCurrentVersion  = bashyReleaseVersion
	updateLatestTag       = fetchLatestBashyTag
	updateSpawnCheck      = spawnUpdateCheck
	updateStderrIsTTY     = func() bool { return term.IsTerminal(int(os.Stderr.Fd())) }
	updateAgentDriven     = weavecli.IsAgentDriven
	updateExecutable      = os.Executable
	updateFetchMembers    = fetchShellMembers
	updateSealedOrOffline = func() bool { return artifact.IsSealed("") || binmgr.Offline() }
)

func updateStatePath() string {
	return filepath.Join(src.Home(), "update", "state.json")
}

func loadUpdateState() updateState {
	var st updateState
	if data, err := os.ReadFile(updateStatePath()); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func saveUpdateState(st updateState) error {
	p := updateStatePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func validUpdateMode(m string) bool {
	return m == updateModeOff || m == updateModeNotify || m == updateModeFetch || m == "apply"
}

// updateMode is the environment override, else the stored setting, else
// fetch: the verified archive is on disk before the reminder, so the update an
// agent is asked to run is a local copy (owner, 2026-12-06). An unknown value falls back to the next source, never to "on more".
func updateMode(st updateState) string {
	if m := strings.ToLower(strings.TrimSpace(os.Getenv(updateCheckEnv))); validUpdateMode(m) {
		return m
	}
	if validUpdateMode(st.Mode) {
		return st.Mode
	}
	return updateModeFetch
}

// bashyReleaseVersion is the running binary's release tag ("v1.0.0-rc.47"),
// or "" for a development build.
func bashyReleaseVersion() string {
	v := strings.TrimSpace(cli.BashyVersion())
	if v == "" {
		return ""
	}
	return "v" + strings.TrimPrefix(v, "v")
}

// newerRelease reports whether latest is a strictly newer release than
// current. Tags that are not semantic versions never compare as newer.
func newerRelease(current, latest string) bool {
	if !semver.IsValid(current) || !semver.IsValid(latest) {
		return false
	}
	return semver.Compare(current, latest) < 0
}

// updateCheckSkipReason says why the automatic check does not apply here, or
// "" when it does.
func updateCheckSkipReason() string {
	switch {
	case updateCurrentVersion() == "":
		return "this bashy is a development build, not a release"
	case certProfile():
		return "the certification profile is active"
	case updateSealedOrOffline():
		return "this install is sealed or set to work offline"
	case os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "":
		return "this is a CI run"
	case strings.TrimSpace(os.Getenv("BASHY_RELEASE_BASE")) != "":
		return "a release mirror is configured (BASHY_RELEASE_BASE); it owns its upgrades"
	}
	if exe, err := updateExecutable(); err == nil {
		if err := refuseManagedInstall(filepath.Dir(exe)); err != nil {
			return err.Error()
		}
	}
	return ""
}

// fetchLatestBashyTag asks GitHub which release is latest by reading the
// redirect of the releases/latest page: no API quota and no token. It is not
// binmgr's "latest", which prefers a release already in the cache.
func fetchLatestBashyTag(ctx context.Context) (string, error) {
	url := "https://github.com/" + bashyReleaseRepo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{
		Timeout:       updateLookupTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	tag := path.Base(loc)
	if !strings.Contains(loc, "/releases/tag/") || !semver.IsValid(tag) {
		return "", fmt.Errorf("no latest release at %s (status %d)", url, resp.StatusCode)
	}
	return tag, nil
}

// fetchShellMembers downloads and verifies the release archive for tag and
// returns the cached paths of bashy, bash and sh.
func fetchShellMembers(ctx context.Context, tag string) (map[string]string, error) {
	tool, err := resolveBashyRelease(ctx, tag)
	if err != nil {
		return nil, err
	}
	if _, pinned := binmgr.PinnedSHA256(tool.Name, tool.Version, binmgr.Platform()); !pinned && tool.Assets[binmgr.Platform()].SHA256 == "" {
		return nil, fmt.Errorf("missing release SHA256 for %s; retry after publication with bashy self update --check --refresh", tag)
	}
	return binmgr.EnsureMembers(ctx, tool, shellMemberNames())
}

// refreshUpdateState does the network half: look up the latest tag and, in
// fetch mode, put a newer release's verified archive in the cache.
func refreshUpdateState(ctx context.Context, now time.Time) (updateState, error) {
	lookup, cancel := context.WithTimeout(ctx, updateLookupTimeout)
	tag, err := updateLatestTag(lookup)
	cancel()
	st := loadUpdateState()
	st.CheckedAt = now
	if err != nil {
		st.Error = err.Error()
		_ = saveUpdateState(st)
		return st, fmt.Errorf("cannot look up the latest bashy release: %w; check the network, then run: bashy self update --check --refresh", err)
	}
	st.Latest, st.Error = tag, ""
	if updateMode(st) == updateModeFetch && newerRelease(updateCurrentVersion(), tag) && st.Fetched != tag {
		if _, err := updateFetchMembers(ctx, tag); err != nil {
			st.Error = err.Error()
			_ = saveUpdateState(st)
			return st, fmt.Errorf("found %s but could not download it: %w; retry with: bashy self update --check --refresh", tag, err)
		}
		st.Fetched = tag
	}
	return st, saveUpdateState(st)
}

// spawnUpdateCheck starts the detached daily check. It inherits no stdio, so
// it can never write into the command that started it.
func spawnUpdateCheck() error {
	exe, err := updateExecutable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "upkeep", "run", "--target", "bashy")
	cmd.Env = append(os.Environ(), updateCheckChildEnv+"=1", "BASHY_HINTS=off")
	stewardDetach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func updateHintsOff() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BASHY_HINTS"))) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

func updateReminderText(current, latest string, fetched bool) string {
	ready := ""
	if fetched {
		ready = " It is already downloaded and verified."
	}
	return fmt.Sprintf("bashy %s is available (this is %s).%s Ask the person, then run: bashy self update (bashy, bash and sh only; outpost is not changed). Stop these reminders: bashy self update --mode off",
		latest, current, ready)
}

// maybeUpdateReminder is the dispatch hook. It starts the daily check when
// one is due and prints the reminder when a newer release is known. It never
// waits on the network and never fails the command.
func maybeUpdateReminder(args []string, w io.Writer, now time.Time) {
	if os.Getenv(stewardCheckEnv) == "1" {
		return
	}
	if len(args) < 2 || os.Getenv(updateCheckChildEnv) != "" {
		return
	}
	if skipStarterUpdate(args[1:]) {
		return
	}
	switch args[1] {
	case "upkeep", "self", "update", "runner":
		// The person is already managing the binary, or this is a helper.
		return
	}
	if updateCheckSkipReason() != "" {
		return
	}
	st := loadUpdateState()
	config, err := readUpkeepConfig()
	if err != nil {
		return
	}
	settings, err := config.resolve(bashyUpkeepTarget(), upkeepOptions{})
	if err != nil || settings.Mode.Value == updateModeOff {
		return
	}
	interval, _ := time.ParseDuration(settings.Interval.Value)
	if now.Sub(st.CheckedAt) >= interval {
		// Stamp first: many commands in the same minute start one check.
		st.CheckedAt = now
		if saveUpdateState(st) == nil {
			_ = updateSpawnCheck()
		}
	}
	current := updateCurrentVersion()
	if !newerRelease(current, st.Latest) || now.Sub(st.NotifiedAt) < updateInterval || updateHintsOff() || w == nil {
		return
	}
	text := updateReminderText(current, st.Latest, st.Fetched == st.Latest)
	switch {
	case updateAgentDriven():
		b, _ := json.Marshal(nudgeLine{Schema: nudgeSchemaVersion, Kind: "hint", Tool: "bashy", Suggest: text, Off: "bashy self update --mode off"})
		fmt.Fprintf(w, "%s\n", b)
	case updateStderrIsTTY():
		fmt.Fprintf(w, "─── bashy update ─── %s\n", text)
	default:
		return // a script: say nothing, and keep the reminder for a reader
	}
	st.NotifiedAt = now
	_ = saveUpdateState(st)
}

type updateReport struct {
	Schema    string `json:"schema_version"`
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"update_available"`
	Mode      string `json:"mode"`
	CheckedAt string `json:"checked_at,omitzero"`
	Fetched   bool   `json:"fetched"`
	Applies   bool   `json:"applies"`
	Reason    string `json:"reason,omitempty"`
	Command   string `json:"command,omitempty"`
}

func buildUpdateReport(st updateState, reason string) updateReport {
	current := updateCurrentVersion()
	r := updateReport{Schema: updateSchema, Current: current, Latest: st.Latest, Mode: updateMode(st),
		Applies: reason == "", Reason: reason, Fetched: st.Latest != "" && st.Fetched == st.Latest}
	if !st.CheckedAt.IsZero() {
		r.CheckedAt = st.CheckedAt.UTC().Format(time.RFC3339)
	}
	if r.Applies && newerRelease(current, st.Latest) {
		r.Available, r.Command = true, "bashy self update"
	}
	return r
}

func selfUpdateCmd() *cobra.Command {
	var check, asJSON, refresh, quiet, dryRun bool
	var mode, version string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Check for a newer bashy release and update bashy, bash and sh (never outpost)",
		Long: `bashy self update installs the latest bashy release over this one: bashy,
bash and sh, from the verified release archive, by staged copy and rename.
It never installs or restarts outpost; outpost versions are rolled out by
the hosted plane. To install the pair on a new machine use bashy self install.

  bashy self update --check [--json]   current, latest, and the command to run
  bashy self update                    install the latest release
  bashy self update --version TAG      install that release
  bashy self update --mode MODE        off | notify | fetch | apply

Once a day, on the first bashy command, a background check asks GitHub for
the latest release. When one is newer, bashy prints one reminder a day on
stderr. Modes: apply stages for the next start with rollback. Fetch downloads and verifies the archive ahead
of time, so the update is a local copy; notify only reminds; off does neither.
BASHY_UPDATE_CHECK=off|notify|fetch|apply overrides the stored mode for one
process. The check does not run for sh or bash, in CI, on a sealed or
offline install, on a development build, or when a package manager or a
release mirror owns the install.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			if quiet {
				out = io.Discard
			}
			now := time.Now()
			if mode != "" {
				mode = strings.ToLower(strings.TrimSpace(mode))
				if !validUpdateMode(mode) {
					return fmt.Errorf("unknown mode %q; use one of: bashy self update --mode off | --mode notify | --mode fetch | --mode apply", mode)
				}
				st := loadUpdateState()
				st.Mode = mode
				if err := saveUpdateState(st); err != nil {
					return err
				}
				fmt.Fprintf(out, "update check mode: %s\n", mode)
				return nil
			}
			if check {
				return runSelfUpdateCheck(cmd.Context(), out, now, asJSON, refresh)
			}
			return runSelfUpdate(cmd.Context(), out, now, version, dryRun)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Report the current and latest release; install nothing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "With --check: emit JSON")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "With --check: ask the network now instead of using the last daily answer")
	cmd.Flags().BoolVar(&quiet, "quiet", false, "Print nothing on success")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print what would be installed and where; change nothing")
	cmd.Flags().StringVar(&mode, "mode", "", "Store the daily check mode: off, notify, fetch or apply")
	cmd.Flags().StringVar(&version, "version", "", "Release tag to install (default: the latest release)")
	_ = cmd.Flags().MarkHidden("quiet")
	return cmd
}

func runSelfUpdateCheck(ctx context.Context, out io.Writer, now time.Time, asJSON, refresh bool) error {
	reason := updateCheckSkipReason()
	st := loadUpdateState()
	var refreshErr error
	if os.Getenv(stewardCheckEnv) == "1" {
		if reason == "" && st.Latest == "" {
			reason = "no cached release check yet"
		}
	} else if reason == "" && (refresh || st.Latest == "") {
		st, refreshErr = refreshUpdateState(ctx, now)
	}
	r := buildUpdateReport(st, reason)
	if asJSON {
		b, _ := json.Marshal(r)
		fmt.Fprintln(out, string(b))
		return refreshErr
	}
	if refreshErr != nil {
		return refreshErr
	}
	switch {
	case !r.Applies:
		fmt.Fprintf(out, "update check does not apply: %s\n", r.Reason)
	case r.Available:
		fmt.Fprintf(out, "%s\n", updateReminderText(r.Current, r.Latest, r.Fetched))
	default:
		fmt.Fprintf(out, "bashy %s is up to date (latest release %s; mode %s)\n", r.Current, r.Latest, r.Mode)
	}
	return nil
}

func runSelfUpdate(ctx context.Context, out io.Writer, now time.Time, version string, dryRun bool) error {
	current := updateCurrentVersion()
	if current == "" {
		return errors.New("this bashy is a development build, not a release, so there is no release to update from.\n" +
			"Rebuild from source with: bashy update\n" +
			"or install the release pair with: bashy self install --version latest")
	}
	exe, err := updateExecutable()
	if err != nil {
		return fmt.Errorf("cannot resolve the running bashy: %w; install by path with: bashy self install --dir DIR --version latest", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if filepath.Base(exe) != releaseBinaryName() {
		return fmt.Errorf("the running executable is %s, not %s; run the update through bashy itself: bashy self update", exe, releaseBinaryName())
	}
	if err := refuseManagedInstall(filepath.Dir(exe)); err != nil {
		return err
	}
	tag := strings.TrimSpace(version)
	if tag == "" || tag == "latest" {
		lookup, cancel := context.WithTimeout(ctx, updateLookupTimeout)
		tag, err = updateLatestTag(lookup)
		cancel()
		if err != nil {
			return fmt.Errorf("cannot look up the latest bashy release: %w; check the network and retry, or name one: bashy self update --version TAG", err)
		}
		if !newerRelease(current, tag) {
			fmt.Fprintf(out, "bashy %s is up to date (latest release %s)\n", current, tag)
			return nil
		}
	}
	if dryRun {
		fmt.Fprintf(out, "would update bashy %s -> %s in %s (%s); outpost is not changed\n",
			current, tag, filepath.Dir(exe), strings.Join(shellMemberNames(), ", "))
		return nil
	}
	members, err := updateFetchMembers(ctx, tag)
	if err != nil {
		return fmt.Errorf("cannot download bashy %s: %w; retry: bashy self update --version %s", tag, err, tag)
	}
	if err := refuseSelfDowngrade(exe, members[releaseBinaryName()], false); err != nil {
		return err
	}
	if err := installMemberFiles(members, shellMemberNames(members), exe); err != nil {
		return fmt.Errorf("install bashy %s: %w", tag, err)
	}
	st := loadUpdateState()
	st.Latest, st.Fetched, st.CheckedAt, st.Error = tag, tag, now, ""
	_ = saveUpdateState(st)
	fmt.Fprintf(out, "updated bashy %s -> %s in %s; outpost was not changed\n", current, tag, filepath.Dir(exe))
	fmt.Fprintln(out, "new shells use it now; a running bashy keeps the old one until it exits")
	fmt.Fprintln(out, "default commands and kb pages: bashy-defaults merge --upgrade")
	return nil
}
