package agentos

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/room"
)

const messageCommands = `[{"name":"mb"},{"name":"inbox"}]`

func TestMessagePack(t *testing.T) {
	old := os.Getenv("MESSAGE_BASE")
	if old == "" {
		t.Skip("set MESSAGE_BASE to the pre-move installation directory")
	}
	for _, role := range []string{"person", "agent", "script"} {
		t.Run(role, func(t *testing.T) {
			var want string
			for _, mode := range []string{"before", "builtin", "pack", "changed"} {
				dir := old
				if mode != "before" {
					dir = os.Getenv("MESSAGE_BUILD")
					if dir == "" {
						break
					}
				}
				t.Run(mode, func(t *testing.T) {
					f := newPackFixture(t)
					home := os.Getenv("HOME")
					t.Setenv("MESSAGE_CASE", role)
					board := filepath.Join(home, "board")
					t.Setenv("BASHY_MB_DIR", board)
					t.Setenv("BASHY_ROOM_DIR", filepath.Join(home, "room"))
					t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
					t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(dir, "cache"))
					if role == "agent" {
						card := room.Card{ID: "fixture", Nick: "worker", PID: os.Getppid(), Tool: "codex"}
						packCheck(t, card.RecordDispatch(os.Getpid(), "worker"))
					}
					exe := filepath.Join(dir, "bashy")
					read := func(path string) []byte { b, e := os.ReadFile(path); packCheck(t, e); return b }
					digest := sha256.Sum256(read(exe))
					if mode == "pack" || mode == "changed" {
						f.install(secondPack, messageCommands, read(filepath.Join(dir, "yoke")))
					}
					if mode == "changed" {
						f.install("v0.3.0", messageCommands, read(filepath.Join(dir, "changed")))
					}
					var log strings.Builder
					for index, args := range [][]string{{"mb", "post", "fixture-message"}, {"inbox", "--peek"}, {"inbox", "--wait", "-1s"}, {"mb", "invalid-fixture"}} {
						if role == "script" {
							args = append([]string{"-c", `"$0" "$@"`, exe}, args...)
						}
						cmd := exec.Command(exe, args...)
						cmd.Dir = home
						cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "BASHY_OFFLINE=1", "BASHY_HELP_FORMAT=classic", "GOFLAGS=")
						var out, errout bytes.Buffer
						cmd.Stdout, cmd.Stderr = &out, &errout
						err := cmd.Run()
						if cmd.ProcessState == nil {
							t.Fatal(err)
						}
						if cmd.ProcessState.ExitCode() != []int{0, 0, 1, 1}[index] {
							t.Fatalf("%v: %v %s %s", args, err, out.String(), errout.String())
						}
						fmt.Fprintf(&log, "%d %q %q\n", cmd.ProcessState.ExitCode(), out.String(), errout.String())
					}
					t.Log(log.String())
					records := string(read(filepath.Join(board, "posts.jsonl")))
					if !strings.Contains(records, "fixture-message") || role == "agent" && !strings.Contains(records, `"from":"worker"`) {
						t.Fatal(records)
					}
					got := regexp.MustCompile(`"(id|at)":"[^"]+"`).ReplaceAllString(log.String()+records, `"$1":"generated"`)
					got = regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.]+Z`).ReplaceAllString(got, "timestamp")
					t.Log(records)
					if sha256.Sum256(read(exe)) != digest {
						t.Fatal("host changed")
					}
					switch mode {
					case "before":
						want = got
					case "changed":
						if !strings.Contains(got, "changed-mb") {
							t.Fatal("changed mb not selected")
						}
					default:
						if got != want {
							t.Errorf("want %s", want)
						}
					}
				})
			}
		})
	}
}
