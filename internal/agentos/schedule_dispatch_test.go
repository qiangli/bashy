package agentos

import (
	"errors"
	"github.com/qiangli/coreutils/pkg/schedule"
	"github.com/qiangli/yoke/pkg/commandcobra"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/shape/slot"
)

func isolateScheduleDispatch(t *testing.T) string {
	t.Helper()
	for _, k := range []string{"BASHY_SELF", adapterSelfEnv, adapterExecEnv, invokedAsEnv} {
		t.Setenv(k, os.Getenv(k))
	}
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "BASHY_HOME": home, "BASHY_SCHEDULE_STATE": filepath.Join(home, "schedule.json"), adaptersRootEnv: "", adapterInprocEnv: "", delegateDepthEnv: "", delegateChainEnv: "", "VSC_PROFILE": ""} {
		t.Setenv(k, v)
	}
	roots, fetch := adapterCandidateRoots, adapterSourceFetch
	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error { return errors.New("unexpected schedule source fetch/build") }
	t.Cleanup(func() { adapterCandidateRoots, adapterSourceFetch = roots, fetch })
	return home
}

// A fresh install must use the already linked scheduler, not fetch/build its
// adapter. Missing sources and an empty adapter cache must not affect setup.
func TestScheduleFreshInstallCompilesNothing(t *testing.T) {
	home := isolateScheduleDispatch(t)
	t.Setenv(adapterCacheEnvKey, filepath.Join(home, "adapters"))
	fetches := 0
	adapterSourceFetch = func(string) error { fetches++; return errors.New("compilation would need sources") }
	for _, args := range [][]string{{"list", "--json"}, {"add", "--every", "15m", "--name", "fixture", "--", "echo", "fixture"}, {"list", "--json"}} {
		out, stderr, code := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", args)
		if code != 0 {
			t.Fatalf("%v: exit %d; %s%s", args, code, out, stderr)
		}
	}
	if fetches != 0 {
		t.Fatalf("source fetch/build attempted %d times", fetches)
	}
	if _, err := os.Stat(filepath.Join(home, "adapters")); !os.IsNotExist(err) {
		t.Fatalf("adapter cache touched: %v", err)
	}
}

func TestScheduleShapedChoiceWins(t *testing.T) {
	isolateScheduleDispatch(t)
	oldSelect, oldLaunch := shapeSlotSelect, shapeSlotLaunch
	t.Cleanup(func() { shapeSlotSelect, shapeSlotLaunch = oldSelect, oldLaunch })
	path := filepath.Join(t.TempDir(), "schedule-slot")
	if err := os.WriteFile(path, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	shapeSlotSelect = func(name string) (slot.Version, bool, error) {
		return slot.Version{Path: path}, name == "schedule", nil
	}
	called := false
	shapeSlotLaunch = func(p string, args, env []string) int {
		called = p == path && strings.Join(args, " ") == "schedule list --json"
		return 23
	}
	_, _, code := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", []string{"list", "--json"})
	if code != 23 || !called {
		t.Fatalf("shaped schedule lost: %d, %v", code, called)
	}
}

func TestScheduleDelegationGuardStillRefuses(t *testing.T) {
	isolateScheduleDispatch(t)
	t.Setenv(delegateDepthEnv, "8")
	_, stderr, code := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", []string{"list", "--json"})
	if code != 126 || !strings.Contains(stderr, "delegation limit") {
		t.Fatalf("guard: %d %s", code, stderr)
	}
}

func TestSchedulePackStillWins(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX stand-in program; precedence is platform independent")
	}
	isolateScheduleDispatch(t)
	f := newPackFixture(t)
	f.install("v0.2.0", `[{"name":"schedule"}]`, []byte("#!/bin/sh\necho pack-schedule\nexit 17\n"))
	old := frontDoorObserving.Swap(true)
	t.Cleanup(func() { frontDoorObserving.Store(old) })
	out, stderr, code := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", []string{"list", "--json"})
	if code != 17 || out != "pack-schedule\n" {
		t.Fatalf("pack lost: %d %q %q", code, out, stderr)
	}
}

func TestScheduleStandaloneOutputAndExitParity(t *testing.T) {
	isolateScheduleDispatch(t)
	for _, args := range [][]string{{"list", "--json"}, {"list", "--fields", "jobs"}, {"--help"}, {"not-a-command"}, {"add", "--every", "nonsense", "--", "echo", "fixture"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			wantOut, wantErr, want := captureShipped(t, func() int {
				return commandcobra.RunCobraArgs(schedule.NewScheduleCmd(), args, "", nil)
			})
			gotOut, gotErr, got := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", args)
			if got != want || gotOut != wantOut || gotErr != wantErr {
				t.Fatalf("exit %d/%d stdout %q/%q stderr %q/%q", got, want, gotOut, wantOut, gotErr, wantErr)
			}
		})
	}
}
