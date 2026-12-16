// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/feedback"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
	"github.com/spf13/cobra"
)

var stewardDutyPoll = 5 * time.Second

type stewardDuty struct {
	Name     string
	Command  []string // arguments to the running bashy binary
	Interval time.Duration
	Timeout  time.Duration
	Effects  []string
}

// The catalog is compiled in. Duty logic and authorization for changing
// effects are separate additions.
var (
	stewardDuties = []stewardDuty{
		{Name: "gauges", Interval: time.Minute, Timeout: 45 * time.Second, Effects: []string{atlas.EffRead, atlas.EffWrite}},
		{Name: "wakeup", Interval: time.Minute, Timeout: 2 * time.Minute, Effects: []string{atlas.EffRead}},
		{Name: "health", Interval: 24 * time.Hour, Timeout: 2 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffNet}},
		// Removes go-build*/test-home trees idle for a day from the system
		// temp folder (temp_prune.go); report: `bashy resource temp`.
		{Name: "temp-prune", Interval: time.Hour, Timeout: 10 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite}},
		{Name: "tool-upgrade", Interval: 24 * time.Hour, Timeout: 30 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffNet}},
		// Samples the watched resources; a critical alarm the reclamation
		// pass does not clear goes to `bashy fix` (steward_resource_alarm.go).
		{Name: "resource-alarm", Interval: resourceAlarmInterval, Timeout: 30 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffNet}},
		genieDuty,
		{Name: "upkeep", Interval: time.Minute, Timeout: 30 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffNet}},
		triageDuty,
		superviseDuty,
		stallsDuty,
		hygieneDuty,
	}
	executeStewardDuty = runStewardDuty
)

// stewardDutyRun is one duty-runs.jsonl record. Error keeps the tail of a
// failed run's diagnostics, so `steward duties` shows why it failed.
type stewardDutyRun struct {
	steward.DutyRun
	Error string `json:"error,omitempty"`
}

func newStewardDutiesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "duties", Short: "Show the last run of each steward duty", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		dir, err := cmd.Flags().GetString("dir")
		if err != nil || dir == "" {
			dir, err = stewardStateDir()
			if err != nil {
				return err
			}
		}
		last, err := steward.LastDuties(dir)
		if err != nil {
			return err
		}
		runs := withDutyErrors(dir, last)
		out := cmd.OutOrStdout()
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			return json.NewEncoder(out).Encode(runs)
		}
		for _, r := range runs {
			fmt.Fprintf(out, "%s  %s  exit=%d  timed_out=%t\n", r.Name, r.FinishedAt.Format(time.RFC3339), r.ExitStatus, r.TimedOut)
			if r.Error != "" {
				fmt.Fprintf(out, "  error: %s\n", r.Error)
			}
		}
		return nil
	}}
	cmd.Flags().Bool("json", false, "emit the latest duty runs as JSON")
	return cmd
}

type stewardDutySchedule struct {
	duties []stewardDuty
	due    []time.Time
	now    func() time.Time
	run    func(context.Context, stewardDuty) int
	// output, when set, returns and clears what the duty last wrote, so a
	// failed run keeps its error text in the journal.
	output func() string
}

func newStewardDutySchedule(duties []stewardDuty, now func() time.Time, run func(context.Context, stewardDuty) int) *stewardDutySchedule {
	s := &stewardDutySchedule{duties: duties, due: make([]time.Time, len(duties)), now: now, run: run}
	start := now().UTC()
	for i, duty := range duties {
		s.due[i] = start.Add(duty.Interval)
		if duty.Name == "wakeup" || duty.Name == "health" {
			s.due[i] = start
		}
	}
	return s
}

func (s *stewardDutySchedule) check(ctx context.Context, journal *json.Encoder) error {
	// Compare wall time, which includes suspend even when Go's monotonic clock
	// stops during sleep. One snapshot defines the list due on this tick.
	now := s.now().UTC()
	for i, duty := range s.duties {
		if ctx.Err() != nil {
			return nil
		}
		if now.Before(s.due[i]) {
			continue
		}
		run := stewardDutyRun{DutyRun: steward.DutyRun{Name: duty.Name, StartedAt: s.now().UTC(), Effects: duty.Effects}}
		dutyCtx, cancel := context.WithTimeout(ctx, duty.Timeout)
		if s.output != nil {
			s.output()
		}
		run.ExitStatus = s.run(dutyCtx, duty)
		run.TimedOut = errors.Is(dutyCtx.Err(), context.DeadlineExceeded)
		cancel()
		if s.output != nil {
			if text := s.output(); run.ExitStatus != 0 || run.TimedOut {
				run.Error = text
			}
		}
		run.FinishedAt = s.now().UTC()
		s.due[i] = run.FinishedAt.Add(duty.Interval)
		if err := journal.Encode(run); err != nil {
			return fmt.Errorf("could not journal duty %q: %w", duty.Name, err)
		}
	}
	return nil
}

func watchStewardDuties(ctx context.Context, errW io.Writer, duties []stewardDuty, digest bool) {
	dir, err := stewardStateDir()
	if err != nil {
		fmt.Fprintf(errW, "steward: duty journal unavailable: %v\n", err)
		return
	}
	file, err := os.OpenFile(filepath.Join(dir, "duty-runs.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintf(errW, "steward: duty journal unavailable: %v\n", err)
		return
	}
	defer file.Close()
	journal := json.NewEncoder(file)
	dutyOut := &dutyOutputTail{w: errW}
	schedule := newStewardDutySchedule(duties, time.Now, func(ctx context.Context, duty stewardDuty) int {
		switch duty.Name {
		case "gauges":
			return runStewardCommand(ctx, nil, append(os.Environ(), "BASHY_STEWARD_DIR="+dir), "steward", "gauges", "--json")
		case "wakeup", "health":
			return stewardMaintenance(ctx, dir, dutyOut, duty.Name)
		case "temp-prune":
			return stewardTempPrune(ctx, dutyOut)
		case "tool-upgrade":
			return stewardToolUpgrade(ctx, dutyOut)
		case "resource-alarm":
			return stewardResourceAlarm(ctx, dutyOut, liveResourceAlarmDeps(dutyOut))
		case "upkeep":
			if err := upkeepPass(ctx, io.Discard, upkeepOptions{scheduled: true}, upkeepTargets()); err != nil {
				fmt.Fprintln(dutyOut, err)
				return 1
			}
			return 0
		case "triage":
			return stewardTriage(ctx, dutyOut)
		case "supervise":
			return stewardSupervise(ctx, dutyOut)
		case "stalls":
			return stewardStalls(ctx, dutyOut)
		case "hygiene":
			return stewardHygiene(ctx, dutyOut)
		case "genie":
			return stewardGenie(ctx, dutyOut)
		default:
			return executeStewardDuty(ctx, duty)
		}
	})
	schedule.output = dutyOut.take
	owner := meet.HostHuman()
	var lastDigestError string
	tick := time.NewTicker(stewardDutyPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if digest && ctx.Err() == nil {
				err := checkStewardDigest(dir, owner, time.Now().UTC(), ask.PendingNeeds, func(key, text string) error {
					return postStewardDigest(owner, key, text)
				})
				if err == nil {
					lastDigestError = ""
				} else if message := err.Error(); message != lastDigestError {
					fmt.Fprintf(errW, "steward: could not prepare or post the digest: %v\n", err)
					lastDigestError = message
				}
			}
			if err := schedule.check(ctx, journal); err != nil {
				fmt.Fprintf(errW, "steward: %v\n", err)
				return
			}
		}
	}
}

func stewardToolUpgrade(ctx context.Context, errW io.Writer) int {
	errs := fleet.UpgradeManagedToolsInUse(ctx,
		fleet.WithLiveProbe(liveProbeAgent),
		fleet.WithUpgradeApproval(ask.RequestUpgrade),
		fleet.WithUpgradeFeedback(func(verb string, argv []string, code int, class, cause string) {
			feedback.Capture(nil, verb, argv, code, class, cause)
		}),
	)
	for _, err := range errs {
		fmt.Fprintf(errW, "steward: tool-upgrade: %v\n", err)
	}
	if len(errs) != 0 {
		return 1
	}
	return 0
}

func runStewardDuty(ctx context.Context, duty stewardDuty) int {
	// Only explicitly read-only catalog entries may execute in this slice.
	if len(duty.Command) == 0 || len(duty.Effects) == 0 || slices.ContainsFunc(duty.Effects, func(effect string) bool {
		return effect != atlas.EffRead
	}) {
		return -1
	}
	return runStewardCommand(ctx, nil, nil, duty.Command...)
}

// runStewardCommand invokes the current binary without an interactive terminal.
func runStewardCommand(ctx context.Context, output io.Writer, env []string, args ...string) int {
	exe, err := os.Executable()
	if err != nil {
		return -1
	}
	// No terminal input and no output is passed to the agent as instructions.
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = env
	cmd.Stdout = output
	cmd.WaitDelay = time.Second
	var contain repairContain
	contain.prepare(cmd)
	if err := cmd.Start(); err != nil {
		return -1
	}
	if err := contain.attach(cmd); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return -1
	}
	defer contain.finish()
	_ = cmd.Wait()
	return cmd.ProcessState.ExitCode()
}

// dutyOutputTail passes a duty's diagnostics through to the session log and
// keeps the last dutyOutputLimit bytes for the duty journal.
type dutyOutputTail struct {
	w   io.Writer
	mu  sync.Mutex
	buf []byte
}

const dutyOutputLimit = 2048

func (t *dutyOutputTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - dutyOutputLimit; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	t.mu.Unlock()
	return t.w.Write(p)
}

func (t *dutyOutputTail) take() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := strings.TrimSpace(string(t.buf))
	t.buf = t.buf[:0]
	return text
}

// withDutyErrors adds each latest run's journaled error text.
func withDutyErrors(dir string, last []steward.DutyRun) []stewardDutyRun {
	errText := map[string]string{}
	if data, err := os.ReadFile(filepath.Join(dir, "duty-runs.jsonl")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			var r stewardDutyRun
			if json.Unmarshal([]byte(line), &r) == nil {
				errText[r.Name+"\x00"+r.FinishedAt.String()] = r.Error
			}
		}
	}
	runs := make([]stewardDutyRun, len(last))
	for i, r := range last {
		runs[i] = stewardDutyRun{DutyRun: r, Error: errText[r.Name+"\x00"+r.FinishedAt.String()]}
	}
	return runs
}
