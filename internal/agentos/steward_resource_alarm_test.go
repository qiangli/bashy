package agentos

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/resources"
)

type fakeResourceAlarm struct {
	events           []resources.Event
	usedAfterReclaim float64
	reclaims         int
	handoffs         []string
}

func (f *fakeResourceAlarm) deps() resourceAlarmDeps {
	return resourceAlarmDeps{
		watch: func(context.Context, io.Writer) ([]resources.Event, error) { return f.events, nil },
		reclaim: func(context.Context) int {
			f.reclaims++
			return 0
		},
		sample: func(context.Context) (*resources.System, error) {
			total := uint64(100 << 30)
			used := uint64(float64(total) * f.usedAfterReclaim / 100)
			return &resources.System{Host: "box", Disks: []resources.Disk{{
				Mount: "/", TotalBytes: total, UsedBytes: used, FreeBytes: total - used, UsedPercent: f.usedAfterReclaim,
			}}}, nil
		},
		observe: func(_ context.Context, args ...string) string { return "<" + strings.Join(args, " ") + ">" },
		fix: func(_ context.Context, evidence string) error {
			f.handoffs = append(f.handoffs, evidence)
			return nil
		},
	}
}

// diskEvent builds the event the real watcher emits for a root disk at
// usedPct, so resource and metric names match the live sample.
func diskEvent(t *testing.T, usedPct float64, typ string) resources.Event {
	t.Helper()
	total := uint64(100 << 30)
	used := uint64(float64(total) * usedPct / 100)
	sys := &resources.System{Host: "box", Disks: []resources.Disk{{
		Mount: "/", TotalBytes: total, UsedBytes: used, FreeBytes: total - used, UsedPercent: usedPct,
	}}}
	for _, ev := range resources.NewWatcher(resources.DefaultWatchConfig()).Observe(time.Now(), sys) {
		if ev.Unit == "percent" {
			switch typ {
			case "renotify":
				ev.Type, ev.Renotify = typ, true
			case "clear":
				ev.Type, ev.From, ev.To, ev.Level = typ, ev.Level, resources.LevelNormal, resources.LevelNormal
			}
			return ev
		}
	}
	t.Fatalf("no disk event at %.0f%% used", usedPct)
	return resources.Event{}
}

func TestStewardHasResourceAlarmDuty(t *testing.T) {
	for _, duty := range stewardDuties {
		if duty.Name == "resource-alarm" {
			if duty.Interval <= 0 || duty.Interval > 15*time.Minute {
				t.Fatalf("interval = %s", duty.Interval)
			}
			return
		}
	}
	t.Fatal("resource-alarm duty is missing")
}

func TestResourceAlarmCriticalDiskStartsOneHandoffWithEvidence(t *testing.T) {
	t.Setenv("BASHY_FIX", "")
	f := &fakeResourceAlarm{events: []resources.Event{diskEvent(t, 97, "")}, usedAfterReclaim: 97}
	var errW bytes.Buffer
	if code := stewardResourceAlarm(context.Background(), &errW, f.deps()); code != 0 {
		t.Fatalf("exit %d: %s", code, errW.String())
	}
	if f.reclaims != 1 || len(f.handoffs) != 1 {
		t.Fatalf("reclaims=%d handoffs=%d", f.reclaims, len(f.handoffs))
	}
	for _, want := range []string{
		"level=critical", "metric=", "host=box", // the alarm
		"<resources system --json>", // the live system view
		"<resources usage --json>",  // attributed workloads and directories
		"<otel failed --since ",     // failed commands of the window
		"tagged delete",             // the decision rule travels with the evidence
	} {
		if !strings.Contains(f.handoffs[0], want) {
			t.Errorf("evidence lacks %q:\n%s", want, f.handoffs[0])
		}
	}
}

func TestResourceAlarmStartsNoHandoff(t *testing.T) {
	t.Setenv("BASHY_FIX", "")
	for _, tc := range []struct {
		name         string
		events       []resources.Event
		after        float64
		wantReclaims int
	}{
		{"warning", []resources.Event{diskEvent(t, 88, "")}, 88, 1},
		{"cleared by the reclamation pass", []resources.Event{diskEvent(t, 97, "")}, 40, 1},
		{"clear event", []resources.Event{diskEvent(t, 97, "clear")}, 40, 0},
		{"re-notify of a still-alarming resource", []resources.Event{diskEvent(t, 97, "renotify")}, 97, 1},
		{"quiet sample", nil, 40, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeResourceAlarm{events: tc.events, usedAfterReclaim: tc.after}
			var errW bytes.Buffer
			if code := stewardResourceAlarm(context.Background(), &errW, f.deps()); code != 0 {
				t.Fatalf("exit %d: %s", code, errW.String())
			}
			if len(f.handoffs) != 0 {
				t.Fatalf("started a handoff:\n%s", f.handoffs[0])
			}
			if f.reclaims != tc.wantReclaims {
				t.Fatalf("reclaims = %d, want %d", f.reclaims, tc.wantReclaims)
			}
		})
	}
}

func TestResourceAlarmFixOffPrintsTheHandoffLine(t *testing.T) {
	t.Setenv("BASHY_FIX", "off")
	f := &fakeResourceAlarm{events: []resources.Event{diskEvent(t, 97, "")}, usedAfterReclaim: 97}
	var errW bytes.Buffer
	if code := stewardResourceAlarm(context.Background(), &errW, f.deps()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(f.handoffs) != 0 || !strings.Contains(errW.String(), "bashy fix --file") {
		t.Fatalf("handoffs=%d stderr=%q", len(f.handoffs), errW.String())
	}
}
