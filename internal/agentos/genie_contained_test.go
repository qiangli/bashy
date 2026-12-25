// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const containedGenieFake = `#!/bin/sh
set -eu
case "$1 $2" in
"llm session")
 case "$3" in
 open)
  printf '%s\n' "$@" > "$TRACE/open"
  shift 9
  label=$2
  case "$SCENARIO" in
   door) echo "door is down" >&2; exit 1;;
   malformed) echo oops; exit 0;;
  esac
  printf '{"label":"%s","socket":"/session.sock","token":"run-key","expires_at":"2030-01-01T00:00:00Z","models":["seat"]}\n' "$label"
  ;;
 close)
  echo "$4" >> "$TRACE/close"
  test "$SCENARIO" != close
  ;;
 *) exit 99;;
 esac;;
"contain --net")
 case "$SCENARIO" in
  slow) sleep 4;;
 esac
 printf '%s\n' "$@" > "$TRACE/contain"
 test "$OPENAI_API_KEY" = run-key
 case "$SCENARIO" in
  backend) exit 125;;
  signal) exec sleep 60;;
  slow) exec sleep 60;;
  failed) exit 23;;
 esac
 echo answer;;
"run --target")
 test "$3" = chat
 test "$GENIE_MODEL_ID" = seat && test "$GENIE_EXTERNAL_MODEL" = seat || exit 30
 test "$GENIE_EXTERNAL_CONTEXT" = 32768 && test "$OPENAI_API_KEY" = run-key || exit 31
 test "$OPENAI_BASE_URL" = "http://127.0.0.1:$EXPECTED_PORT/v1" || exit 32
 test "$GENIE_YCODE_SESSION" = label || exit 33
 if test "$GENIE_MODE" = chat; then
  test "$(cat)" = 'one task' || exit 34
  echo DONE
 else
  test "$5 $6 $7" = 'show label --json' || exit 35
  echo '{"messages":[{"role":"user","content":[{"type":"text","text":"task"}]},{"role":"assistant","content":[{"type":"text","text":"substantive answer"}]},{"role":"assistant","content":[{"type":"text","text":"DONE"}]}]}'
 fi;;
*) exit 99;;
esac
`

func setupContainedGenie(t *testing.T, scenario string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX command fakes")
	}
	dir := t.TempDir()
	self := filepath.Join(dir, "fake")
	if err := os.WriteFile(self, []byte(containedGenieFake), 0700); err != nil {
		t.Fatal(err)
	}
	bar := filepath.Join(dir, "genie.bar")
	if err := os.WriteFile(bar, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GENIE_BAR", bar)
	t.Setenv("BASHY_HOME", dir)
	t.Setenv("BASHY_SELF", self)
	t.Setenv("TRACE", dir)
	t.Setenv("SCENARIO", scenario)
	return dir
}

func TestGenieContainedComposition(t *testing.T) {
	for _, tc := range []struct {
		scenario, selector string
		code               int
		refusal            string
	}{
		{"success", "seat", 0, ""}, {"band", "L4", 0, ""}, {"door", "seat", 1, "bashy llm up"}, {"scope", "other", 1, "select a served binding"}, {"malformed", "seat", 1, "session door version"}, {"backend", "seat", 125, "enforcing containment backend"}, {"failed", "seat", 23, "exit status 23"}, {"close", "seat", 1, "bashy llm session close"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			dir := setupContainedGenie(t, tc.scenario)
			realGo := genieSandboxGo
			genieSandboxGo = func() (string, string, error) { return "/sdk/go/bin/go", "/sdk/go", nil }
			t.Cleanup(func() { genieSandboxGo = realGo })
			var out, diag bytes.Buffer
			task := "literal ; $workspace"
			code, err := runContainedGenie(context.Background(), tc.selector, dir, task, &out, &diag)
			if code != tc.code || (err == nil) != (tc.refusal == "") || (err != nil && !strings.Contains(err.Error(), tc.refusal)) {
				t.Fatalf("code=%d err=%v stderr=%s", code, err, &diag)
			}
			read := func(file string) string {
				b, e := os.ReadFile(filepath.Join(dir, file))
				if e != nil {
					t.Fatal(e)
				}
				return string(b)
			}
			label := strings.TrimSuffix(read("close"), "\n")
			flag := "--model"
			if tc.selector == "L4" {
				flag = "--band"
			}
			want := []string{"llm", "session", "open", flag, tc.selector, "--ttl", "30m", "--max-requests", "200", "--label", label, "--json"}
			if got := strings.Split(strings.TrimSuffix(read("open"), "\n"), "\n"); !reflect.DeepEqual(got, want) {
				t.Fatalf("session open %q", got)
			}
			record := read(filepath.Join("genie", "runs", label+".json"))
			var rec containedGenieRecord
			if json.Unmarshal([]byte(record), &rec) != nil || strings.Contains(record, "run-key") || rec.Dir != dir || rec.Label != label {
				t.Fatal(record)
			}
			if code == 0 {
				got := strings.Split(strings.TrimSuffix(read("contain"), "\n"), "\n")
				if len(got) < 9 {
					t.Fatalf("short contain command %q", got)
				}
				port := got[8]
				if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
					t.Fatalf("invalid loopback port %q", port)
				}
				want = []string{"contain", "--net", "deny", "--dir", dir, "--socket", "/session.sock", "--loopback", port, "--ro", os.Getenv("GENIE_BAR"), "--ro", "/sdk/go", "--env", "OPENAI_API_KEY", "--env", "BASHPP_GO", "--", os.Getenv("BASHY_SELF"), "genie", "--session-launcher", "/session.sock", port, os.Getenv("GENIE_BAR"), "seat", label, task}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("contain %q", got)
				}
				if rec.Binding != "seat" || (flag == "--band" && rec.Band != "L4") || rec.Exit != 0 || rec.MaxRequests != 200 || rec.ExpiresAt == "" || rec.Sandbox == "" || !reflect.DeepEqual(rec.Models, []string{"seat"}) || out.String() != "answer\n" {
					t.Fatalf("%s output %q", record, &out)
				}
			} else if tc.scenario != "close" && rec.Exit != code {
				t.Fatal(record)
			}
			if tc.scenario == "scope" || tc.scenario == "door" || tc.scenario == "malformed" {
				if _, e := os.Stat(filepath.Join(dir, "contain")); !os.IsNotExist(e) {
					t.Fatal("unexpected contain invocation")
				}
			}
		})
	}
}

func TestGenieContainedLauncher(t *testing.T) {
	setupContainedGenie(t, "launch")
	t.Setenv("OPENAI_API_KEY", "run-key")
	port, err := genieLoopbackPort()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("EXPECTED_PORT", port)
	var code int
	out := captureStdout(t, func() {
		code = launchContainedGenie([]string{"/session.sock", port, "genie.bar", "seat", "label", "one task"})
	})
	if code != 0 || out != "substantive answer\n" {
		t.Fatalf("code=%d output=%q", code, out)
	}
}

func TestGenieContainedSignal(t *testing.T) {
	checkGenieInterrupt(t, "signal", 15*time.Second)
}

// TestGenieContainedSignalSlowStart pins where the interrupt budget
// starts. The rc.59 and rc.60 lanes lost the run to a 15 s context that
// began at the child's process birth: a loaded first start (11.8 s idle,
// longer at host load 44) consumed it and the context killed the child
// before the interrupt was ever sent. Scaled down: a start slower than
// the whole budget still gets its full interrupt phase once the child
// reaches containment.
func TestGenieContainedSignalSlowStart(t *testing.T) {
	checkGenieInterrupt(t, "slow", 3*time.Second)
}

// checkGenieInterrupt runs the contained genie child, interrupts it once
// it reaches the containment step, and checks the shutdown contract:
// exit 130, the session closed, the run record carrying the exit.
//
// The interrupt budget starts at the containment marker, not at the
// child's birth: the child is a re-exec of this test binary, and its
// cold start is whatever the host makes of it (the bug this guards
// against). The readiness wait itself is bounded by this test's own
// remaining deadline, with a stall fallback for deadline-less runs.
func checkGenieInterrupt(t *testing.T, scenario string, interruptBudget time.Duration) {
	if os.Getenv("GENIE_TEST_SIGNAL_CHILD") == "1" {
		os.Exit(dispatchGenie([]string{"--contained", "task"}))
	}
	dir := setupContainedGenie(t, scenario)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGenieContainedSignal$")
	cmd.Env = append(os.Environ(), "GENIE_TEST_SIGNAL_CHILD=1")
	var diag bytes.Buffer
	cmd.Stderr = &diag
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stall := 60 * time.Second
	if d, ok := t.Deadline(); ok {
		if until := time.Until(d) - interruptBudget - 5*time.Second; until > 0 {
			stall = until
		}
	}
	stallDeadline := time.Now().Add(stall)
	for {
		if _, err := os.Stat(filepath.Join(dir, "contain")); err == nil {
			break
		}
		if time.Now().After(stallDeadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("child never reached containment within %s; stderr:\n%s", stall, &diag)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The budget governs the interrupt phase from readiness onward; the
	// context kill it arms is a shutdown overrun, not a cold-start cut.
	budget := time.AfterFunc(interruptBudget, cancel)
	defer budget.Stop()
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		cmd.Wait()
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || cmd.ProcessState.ExitCode() != 130 {
		t.Fatalf("interrupt: %v %s", err, &diag)
	}
	data, err := os.ReadFile(filepath.Join(dir, "close"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := os.ReadFile(filepath.Join(dir, "genie", "runs", strings.TrimSpace(string(data))+".json"))
	if err != nil || !strings.Contains(string(record), `"exit":130`) {
		t.Fatalf("record=%s err=%v", record, err)
	}
}

func TestGenieSessionForward(t *testing.T) {
	// Unix socket paths are short on Darwin, independent of the test name.
	dir, err := os.MkdirTemp("", "gf")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	door := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/v1/chat/completions?stream=1" || r.Header.Get("Authorization") != "Bearer run-key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		io.Copy(w, r.Body)
	})}
	go door.Serve(ln)
	defer door.Close()
	port, err := genieLoopbackPort()
	if err != nil {
		t.Fatal(err)
	}
	url, stop, err := genieSessionForward(socket, port)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if url != "http://127.0.0.1:"+port+"/v1" {
		t.Fatal(url)
	}
	req, err := http.NewRequest(http.MethodPost, url+"/chat/completions?stream=1", strings.NewReader("test request"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer run-key")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || string(body) != "test request" {
		t.Fatalf("relay: %d %q %v", resp.StatusCode, body, err)
	}
	for _, unavailable := range []string{"0", port} {
		if _, closeProxy, err := genieSessionForward(socket, unavailable); err == nil {
			closeProxy()
			t.Fatalf("accepted unavailable port %s", unavailable)
		}
	}
}
