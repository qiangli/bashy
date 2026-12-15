package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"
)

type upkeepTarget struct {
	name, priority  string
	apply, rollback func(string) error
	verify          func(context.Context, string, string) error
	stage           func(context.Context, *upkeepRun) error
	current, skip   func() string
	latest          func(context.Context) (string, error)
}

func upkeepTargets() []upkeepTarget {
	return []upkeepTarget{bashyUpkeepTarget()}
}

type upkeepOptions struct {
	target, mode, channel, interval string
	limits                          map[string]string
	dry, scheduled, status          bool
}
type upkeepBlock struct {
	Mode, Channel, Interval, Priority string
	Budget                            upkeepBudgetConfig
}

// Counts may be JSON numbers. Durations use the same strings as the CLI.
type upkeepBudgetConfig map[string]string

func (m *upkeepBudgetConfig) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*m = upkeepBudgetConfig{}
	for k, b := range raw {
		v := string(b)
		if b[0] == '"' {
			if err := json.Unmarshal(b, &v); err != nil {
				return err
			}
		}
		(*m)[k] = v
	}
	return nil
}

type upkeepConfig struct {
	Default upkeepBlock
	Targets map[string]upkeepBlock
}
type upkeepValue struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}
type upkeepSettings struct {
	Limits   map[string]upkeepValue `json:"budget"`
	Mode     upkeepValue            `json:"mode"`
	Channel  upkeepValue            `json:"channel"`
	Interval upkeepValue            `json:"interval"`
	Priority upkeepValue            `json:"priority"`
}

func upkeepPath(name string) string { return filepath.Join(src.Home(), "upkeep", name) }
func readUpkeepConfig() (c upkeepConfig, err error) {
	b, err := os.ReadFile(upkeepPath("settings.json"))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err == nil && d.Decode(new(any)) != io.EOF {
		err = errors.New("expected one upkeep settings object")
	}
	return
}
func (c upkeepConfig) resolve(t upkeepTarget, o upkeepOptions) (upkeepSettings, error) {
	d, b := c.Default, c.Targets[t.name]
	prefix := "BASHY_UPKEEP_" + strings.ToUpper(t.name)
	var legacy, stored string
	if t.name == "bashy" {
		legacy = strings.ToLower(strings.TrimSpace(os.Getenv(updateCheckEnv)))
		stored = loadUpdateState().Mode
		if !validUpdateMode(legacy) {
			legacy = ""
		}
		if !validUpdateMode(stored) {
			stored = ""
		}
	}
	pick := func(flag, env, global, old, local, def, saved, shipped string) upkeepValue {
		for _, v := range []upkeepValue{{flag, "flag"}, {os.Getenv(env), env}, {os.Getenv(global), global}, {old, updateCheckEnv}, {local, "file.target"}, {def, "file.default"}, {saved, "update.mode"}, {shipped, "shipped"}} {
			if v.Value != "" {
				return v
			}
		}
		panic("missing shipped setting")
	}
	mode := pick(o.mode, prefix, "BASHY_UPKEEP", legacy, b.Mode, d.Mode, stored, "apply")
	if o.mode == "" && os.Getenv("BASHY_UPKEEP") == "off" {
		mode = upkeepValue{"off", "BASHY_UPKEEP"}
	}
	s := upkeepSettings{Mode: mode,
		Channel:  pick(o.channel, prefix+"_CHANNEL", "BASHY_UPKEEP_CHANNEL", "", b.Channel, d.Channel, "", "minor"),
		Interval: pick(o.interval, prefix+"_INTERVAL", "BASHY_UPKEEP_INTERVAL", "", b.Interval, d.Interval, "", "24h"),
		Priority: pick("", "", "", "", b.Priority, d.Priority, "", t.priority)}
	interval, err := time.ParseDuration(s.Interval.Value)
	if err != nil || interval <= 0 || !slices.Contains([]string{"off", "notify", "fetch", "apply"}, mode.Value) || !slices.Contains([]string{"major", "minor", "patch"}, s.Channel.Value) || !slices.Contains([]string{"p0", "p1", "p2", "p3"}, s.Priority.Value) {
		return s, fmt.Errorf("invalid upkeep setting for %s: check mode, channel, positive interval and p0-p3 priority in bashy upkeep status flags, environment and settings.json", t.name)
	}
	s.Limits = map[string]upkeepValue{}
	for _, m := range []map[string]string{o.limits, b.Budget, d.Budget} {
		for k := range m {
			if _, ok := upkeepDefaults[k]; !ok {
				return s, fmt.Errorf("unknown budget %q; use attempts, depth, children, cooldown or wall", k)
			}
		}
	}
	for k, v := range upkeepDefaults {
		suffix := "_" + strings.ToUpper(k)
		x := pick(o.limits[k], prefix+suffix, "BASHY_UPKEEP"+suffix, "", b.Budget[k], d.Budget[k], "", v)
		s.Limits[k] = x
		if k == "wall" || k == "cooldown" {
			if dur, err := time.ParseDuration(x.Value); err != nil || dur < 0 {
				return s, fmt.Errorf("set %s to a non-negative duration", k)
			}
		} else if n, err := strconv.Atoi(x.Value); err != nil || n < 0 {
			return s, fmt.Errorf("set %s to a non-negative count", k)
		}
	}
	return s, nil
}

type upkeepRun struct {
	Budgets        map[string]*upkeepBudget `json:"budgets,omitempty"`
	DetectFailures int                      `json:"detect_failures,omitempty"`
	Target         string                   `json:"target"`
	upkeepSettings
	Place   int       `json:"place"`
	At      time.Time `json:"at"`
	Next    time.Time `json:"next"`
	Current string    `json:"current"`
	Latest  string    `json:"latest"`
	Root    string    `json:"root,omitempty"`
	Step    string    `json:"step"`
	Result  string    `json:"result"`
}

func (r *upkeepRun) record(step, result string) error {
	r.At, r.Step, r.Result = time.Now().UTC(), step, result
	f, err := os.OpenFile(upkeepPath("runs.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(f).Encode(r), f.Close())
}
func upkeepHistory(w io.Writer) (map[string]upkeepRun, error) {
	last := map[string]upkeepRun{}
	f, err := os.Open(upkeepPath("runs.jsonl"))
	if os.IsNotExist(err) {
		return last, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if w != nil {
		_, err = io.Copy(w, f)
		return last, err
	}
	d := json.NewDecoder(f)
	for {
		var r upkeepRun
		if err = d.Decode(&r); err == io.EOF {
			return last, nil
		} else if err != nil {
			return nil, err
		}
		last[r.Target] = r
	}
}
func upkeepPass(ctx context.Context, w io.Writer, o upkeepOptions, targets []upkeepTarget) error {
	c, err := readUpkeepConfig()
	if err != nil {
		return err
	}
	if !o.status && !o.dry {
		l, err := lockfile.TryAcquire(upkeepPath("run.lock"), lockfile.Holder{Intent: "upkeep"})
		if err != nil {
			return err
		}
		defer l.Release()
	}
	last, err := upkeepHistory(nil)
	if err != nil {
		return err
	}
	settings := map[string]upkeepSettings{}
	for _, t := range targets {
		if o.target != "" && o.target != t.name {
			continue
		}
		s, err := c.resolve(t, o)
		if err != nil {
			return err
		}
		settings[t.name] = s
	}
	if len(settings) == 0 {
		return fmt.Errorf("unknown target %q; list with bashy upkeep status", o.target)
	}
	slices.SortStableFunc(targets, func(a, b upkeepTarget) int {
		return todo.PriorityRank(settings[a.name].Priority.Value) - todo.PriorityRank(settings[b.name].Priority.Value)
	})
	var errs []error
	spent := false
	for i, t := range targets {
		s, ok := settings[t.name]
		if !ok {
			continue
		}
		r := last[t.name]
		r.Target, r.Current, r.upkeepSettings, r.Place = t.name, t.current(), s, i+1
		if !o.status && !o.dry {
			if o.scheduled && time.Now().Before(r.Next) {
				continue
			}
			interval, _ := time.ParseDuration(s.Interval.Value)
			r.Next = time.Now().UTC().Add(interval)
			if spent || ctx.Err() != nil {
				r.Next = time.Time{}
				if err := r.record("deferred", "tick budget spent"); err != nil {
					return err
				}
			} else {
				runCtx, cancel := context.WithTimeout(ctx, s.duration("wall"))
				err := r.run(runCtx, t)
				cancel()
				spent = r.Step == "stop"
				if err != nil {
					errs = append(errs, err)
				}
			}
		}
		if err := json.NewEncoder(w).Encode(r); err != nil {
			return err
		}
	}
	return errors.Join(errs...)
}
func (r *upkeepRun) run(ctx context.Context, t upkeepTarget) error {
	if r.Mode.Value == "off" {
		return r.record("skip", "off")
	}
	if reason := t.skip(); reason != "" {
		return r.record("skip", reason)
	}
	if b := r.Budgets["detect"]; r.DetectFailures >= 3 && b != nil && (b.Stopped != "" || time.Now().Before(b.Until)) {
		return r.record("skip", "detection cooling down")
	}
	if err := upkeepCapacity(ctx); err != nil {
		r.Latest, r.Root = "detect", ""
		return r.stop(err.Error())
	}
	if err := r.record("gate", "ready"); err != nil {
		return err
	}
	tag, err := t.latest(ctx)
	if err != nil {
		r.DetectFailures++
		if r.DetectFailures < 3 {
			return errors.Join(err, r.record("detect", err.Error()))
		}
		r.Latest, r.Root = "detect", ""
		if b := r.budget(); b.Stopped != "" || time.Now().Before(b.Until) {
			return r.record("skip", "detection cooling down")
		}
		return errors.Join(err, r.failure(ctx, "detect", err))
	}
	r.DetectFailures = 0
	if tag != r.Latest {
		r.Root = ""
	}
	r.Latest = tag
	if err := r.record("detect", "ok"); err != nil {
		return err
	}
	if !inUpkeepChannel(r.Current, tag, r.Channel.Value) {
		return r.record("skip", "no newer release in channel")
	}
	st, err := todo.UserStoreAt(src.Home(), "steward")
	if err != nil {
		return err
	}
	if err := upkeepCapacity(ctx); err != nil {
		return r.stop(err.Error())
	}
	f, err := r.intake(ctx, st)
	if err != nil {
		return err
	}
	if r.Mode.Value == "notify" {
		if f.Created {
			return r.record("notify", tag)
		}
		return r.record("skip", "already notified")
	}
	rules, _, err := ask.LoadRules("")
	if err != nil {
		return err
	}
	l := ask.DefaultSupervisionLimits()
	if rules != nil {
		l = rules.Supervise
	}
	b := r.budget()
	b.Depth = min(b.Depth, l.MaxDepth, r.count("depth"))
	b.Attempts = min(b.Attempts, l.Failures, r.count("attempts"))
	return r.work(ctx, t, st)
}

func inUpkeepChannel(current, tag, channel string) bool {
	return newerRelease(current, tag) && (channel == "major" || channel == "minor" && semver.Major(current) == semver.Major(tag) || channel == "patch" && semver.MajorMinor(current) == semver.MajorMinor(tag))
}

func upkeepCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upkeep",
		Short: "Inspect and run managed upgrades",
		Long: `Inspect and run managed upgrades.

Configure $BASHY_HOME/upkeep/settings.json (default ~/.bashy/upkeep/settings.json).
Set mode, channel, interval, priority (p0–p3) and budget in the "default"
object or override them per target under "targets" (for example, "targets.bashy").

Precedence from highest to lowest is command-line flag, environment variable,
settings file, then shipped default. Target values override global values
within each source. Priority comes only from the file or the shipped default.

Set mode with BASHY_UPKEEP or BASHY_UPKEEP_<TARGET> (e.g. BASHY_UPKEEP_BASHY).
BASHY_UPKEEP=off overrides target modes unless you pass --mode. Append
_CHANNEL, _INTERVAL or a budget key such as _ATTEMPTS to either variable
name to override that setting. For bashy, BASHY_UPDATE_CHECK is a fallback
after the upkeep variables, and the saved update mode follows the file.

The run ledger is $BASHY_HOME/upkeep/runs.jsonl (default ~/.bashy/upkeep/runs.jsonl).`,
		Example: `  bashy upkeep status
  bashy upkeep run --dry-run
  bashy upkeep log`,
	}
	for _, subcmd := range []struct{ name, short string }{
		{"status", "Show each target's settings and their sources"},
		{"run", "Check targets and stage upgrades according to their settings"},
		{"log", "Print the run ledger as JSON lines"},
	} {
		name := subcmd.name
		o := upkeepOptions{status: name == "status", scheduled: os.Getenv(updateCheckChildEnv) == "1"}
		sub := &cobra.Command{Use: name, Short: subcmd.short, Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
			if name == "log" {
				_, err := upkeepHistory(c.OutOrStdout())
				return err
			}
			return upkeepPass(c.Context(), c.OutOrStdout(), o, upkeepTargets())
		}}
		sub.Flags().Bool("json", false, "emit JSON lines (default)")
		if name != "log" {
			sub.Flags().StringToStringVar(&o.limits, "budget", nil, "limits, e.g. wall=30m,attempts=3")
			sub.Flags().StringVar(&o.target, "target", "", "target name")
			sub.Flags().StringVar(&o.mode, "mode", "", "off, notify, fetch or apply")
			sub.Flags().StringVar(&o.channel, "channel", "", "patch, minor or major")
			sub.Flags().StringVar(&o.interval, "interval", "", "positive check interval")
		}
		if name == "run" {
			sub.Flags().BoolVar(&o.dry, "dry-run", false, "preview order and settings without I/O to targets")
		}
		cmd.AddCommand(sub)
	}
	return cmd
}
