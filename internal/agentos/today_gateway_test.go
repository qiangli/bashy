// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
)

func buildTestBashyBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bashy")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "../../cmd/bashy")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/bashy: %v\n%s", err, out)
	}
	return bin
}

// runDetached executes bin with args and env in a grandchild whose parent
// process exits immediately, reparenting it to PID 1 so no agent ancestor
// process masks an approval bypass.
func runDetached(t *testing.T, bin string, args []string, env []string) (stdout, stderr string, exitCode int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("detached double-fork parent test runs on Unix")
	}
	work := t.TempDir()
	outFile := filepath.Join(work, "stdout")
	errFile := filepath.Join(work, "stderr")
	codeFile := filepath.Join(work, "code")
	doneFile := filepath.Join(work, "done")

	// Build a minimal POSIX shell launcher that double-forks and writes
	// stdout, stderr, exit code, and a completion marker.
	var quoted strings.Builder
	quoteSH := func(s string) string {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	quoted.WriteString(quoteSH(bin))
	for _, a := range args {
		quoted.WriteByte(' ')
		quoted.WriteString(quoteSH(a))
	}
	inner := fmt.Sprintf(
		`sleep 0.1; if [ "$PPID" != "1" ]; then echo "test setup error: expected detached ppid=1, got $PPID" >%s; echo 99 >%s; : >%s; exit 0; fi; %s >%s 2>%s; printf '%%s' "$?" >%s; : >%s`,
		quoteSH(errFile), quoteSH(codeFile), quoteSH(doneFile),
		quoted.String(),
		quoteSH(outFile), quoteSH(errFile), quoteSH(codeFile), quoteSH(doneFile),
	)
	script := fmt.Sprintf(`( /bin/sh -c %s </dev/null >/dev/null 2>&1 & )`, quoteSH(inner))
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("detached launcher failed: %v\n%s", err, out)
	}

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(doneFile); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(doneFile); err != nil {
		t.Fatalf("detached command timed out waiting for completion")
	}
	outBytes, _ := os.ReadFile(outFile)
	errBytes, _ := os.ReadFile(errFile)
	codeBytes, err := os.ReadFile(codeFile)
	if err != nil {
		t.Fatalf("read detached exit code: %v", err)
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(codeBytes)))
	if err != nil {
		t.Fatalf("parse detached exit code %q: %v", string(codeBytes), err)
	}
	return string(outBytes), string(errBytes), code
}

// TestGatewayTodayAnswerRefusedDetachedParent reproduces the exact detached-
// parent wide-cap attempt against a risky request: under a gateway cap,
// `today answer ID allow` must be refused in part 1a alone and leave the
// request pending.
func TestGatewayTodayAnswerRefusedDetachedParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached double-fork parent test runs on Unix")
	}
	bin := buildTestBashyBinary(t)
	home := t.TempDir()
	bashyHome := filepath.Join(home, ".bashy")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", bashyHome)

	// Raise a risky approval request in the throwaway home using the built binary
	// with a clean environment (matching the real machine state).
	raiseEnv := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"BASHY_HOME=" + bashyHome,
		"TMPDIR=" + t.TempDir(),
		"USER=owner",
		"PATH=/usr/bin:/bin",
	}
	raiseCmd := exec.Command(bin, "approve", "request", "--kind", "approval", "--risk", "security", "--title", "Security rule change", "--json")
	raiseCmd.Env = raiseEnv
	raiseOut, err := raiseCmd.Output()
	if err != nil {
		t.Fatalf("approve request: %v", err)
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raiseOut, &req); err != nil || req.ID == "" {
		t.Fatalf("parse approve request JSON %q: %v", string(raiseOut), err)
	}
	if _, decided := ask.LoadDecision(req.ID); decided {
		t.Fatalf("fresh request %s already decided", req.ID)
	}

	shippedDir, err := filepath.Abs(filepath.Join("..", "..", "bundled", "today"))
	if err != nil {
		t.Fatal(err)
	}
	shippedToday := filepath.Join(shippedDir, "today.bsh")
	shippedEngine := filepath.Join(shippedDir, "runner", "engine.bsh")

	// Clean environment with NO agent markers and wide cap matching today's
	// registration (read, write, exec, net, persist, pure).
	detachedEnv := append(raiseEnv, EnvGatewayCap+"=exec,net,persist,pure,read,write")

	cases := []struct {
		name string
		args []string
	}{
		{
			name: "shell_handoff_engine_bsh",
			args: []string{"-c", fmt.Sprintf("export BASHY_TODAY_TEMPLATE_DIR=%s; %s --bashsharp %s answer %s allow", shippedDir, bin, shippedEngine, req.ID)},
		},
		{
			name: "direct_today_bsh",
			args: []string{"--bashsharp", shippedToday, "answer", req.ID, "allow"},
		},
		{
			name: "direct_engine_bsh",
			args: []string{"--bashsharp", shippedEngine, "answer", req.ID, "allow"},
		},
		{
			name: "direct_today_subcommand",
			args: []string{"today", "answer", req.ID, "allow"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runDetached(t, bin, tc.args, detachedEnv)
			if code != capDeniedStatus {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, capDeniedStatus, stdout, stderr)
			}
			if !strings.Contains(strings.ToLower(stderr), "propose_answer") {
				t.Fatalf("refusal missing guidance naming propose_answer:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
			}
			if d, decided := ask.LoadDecision(req.ID); decided {
				t.Fatalf("request %s was answered (%+v); must stay pending", req.ID, d)
			}
		})
	}

	// Verify `seen` is also refused and writes no last_seen file.
	t.Run("seen_refused_writes_nothing", func(t *testing.T) {
		stdout, stderr, code := runDetached(t, bin, []string{"--bashsharp", shippedToday, "seen"}, detachedEnv)
		if code != capDeniedStatus {
			t.Fatalf("today seen exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, capDeniedStatus, stdout, stderr)
		}
		if !strings.Contains(strings.ToLower(stderr), "at the machine") {
			t.Fatalf("today seen refusal missing guidance:\n%s", stderr)
		}
		mark := filepath.Join(bashyHome, "apps", "today", "last_seen")
		if _, err := os.Stat(mark); !os.IsNotExist(err) {
			t.Fatalf("today seen created %s despite gateway cap refusal", mark)
		}
	})
}
