//go:build unix

package main

import (
	"bufio"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// TestExecExternalStreamsOverSocketpair pins the contract OpenSSH relies on
// when it runs a ProxyCommand: it starts `$SHELL -c "exec PROGRAM ..."` with
// one end of a socketpair as stdin and stdout, and the two programs then talk
// in turns. `exec` must hand that socket to PROGRAM itself, so a reply flows
// before stdin reaches end of file.
//
// A bashy build from 2026-12-13 failed this: no byte came back until the
// input closed, so an ssh handshake through OpenShell's ssh-proxy stalled and
// `openshell sandbox create` exited 255 with no message whenever SHELL was
// bashy (Sprint 921 story 461349a3a597). Each agent-marker mode is covered
// because bashy dispatches external commands differently under an agent.
func TestExecExternalStreamsOverSocketpair(t *testing.T) {
	cat, err := exec.LookPath("cat")
	if err != nil {
		t.Skip("no external cat on PATH")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		env  []string
	}{
		{"plain", nil},
		{"agent", []string{"CLAUDECODE=1", "BASHY_AGENT=elf"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
			if err != nil {
				t.Fatal(err)
			}
			ours := os.NewFile(uintptr(fds[0]), "ours")
			theirs := os.NewFile(uintptr(fds[1]), "theirs")
			defer ours.Close()

			cmd := exec.Command(self, "-c", "exec '"+cat+"'")
			cmd.Env = append(append(os.Environ(), asBashyMainEnv+"=1"), tc.env...)
			cmd.Stdin, cmd.Stdout = theirs, theirs
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			theirs.Close()
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			defer func() {
				_ = cmd.Process.Kill()
				<-done
			}()

			if _, err := ours.Write([]byte("ping\n")); err != nil {
				t.Fatal(err)
			}
			got := make(chan string, 1)
			go func() {
				line, _ := bufio.NewReader(ours).ReadString('\n')
				got <- line
			}()
			select {
			case line := <-got:
				if line != "ping\n" {
					t.Fatalf("reply = %q, want %q", line, "ping\n")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("no reply before end of input: bashy -c 'exec PROGRAM' did not hand the socket to PROGRAM")
			}
		})
	}
}
