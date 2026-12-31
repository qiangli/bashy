// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build unix

package agentos

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
)

func buildTestBashyBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bashy")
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
		`sleep 0.1; parent=$(ps -o ppid= -p $$); if ! [ "$parent" -eq 1 ]; then echo "test setup error: expected detached ppid=1, got $parent" >%s; echo 99 >%s; : >%s; exit 0; fi; %s >%s 2>%s; printf '%%s' "$?" >%s; : >%s`,
		quoteSH(errFile), quoteSH(codeFile), quoteSH(doneFile),
		quoted.String(),
		quoteSH(outFile), quoteSH(errFile), quoteSH(codeFile), quoteSH(doneFile),
	)
	script := fmt.Sprintf(`( /bin/sh -c %s </dev/null >/dev/null 2>&1 & )`, quoteSH(inner))
	cmd := exec.Command("/bin/sh", "-c", script)
	// The foreground page can leave a read (notably apps orders fetching
	// sources) running past its budget. A refresh claim only covers the
	// refresh. Track both trees until the last writer exits.
	cmd.SysProcAttr = ownProcessGroupAttr()
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("detached launcher failed: %v\n%s", err, out)
	}

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(doneFile); err == nil && syscall.Kill(-cmd.Process.Pid, 0) == syscall.ESRCH {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(doneFile); err != nil {
		t.Fatalf("detached command timed out waiting for completion")
	}
	if err := syscall.Kill(-cmd.Process.Pid, 0); err != syscall.ESRCH {
		t.Fatalf("detached command still has children in group %d: %v", cmd.Process.Pid, err)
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
			name: "direct_brief_subcommand",
			args: []string{"brief", "answer", req.ID, "allow"},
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

func TestGatewayBriefReads(t *testing.T) {
	bin := buildTestBashyBinary(t)
	home := t.TempDir()
	env := []string{"HOME=" + home, "BASHY_HOME=" + filepath.Join(home, ".bashy"), "TMPDIR=" + t.TempDir(), "USER=owner", "PATH=/usr/bin:/bin", EnvGatewayCap + "=net,pure,read"}
	out, stderr, code := runDetached(t, bin, nil, env)
	if code != 0 || !strings.HasPrefix(out, "Run bashy brief for the page.\n") || !strings.Contains(out, "bashy -i") {
		t.Fatalf("bare capped bashy: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	out, stderr, code = runDetached(t, bin, []string{"brief", "--json"}, env)
	var doc struct{ Schema string }
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || doc.Schema != "dhnt.today/v1" {
		t.Fatalf("brief --json: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
}

func todayCacheKey(args ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(args, "\x00")))
	return hex.EncodeToString(sum[:12])
}

// TestGatewayTodayBackgroundRefreshArrives proves Must 3 (and Must 2's GOCACHE
// isolation on a real build): under a gateway cap, `bashy today refresh` runs
// through the same embedded path, adopts the refresh claim, populates the cache
// without touching a caller-supplied GOCACHE, and delivers a late read to the
// next capped `today --json` look.
func TestGatewayTodayBackgroundRefreshArrives(t *testing.T) {
	bin := buildTestBashyBinary(t)
	home := t.TempDir()
	bashyHome := filepath.Join(home, ".bashy")
	tmpDir := t.TempDir()
	unusedGocache := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", bashyHome)

	baseEnv := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"BASHY_HOME=" + bashyHome,
		"TMPDIR=" + tmpDir,
		"USER=owner",
		"PATH=/usr/bin:/bin",
	}

	// Raise a team-group approval request so the read cache has a concrete item
	// served by `approve list --json` under the read gateway cap.
	raiseCmd := exec.Command(bin, "approve", "request", "--kind", "approval", "--risk", "security", "--ref", "group:team", "--title", "Late read approval check", "--json")
	raiseCmd.Env = baseEnv
	if out, err := raiseCmd.CombinedOutput(); err != nil {
		t.Fatalf("approve request: %v\n%s", err, out)
	}

	cacheDir := filepath.Join(bashyHome, "apps", "today", "groups", "team", "cache")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Seed a stale empty cache entry for approve list --json, simulating a first
	// look whose live read missed the budget and fell back to stale cache.
	approveCache := filepath.Join(cacheDir, todayCacheKey("approve", "list", "--json")+".json")
	if err := os.WriteFile(approveCache, []byte(`{"approvals":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Pre-create claim 1 as startRefresh does before spawning `bashy today refresh --group team`.
	claimFile := filepath.Join(cacheDir, "refresh-1.lock")
	if err := os.WriteFile(claimFile, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}

	// Run `bashy today refresh --group team` under the read gateway cap with a
	// planted GOCACHE and an unknown caller variable, detached from any agent parent.
	refreshEnv := append(append([]string{}, baseEnv...),
		EnvGatewayCap+"=net,pure,read",
		"BASHY_TODAY_REFRESH_CLAIM=1",
		"GOCACHE="+unusedGocache,
		"XYZZY_UNEXPECTED_QUILL_999=planted",
	)
	stdout, stderr, code := runDetached(t, bin, []string{"today", "refresh", "--group", "team"}, refreshEnv)
	if code != 0 {
		t.Fatalf("capped today refresh exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	// Verify claim 1 was adopted and completed ("done").
	claimData, err := os.ReadFile(claimFile)
	if err != nil {
		t.Fatalf("read claim file: %v", err)
	}
	if strings.TrimSpace(string(claimData)) != "done" {
		t.Fatalf("claim file = %q, want \"done\"", string(claimData))
	}

	// Verify the late read (approve list --json) arrived and replaced the stale cache.
	cachedBytes, err := os.ReadFile(approveCache)
	if err != nil {
		t.Fatalf("expected refreshed cache file %s: %v", approveCache, err)
	}
	if !strings.Contains(string(cachedBytes), "Late read approval check") {
		t.Fatalf("refreshed approve cache missing raised request:\n%s", string(cachedBytes))
	}

	// Verify caller-supplied GOCACHE was never written to (Must 2 real-binary proof).
	entries, err := os.ReadDir(unusedGocache)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("caller GOCACHE received %d entries; want 0", len(entries))
	}

	// Verify a subsequent capped `today --group team --json` look returns the arrived item.
	lookEnv := append(append([]string{}, baseEnv...), EnvGatewayCap+"=net,pure,read")
	lookOut, lookErr, lookCode := runDetached(t, bin, []string{"today", "--group", "team", "--json"}, lookEnv)
	if lookCode != 0 {
		t.Fatalf("capped today --group team --json exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", lookCode, lookOut, lookErr)
	}
	if !strings.Contains(lookOut, "Late read approval check") {
		t.Fatalf("capped today --group team --json did not include arrived approval:\n%s", lookOut)
	}

	// All descendants have exited. Any follow-up claim must be complete.
	claim2 := filepath.Join(cacheDir, "refresh-2.lock")
	if data, err := os.ReadFile(claim2); !os.IsNotExist(err) && (err != nil || strings.TrimSpace(string(data)) != "done") {
		t.Fatalf("background refresh spawned by today --json did not finish: data=%q err=%v", data, err)
	}
}
