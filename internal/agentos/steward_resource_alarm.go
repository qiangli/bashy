package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/resources"
)

const resourceAlarmInterval = 5 * time.Minute

// resourceAlarmDeps are the duty's effects, replaced by fakes in tests.
type resourceAlarmDeps struct {
	watch   func(context.Context, io.Writer) ([]resources.Event, error) // bashy resources watch --once
	reclaim func(context.Context) int                                   // bashy resources pressure evaluate
	sample  func(context.Context) (*resources.System, error)
	observe func(ctx context.Context, args ...string) string // read-only bashy command output
	fix     func(ctx context.Context, evidence string) error // bashy fix --file -
}

func liveResourceAlarmDeps(errW io.Writer) resourceAlarmDeps {
	return resourceAlarmDeps{
		watch: func(ctx context.Context, errW io.Writer) ([]resources.Event, error) {
			var out bytes.Buffer
			if err := resources.RunWatch(ctx, resources.WatchOptions{Once: true, JSON: true, Register: true}, errW, &out); err != nil {
				return nil, err
			}
			var events []resources.Event
			for dec := json.NewDecoder(&out); dec.More(); {
				var ev resources.Event
				if err := dec.Decode(&ev); err != nil {
					return events, err
				}
				events = append(events, ev)
			}
			return events, nil
		},
		reclaim: func(ctx context.Context) int {
			return runStewardCommand(ctx, nil, nil, "resources", "pressure", "evaluate")
		},
		sample: resources.WatchSampler,
		observe: func(ctx context.Context, args ...string) string {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			var out bytes.Buffer
			code := runStewardCommand(ctx, &out, nil, args...)
			text := out.String()
			if len(text) > 8192 {
				text = text[:8192] + "\n[output truncated]"
			}
			if code != 0 {
				return fmt.Sprintf("unavailable (exit %d) %s", code, text)
			}
			return text
		},
		fix: func(ctx context.Context, evidence string) error {
			cmd := newFixCmd()
			cmd.SetArgs([]string{"--file", "-"})
			cmd.SetIn(strings.NewReader(evidence))
			cmd.SetOut(errW)
			cmd.SetErr(errW)
			return cmd.ExecuteContext(ctx)
		},
	}
}

// stewardResourceAlarm samples the watched resources once, runs the
// policy-gated reclamation pass on pressure, and hands a critical alarm the
// pass did not clear to bashy fix. Only a new alarm transition hands off: the
// watcher's persisted state turns a still-alarming resource into re-notifies,
// which start no second agent.
func stewardResourceAlarm(ctx context.Context, errW io.Writer, d resourceAlarmDeps) int {
	events, err := d.watch(ctx, errW)
	if err != nil {
		fmt.Fprintf(errW, "steward: resource-alarm: %v; check the sampler with bashy resources system\n", err)
		return 1
	}
	var critical []resources.Event
	pressure := false
	for _, ev := range events {
		if ev.Type == "clear" || ev.Level == resources.LevelNormal {
			continue
		}
		pressure = true
		if ev.Type == "alarm" && ev.Level == resources.LevelCritical {
			critical = append(critical, ev)
		}
	}
	if !pressure {
		return 0
	}
	reclaimExit := d.reclaim(ctx)
	if len(critical) == 0 {
		return 0
	}
	sys, err := d.sample(ctx)
	if err != nil {
		sys = nil // an unreadable host does not clear an alarm
	}
	var open []string
	for _, ev := range critical {
		if resources.StillCritical(ev, sys) {
			line := resources.FormatEventLine(ev)
			if ev.Detail != "" {
				line += " (" + ev.Detail + ")"
			}
			open = append(open, line)
		}
	}
	if len(open) == 0 {
		return 0
	}
	evidence := fmt.Sprintf("Resource alarm: critical, and not cleared by bashy resources pressure evaluate (exit %d).\n%s\n"+
		"Decisions: freeing a cache the pressure policy allows is the release seat's call. "+
		"Any other deletion needs a request tagged delete that names the sizes, answered by the person.\n"+
		"Live system (bashy resources system --json):\n%s\n"+
		"Workloads and directories (bashy resources usage --json):\n%s\n"+
		"Failed commands (bashy otel failed --since %s):\n%s",
		reclaimExit, strings.Join(open, "\n"),
		d.observe(ctx, "resources", "system", "--json"),
		d.observe(ctx, "resources", "usage", "--json"),
		resourceAlarmInterval, d.observe(ctx, "otel", "failed", "--since", resourceAlarmInterval.String()))
	if strings.EqualFold(os.Getenv("BASHY_FIX"), "off") {
		fmt.Fprintf(errW, "steward: resource-alarm: BASHY_FIX=off, no repair started. Hand it off with bashy fix --file - and this evidence:\n%s\n", chat.SanitizeFixEvidence(evidence))
		return 0
	}
	fmt.Fprintln(errW, "steward: resource-alarm: requesting a repair with bashy fix --file -")
	if err := d.fix(ctx, evidence); err != nil {
		fmt.Fprintf(errW, "steward: resource-alarm: repair failed: %v; retry with bashy fix --file - and this evidence:\n%s\n", err, chat.SanitizeFixEvidence(evidence))
		return 1
	}
	return 0
}
