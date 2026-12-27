//go:build !windows

package agentos

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty/v2"
)

func TestOptionalExtPTYPromptReadsLine(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	stub := filepath.Join(hostBin, "aws")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf 'prompt> '\nIFS= read -r line\nprintf 'got:%s\\n' \"$line\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "aws", "login")
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + hostBin + ":/usr/bin:/bin",
	}
	ptmx, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer ptmx.Close()

	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		buf := make([]byte, 1024)
		sent := false
		for {
			n, rerr := ptmx.Read(buf)
			if n > 0 {
				out.Write(buf[:n])
				if !sent && strings.Contains(out.String(), "prompt> ") {
					_, _ = ptmx.Write([]byte("hello\n"))
					sent = true
				}
			}
			if rerr != nil {
				break
			}
		}
	}()
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("PTY aws login exited %v; output=%q", err, out.String())
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("PTY aws login timed out (possible SIGTTIN stop); output=%q", out.String())
	}
	if !strings.Contains(out.String(), "got:hello") {
		t.Fatalf("PTY output = %q; want got:hello", out.String())
	}
}

func TestOptionalExtGroupSIGKILLKillsStub(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "stub.pid")
	stub := filepath.Join(hostBin, "aws")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "aws", "wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + hostBin + ":/usr/bin:/bin",
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var stubPID int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && n > 0 {
				stubPID = n
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if stubPID == 0 {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatal("stub did not publish its PID")
	}

	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected non-zero exit after group SIGKILL")
	}
	gone := false
	goneDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(goneDeadline) {
		if p, err := os.FindProcess(stubPID); err != nil || p.Signal(syscall.Signal(0)) != nil {
			gone = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !gone {
		if p, err := os.FindProcess(stubPID); err == nil {
			_ = p.Kill()
		}
		t.Fatalf("stub process %d is still alive after group SIGKILL", stubPID)
	}
}

func TestOptionalExtSIGTERMToBashyStopsStub(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "stub.pid")
	stub := filepath.Join(hostBin, "aws")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "aws", "wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + hostBin + ":/usr/bin:/bin",
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var stubPID int
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && n > 0 {
				stubPID = n
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if stubPID == 0 {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatal("stub did not publish its PID")
	}

	// Send SIGTERM to bashy alone (NOT -pid process group).
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	if err == nil {
		t.Fatal("expected non-zero exit after SIGTERM to bashy")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 128+int(syscall.SIGTERM) {
		t.Fatalf("bashy exit = %v (code=%v), want 143 (128+SIGTERM)", err, func() int {
			if exitErr != nil {
				return exitErr.ExitCode()
			}
			return -1
		}())
	}
	gone := false
	goneDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(goneDeadline) {
		if p, err := os.FindProcess(stubPID); err != nil || p.Signal(syscall.Signal(0)) != nil {
			gone = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !gone {
		if p, err := os.FindProcess(stubPID); err == nil {
			_ = p.Kill()
		}
		t.Fatalf("stub process %d is still alive after SIGTERM to bashy alone", stubPID)
	}
}

func runSIGTERMCountCase(t *testing.T, group bool) {
	t.Helper()
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	tmp := t.TempDir()
	readyFile := filepath.Join(tmp, "ready")
	countFile := filepath.Join(tmp, "terms")
	doneFile := filepath.Join(tmp, "done")
	stub := filepath.Join(hostBin, "aws")
	// Count every SIGTERM received, wait briefly so a duplicate second SIGTERM
	// would be recorded before exit, then exit 0.
	script := "#!/bin/sh\n" +
		"n=0\n" +
		"got=0\n" +
		"on_term() { n=$((n+1)); echo term >> \"" + countFile + "\"; got=1; }\n" +
		"trap on_term TERM\n" +
		"echo ready > \"" + readyFile + "\"\n" +
		"while [ \"$got\" -eq 0 ]; do sleep 0.05; done\n" +
		"sleep 0.6\n" +
		"echo \"$n\" > \"" + doneFile + "\"\n" +
		"exit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "aws", "count")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + hostBin + ":/usr/bin:/bin",
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(readyFile); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, err := os.Stat(readyFile); err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatal("stub did not become ready")
	}

	if group {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
	}
	err := cmd.Wait()
	if err == nil {
		t.Fatalf("expected non-zero exit (143) after SIGTERM (group=%v)", group)
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 128+int(syscall.SIGTERM) {
		t.Fatalf("bashy exit = %v, want 143 (group=%v)", err, group)
	}
	raw, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatalf("read count file: %v", err)
	}
	lines := strings.Fields(string(raw))
	if len(lines) != 1 {
		t.Fatalf("stub received %d SIGTERM signals (want exactly 1, group=%v): %q", len(lines), group, string(raw))
	}
	if _, err := os.Stat(doneFile); err != nil {
		t.Fatalf("stub did not finish cleanly after SIGTERM (group=%v): %v", group, err)
	}
}

func TestOptionalExtSIGTERMCountSingleBashy(t *testing.T) {
	runSIGTERMCountCase(t, false)
}

func TestOptionalExtSIGTERMCountGroup(t *testing.T) {
	runSIGTERMCountCase(t, true)
}

func TestOptionalExtSIGTERMSlowStop7s(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	tmp := t.TempDir()
	readyFile := filepath.Join(tmp, "ready")
	doneFile := filepath.Join(tmp, "done")
	stub := filepath.Join(hostBin, "aws")
	script := "#!/bin/sh\n" +
		"got=0\n" +
		"trap 'got=1' TERM\n" +
		"echo ready > \"" + readyFile + "\"\n" +
		"while [ \"$got\" -eq 0 ]; do sleep 0.05; done\n" +
		"sleep 7\n" +
		"echo finished > \"" + doneFile + "\"\n" +
		"exit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "aws", "slow")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + hostBin + ":/usr/bin:/bin",
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(readyFile); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, err := os.Stat(readyFile); err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatal("stub did not become ready")
	}

	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected non-zero exit (143) after SIGTERM to slow stub")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 128+int(syscall.SIGTERM) {
		t.Fatalf("bashy exit = %v, want 143 (elapsed=%v)", err, elapsed)
	}
	raw, err := os.ReadFile(doneFile)
	if err != nil || strings.TrimSpace(string(raw)) != "finished" {
		t.Fatalf("slow 7s stub was killed before finishing (elapsed=%v): data=%q err=%v", elapsed, string(raw), err)
	}
}

func TestOptionalExtOuterCPULowWhileIdle(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	stub := filepath.Join(hostBin, "aws")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexec sleep 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "aws", "sleep")
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + hostBin + ":/usr/bin:/bin",
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("aws sleep failed: %v", err)
	}
	cpu := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
	// Starting bashy costs about 100 ms of CPU, twice that on a loaded host; a
	// spin through the 2 s sleep costs about 2 s. The limit sits between them.
	if cpu > time.Second {
		t.Fatalf("outer bashy CPU time = %v while stub slept 2s (want <= 1s; possible busy-spin)", cpu)
	}
}

func TestOptionalExtGroupSIGTERMDuringDownload(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	cacheDir := filepath.Join(home, "bin-cache")
	reqSeen := make(chan struct{}, 1)
	release := make(chan struct{})
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case reqSeen <- struct{}{}:
		default:
		}
		<-release
		http.Error(w, "stalled", http.StatusGatewayTimeout)
	}))
	defer proxy.Close()
	defer close(release)

	// Empty PATH (no host gh) so bashy must download gh via the slow proxy.
	cmd := exec.Command(bin, "gh", "version")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"BASHY_BIN_CACHE=" + cacheDir,
		"PATH=" + t.TempDir(),
		"HTTPS_PROXY=" + proxy.URL,
		"HTTP_PROXY=" + proxy.URL,
		"https_proxy=" + proxy.URL,
		"http_proxy=" + proxy.URL,
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-reqSeen:
	case <-time.After(10 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatal("download request never reached the slow local proxy")
	}

	start := time.Now()
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		exitErr, ok := err.(*exec.ExitError)
		if !ok || exitErr.ExitCode() != 128+int(syscall.SIGTERM) {
			t.Fatalf("bashy exit = %v, want 143 (elapsed=%v)", err, time.Since(start))
		}
	case <-time.After(10 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatal("bashy did not cancel the download on group SIGTERM")
	}
	if entries, _ := os.ReadDir(cacheDir); len(entries) != 0 {
		t.Fatalf("expected no downloaded tool in %s after SIGTERM, got %d entries", cacheDir, len(entries))
	}
}

func isSIGTERMExit(err error) bool {
	ee, ok := err.(*exec.ExitError)
	if !ok {
		return false
	}
	if ee.ExitCode() == 128+int(syscall.SIGTERM) {
		return true
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGTERM
}

func TestOptionalExtSIGTERMInProcessTool(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	env := []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=/usr/bin:/bin",
	}
	for _, args := range [][]string{
		{"watch", "-n", "1", "date"},
		{"timeout", "30", "sleep", "30"},
	} {
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if !isSIGTERMExit(err) {
				t.Fatalf("bashy %v exit = %v, want 143 or signal: terminated", args, err)
			}
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Fatalf("bashy %v did not exit on SIGTERM to bashy alone within 3s", args)
		}
	}
}

func TestOptionalExtSIGTERMDuringStartup(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	pidDir := t.TempDir()
	stub := filepath.Join(hostBin, "aws")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho $$ > \"$STUB_PID_FILE\"\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	delays := []time.Duration{
		0,
		10 * time.Millisecond,
		25 * time.Millisecond,
		45 * time.Millisecond,
		65 * time.Millisecond,
		85 * time.Millisecond,
		110 * time.Millisecond,
		140 * time.Millisecond,
	}
	for _, d := range delays {
		pidFile := filepath.Join(pidDir, "pid-"+strconv.Itoa(int(d.Milliseconds())))
		cmd := exec.Command(bin, "aws", "wait")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Env = []string{
			"HOME=" + home,
			"BASHY_HOME=" + filepath.Join(home, ".bashy"),
			"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
			"PATH=" + hostBin + ":/usr/bin:/bin",
			"STUB_PID_FILE=" + pidFile,
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if d > 0 {
			time.Sleep(d)
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if !isSIGTERMExit(err) {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				t.Fatalf("delay %v: bashy exit = %v, want 143 or signal: terminated (never 158)", d, err)
			}
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-done
			t.Fatalf("delay %v: bashy hung after startup SIGTERM (signal lost)", d)
		}
		// If the stub managed to start, it must be gone too.
		if raw, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
				gone := false
				for i := 0; i < 40; i++ {
					if p, err := os.FindProcess(pid); err != nil || p.Signal(syscall.Signal(0)) != nil {
						gone = true
						break
					}
					time.Sleep(25 * time.Millisecond)
				}
				if !gone {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Fatalf("delay %v: stub pid %d still alive after startup SIGTERM", d, pid)
				}
			}
		}
	}
}

func TestOptionalExtSIGTERMToolchainCurl(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "curl.pid")
	stub := filepath.Join(hostBin, "curl")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "curl", "http://example.invalid")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + hostBin + ":/usr/bin:/bin",
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var stubPID int
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && n > 0 {
				stubPID = n
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if stubPID == 0 {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatal("curl stub did not publish its PID")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 128+int(syscall.SIGTERM) {
		t.Fatalf("toolchain curl exit = %v, want 143", err)
	}
	gone := false
	for i := 0; i < 40; i++ {
		if p, err := os.FindProcess(stubPID); err != nil || p.Signal(syscall.Signal(0)) != nil {
			gone = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !gone {
		_ = syscall.Kill(stubPID, syscall.SIGKILL)
		t.Fatalf("curl stub %d still alive after SIGTERM to bashy alone", stubPID)
	}
}

// The ready pipe must neither replace a descriptor the caller opened nor stay
// open in the command a tool starts.
func TestOptionalExtKeepsCallerDescriptors(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()
	probe := filepath.Join(hostBin, "aws")
	script := "#!/bin/sh\nif { true <&3; } 2>/dev/null; then cat <&3; else echo closed; fi\n"
	if err := os.WriteFile(probe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(home, "data")
	if err := os.WriteFile(data, []byte("caller data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, line string }{
		{"in-process", `"$1" timeout 20 "$2"`},
		{"linked", `"$1" aws`},
	} {
		for _, fd := range []struct{ name, redirect, want string }{
			{"open", ` 3<"$3"`, "caller data\n"},
			{"closed", ` 3<&-`, "closed\n"},
		} {
			t.Run(tc.name+"/"+fd.name, func(t *testing.T) {
				cmd := exec.Command("/bin/sh", "-c", tc.line+fd.redirect, "sh", bin, probe, data)
				cmd.Env = []string{
					"HOME=" + home,
					"BASHY_HOME=" + filepath.Join(home, ".bashy"),
					"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
					"PATH=" + hostBin + ":/usr/bin:/bin",
				}
				var out, errOut bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &errOut
				if err := cmd.Run(); err != nil || out.String() != fd.want {
					t.Fatalf("descriptor 3: got %q (%v, stderr %q), want %q", out.String(), err, errOut.String(), fd.want)
				}
			})
		}
	}
}
