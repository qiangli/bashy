//go:build !windows

package agentos

import (
	"bytes"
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
