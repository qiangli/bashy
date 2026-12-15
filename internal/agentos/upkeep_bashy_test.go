package agentos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/todo"
)

func TestUpkeepBashyStart(t *testing.T) {
	for _, scenario := range []string{"pass", "probe", "changed", "disabled", "fetch", "notify", "denied", "unverifiable", "leased", "sealed", "tampered", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			f := upkeepFixture(t)
			t.Setenv(stewardCheckEnv, "")
			oldApprove, oldProbe := approveBashy, probeBashy
			t.Cleanup(func() { approveBashy, probeBashy = oldApprove, oldProbe })
			read := upkeepReader(t)
			write := func(path, data string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			approvals, probes := 0, 0
			approveBashy = func(_ context.Context, tool, from, to, sum, undo string, id *string) error {
				approvals++
				if tool != "bashy" || from != "v1.1.0" || to != f.latest || len(sum) != 64 || !strings.Contains(undo, from) {
					t.Fatal(tool, from, to, sum, undo)
				}
				if scenario == "denied" {
					return errors.New("no")
				}
				return nil
			}
			probeBashy = func(_ context.Context, exe, tag string) error {
				probes++
				if exe != f.exe() || tag != f.latest || read(exe) != releaseBinaryName()+" "+tag {
					t.Fatal(exe, tag)
				}
				if scenario == "probe" {
					return errors.New("bad probe")
				}
				return nil
			}
			mode := "apply"
			switch scenario {
			case "leased":
				write(filepath.Join(os.Getenv("BASHY_HOME"), "fleet", "pool", "state.json"), `{"sessions":[{"agent":{"tool":"bashy"},"lease":"busy"}]}`)
			case "sealed":
				updateSealedOrOffline = func() bool { return true }
			case "fetch", "notify":
				mode = scenario
			case "unverifiable":
				updateFetchMembers = func(context.Context, string) (map[string]string, error) { return nil, errors.New("missing checksum") }
			}
			if scenario == "unverifiable" {
				if err := upkeepPass(t.Context(), io.Discard, upkeepOptions{}, upkeepTargets()); err == nil {
					t.Fatal("allowed unverifiable release")
				}
			} else {
				upkeepCLI(t, "run", "--mode", mode)
			}
			if read(f.exe()) != "old bashy" || probes != 0 {
				t.Fatal("early swap")
			}
			switch scenario {
			case "changed":
				write(f.exe(), "replacement")
			case "expired":
				aged := time.Now().Add(-8 * 24 * time.Hour)
				if err := os.Chtimes(f.exe()+".next.json", aged, aged); err != nil {
					t.Fatal(err)
				}
			case "tampered":
				write(f.exe()+".next", "changed")
			case "disabled":
				t.Setenv("BASHY_UPKEEP", "off")
			}
			err := activateBashy(t.Context())
			if (scenario == "probe" || scenario == "tampered") != (err != nil) {
				t.Fatal(err)
			}
			log := upkeepCLI(t, "log")
			switch scenario {
			case "pass", "probe":
				if read(f.exe()+".previous") != "old bashy" || approvals != 1 || probes != 1 || !strings.Contains(log, `"step":"verify"`) {
					t.Fatal(log)
				}
				st, _ := todo.UserStore("steward")
				rows, err := st.List()
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "pass" {
					if read(f.exe()) == "old bashy" || len(rows) != 1 || rows[0].Status != "done" || !strings.Contains(log, `"result":"applied"`) {
						t.Fatal(log)
					}
				} else {
					if read(f.exe()) != "old bashy" || len(rows) != 2 || !strings.Contains(log, `"step":"rollback"`) {
						t.Fatal(log)
					}
					if out := upkeepCLI(t, "run"); !strings.Contains(out, "quarantined") || len(f.fetches) != 1 {
						t.Fatal(out)
					}
				}
			case "changed":
				if read(f.exe()) != "replacement" {
					t.Fatal("overwrote new installation")
				}
			default:
				if probes != 0 || read(f.exe()) != "old bashy" {
					t.Fatal(log)
				}
				if scenario == "fetch" && (len(f.fetches) != 1 || approvals != 0) {
					t.Fatal("wrong fetch")
				}
				if (scenario == "leased" || scenario == "notify" || scenario == "sealed") && len(f.fetches) != 0 {
					t.Fatal("unexpected fetch")
				}
			}
		})
	}
}

func TestUpkeepBashyProbe(t *testing.T) {
	for _, tc := range []struct {
		banner, output string
		pass           bool
	}{
		{"shell-bashy-1.2.0 (test)", "42", true},
		{"shell-bashy-1.2.1 (test)", "42", false},
		{"shell-bashy-1.2.0 (test)", "", false},
	} {
		calls := 0
		err := checkBashyProbe("v1.2.0", func(args ...string) (string, error) {
			calls++
			if args[0] == "--version" {
				return tc.banner, nil
			}
			if !strings.Contains(strings.Join(args, " "), " -c ") {
				t.Fatal(args)
			}
			return tc.output, nil
		})
		if (err == nil) != tc.pass || tc.pass && calls != 2 {
			t.Fatal(tc, err, calls)
		}
	}
}

func upkeepReader(t *testing.T) func(string) string {
	return func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func TestUpkeepBashyLoop(t *testing.T) {
	f := upkeepFixture(t)
	t.Setenv("HOME", f.dir)
	t.Setenv("USERPROFILE", f.dir)
	t.Setenv(stewardCheckEnv, "")
	for k := range upkeepDefaults {
		t.Setenv("BASHY_UPKEEP_"+strings.ToUpper(k), "")
		t.Setenv("BASHY_UPKEEP_BASHY_"+strings.ToUpper(k), "")
	}
	t.Setenv("BASHY_UPKEEP_ATTEMPTS", "1")
	t.Setenv("BASHY_UPKEEP_COOLDOWN", "0s")
	read := upkeepReader(t)
	run := func(cmd string) upkeepRun {
		t.Helper()
		var r upkeepRun
		if err := json.Unmarshal([]byte(upkeepCLI(t, cmd, "--json")), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	oldApprove, oldProbe := approveBashy, probeBashy
	t.Cleanup(func() { approveBashy, probeBashy = oldApprove, oldProbe })
	approvals, probes, summaries := 0, 0, 0
	const bad = "v1.3.0"
	candidate := func(tag string) string { return releaseBinaryName() + " " + tag }
	approveBashy = func(_ context.Context, tool, from, to, sum, _ string, _ *string) error {
		approvals++
		if tool != "bashy" || from != updateCurrentVersion() || to != f.latest || sum != fmt.Sprintf("%x", sha256.Sum256([]byte(candidate(to)))) {
			t.Fatal("unexpected approval", tool, from, to, sum)
		}
		return nil
	}
	probeBashy = func(_ context.Context, exe, tag string) error {
		probes++
		if exe != f.exe() || tag != f.latest || read(exe) != candidate(tag) {
			t.Fatal("wrong probe target", exe, tag)
		}
		return checkBashyProbe(tag, func(args ...string) (string, error) {
			if args[0] == "--version" {
				return "shell-bashy-" + tag, nil
			}
			if tag == bad {
				return "41", nil
			}
			return "42", nil
		})
	}
	upkeepSummary = func(key, reason string) error {
		summaries++
		if key != "bashy:"+bad || reason != "attempts spent" {
			t.Fatal(key, reason)
		}
		return nil
	}
	stage := func() string {
		t.Helper()
		before, priorProbes := read(f.exe()), probes
		r := run("run")
		if r.Latest != f.latest || r.Root == "" || r.Step != "stage" {
			t.Fatal("expected pending upgrade", r)
		}
		if read(f.exe()) != before || read(f.exe()+".next") != candidate(f.latest) || probes != priorProbes {
			t.Fatal("expected only the staged binary to change", f.latest)
		}
		return r.Root
	}
	good := f.latest
	first := stage()
	if err := activateBashy(t.Context()); err != nil {
		t.Fatal(err)
	}
	if read(f.exe()) != candidate(good) || probes != 1 {
		t.Fatal("first swap or probe failed")
	}
	// The next process reports the version that just passed its probe.
	updateCurrentVersion = func() string { return good }
	if r := run("status"); r.Root != first || r.Current != good || r.Result != "applied" {
		t.Fatal(r)
	}

	f.latest = bad
	root := stage()
	if err := activateBashy(t.Context()); err == nil || !strings.Contains(err.Error(), "shell probe failed") {
		t.Fatal("expected shell probe failure", err)
	}
	r := run("status")
	b := r.Budgets[bad]
	if read(f.exe()) != candidate(good) || b == nil || b.Staged || !b.Quarantined {
		t.Fatal("expected rollback and quarantine", r)
	}
	for _, suffix := range []string{".next", ".next.json"} {
		if _, err := os.Stat(f.exe() + suffix); !os.IsNotExist(err) {
			t.Fatal("pending upgrade after rollback", suffix, err)
		}
	}
	if r.Step != "stop" || b.Attempts != 0 || b.Stopped != "attempts spent" {
		t.Fatal("expected exhausted budget", r)
	}
	if root == first || r.Root != root || b.Root != root || len(b.Findings) != 1 {
		t.Fatal("expected one finding for the failed upgrade", r)
	}
	if next := run("run"); next.Result != "quarantined" || len(f.fetches) != 2 || approvals != 2 || probes != 2 || summaries != 1 {
		t.Fatal("unexpected retry or summary", next, f.fetches, approvals, probes, summaries)
	}
	st, err := todo.UserStore("steward")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := st.List()
	if err != nil || len(rows) != 3 {
		t.Fatal("expected two runs and one finding", rows, err)
	}
	for _, id := range b.Findings {
		child, err := st.Finding(id)
		if err != nil || child == nil || child.Parent != root || child.Kind != "bug" {
			t.Fatal(child, err)
		}
		if ok, err := upkeepChildAllowed(t.Context(), st, child); err != nil || ok {
			t.Fatal("spent budget allowed follow-up", ok, err)
		}
	}
}
