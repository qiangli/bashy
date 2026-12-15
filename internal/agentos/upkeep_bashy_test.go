package agentos

import (
	"context"
	"errors"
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
			read := func(path string) string {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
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
