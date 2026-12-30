//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestScriptRan(t *testing.T) {
	bin := builtBashyBin(t)
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("BASHY_HOME", dir)
	t.Chdir(dir)
	run := func(args ...string) (string, int) {
		cmd := exec.Command(bin, args...)
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	put := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	want := func(code int, fragment string, args ...string) {
		t.Helper()
		if out, got := run(args...); got != code || !strings.Contains(out, fragment) {
			t.Fatalf("%v: exit %d, want %d and %q; got %s", args, got, code, fragment, out)
		}
	}
	for _, c := range []struct {
		name, body, fragment string
		status, inspect      int
	}{
		{"passed", "@ensure(true)\n:\n", "checks passed (line 1)", 0, 0},
		{"failed", "@ensure(false)\n:\n", "ended with status 3", 3, 1},
		{"missed", "if false; then\n@ensure(true)\n:\nfi\n", "checks not made (line 2)", 0, 1},
		{"refused", "# Writes only: nothing\necho x > forbidden\n", "a limit refused a step", 126, 1},
		{"killed", "kill -KILL $$\n", "started, did not end", 137, 1},
		{"exec", "exec /bin/sh -c 'exit 23'\n", "handed over to another program", 23, 1},
		{"noexec", "echo one; set -n\nfalse\nexit 4\n", "execution skipped", 0, 1},
		{"exitTrapExec", "trap 'exec true' EXIT; echo end\n", "status not known", 0, 1},
		{"exitTrapOtherStatus", "trap 'exec sh -c \"exit 3\"' EXIT; echo end\n", "status not known", 3, 1},
		{"exitTrapAfterFailure", "trap 'exec /bin/echo cleanup' EXIT; false\n", "status not known", 0, 1},
		{"errTrapExec", "trap 'exec /bin/echo stop' ERR; false; echo unreachable\n", "handed over to another program", 0, 1},
		{"execNonzero", "exec /bin/sh -c 'exit 12'\n", "status not known", 12, 1},
		{"execBuiltin", "exec sleep 0\n", "status not known", 0, 1},
		{"execFailed", "exec /no/such/program\n", "ended with status 127", 127, 1},
		{"exit", "exit 7\n", "ended with status 7", 7, 1},
		{"errexit", "set -e\nfalse\n", "ended with status 1", 1, 1},
		{"trap", "trap 'exit 8' EXIT\nexit 7\n", "ended with status 8", 8, 1},
		{"background", "(echo ready > background.ready; cat >/dev/null) < background.fifo >/dev/null 2>&1 &\nn=0; while [ ! -f background.ready ] && [ $n -lt 500 ]; do sleep 0.01; n=$((n+1)); done; [ -f background.ready ]\n", "a background job still ran", 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "exec" || c.name == "exitTrapAfterFailure" || c.name == "errTrapExec" {
				t.Setenv("BASHY_OUTPUT_REDUCE", "raw")
			}
			file := c.name + ".bsh"
			if c.name == "background" {
				if err := syscall.Mkfifo("background.fifo", 0600); err != nil {
					t.Fatal(err)
				}
				fd, err := syscall.Open("background.fifo", syscall.O_RDWR|syscall.O_NONBLOCK, 0)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = syscall.Close(fd) })
			}
			put(file, c.body)
			if out, code := run(file); code != c.status && !(c.name == "killed" && code == -1) {
				t.Fatalf("exit %d: %s", code, out)
			}
			want(c.inspect, c.fragment, "inspect", "ran", file)
			put(file, c.body+" ")
			want(1, "never ran here", "inspect", "ran", file)
		})
	}
	put("plain.sh", ":\n")
	want(0, "", "plain.sh")
	want(1, "never ran here", "inspect", "ran", "plain.sh")
	t.Setenv("BASHY_RECEIPT", "off")
	want(0, "", "--bashsharp", "plain.sh")
	want(1, "never ran here", "inspect", "ran", "plain.sh")
	t.Setenv("BASHY_RECEIPT", "")
	var group sync.WaitGroup
	for i := range 20 {
		file := fmt.Sprintf("parallel-%d.bsh", i)
		put(file, fmt.Sprintf(": %d\n", i))
		group.Go(func() {
			if out, code := run(file); code != 0 {
				t.Errorf("%s: %s", file, out)
			}
		})
	}
	group.Wait()
	for i := range 20 {
		want(0, `"status":0`, "inspect", "ran", fmt.Sprintf("parallel-%d.bsh", i), "--json")
	}
	if err := os.Mkdir("sample", 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SKILLS_DIR", filepath.Join(dir, "skills"))
	for _, tc := range []struct{ body, reason string }{
		{"set -n\nfalse\n", "execution skipped"},
		{"exec /bin/sh -c 'exit 0'\n", "status not known"},
	} {
		put("sample/SKILL.md", "---\nname: sample\ndescription: sample\n---\n\n```bsh\n"+tc.body+"```\n")
		put("sample.bsh", tc.body)
		want(0, "", "sample.bsh")
		want(2, tc.reason, "skill", "add", "--ran", "sample")
	}
	body := "echo same-body\n"
	put("sample/SKILL.md", "---\nname: sample\ndescription: sample\n---\n\n```bsh\n"+body+"```\n")
	want(2, "never ran here", "skill", "add", "--ran", "sample")
	want(1, "not found", "skill", "show", "sample")
	put("sample.bsh", body)
	want(0, "same-body", "sample.bsh")
	want(0, "ran to its end", "skill", "add", "--ran", "sample")
	want(0, "ran to its end", "skill", "show", "sample", "--json")
	want(0, "ran to its end", "skill", "run", "sample")
	runBody := "@ensure(test -n private-check-argument)\necho skill-first\n"
	put("sample/SKILL.md", "---\nname: sample\ndescription: sample\n---\n\n```bsh\n"+runBody+"```\n")
	want(2, "never ran here", "skill", "add", "--force", "--ran", "sample")
	want(0, "never ran here", "skill", "add", "--force", "sample")
	want(0, "checks passed (line 1)", "skill", "run", "sample")
	put("skill-first.bsh", runBody)
	out, code := run("inspect", "ran", "--json", "skill-first.bsh")
	if code != 0 || !strings.Contains(out, `"checks_passed":[1]`) || strings.Contains(out, "private-check-argument") {
		t.Fatalf("skill-first record: exit %d: %s", code, out)
	}
	put("blocked", "ordinary file")
	t.Setenv("BASHY_HOME", filepath.Join(dir, "blocked"))
	put("unrecorded.bsh", "echo unchanged\nexit 7\n")
	if out, code := run("unrecorded.bsh"); out != "unchanged\n" || code != 7 {
		t.Fatalf("unwritable store: %d %q", code, out)
	}
}

func TestScriptRanProcessIdentity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("BASHY_HOME", dir)
	script := filepath.Join(dir, "identity.bsh")
	body := `IFS= read -r value <&9
(printf '%s' job) & wait $!
printf ' %s %s %s\n' "$$" "$PPID" "$value"
read -r finish
`
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	bin := builtBashyBin(t)
	for _, receipt := range []string{"off", "on"} {
		t.Run(receipt, func(t *testing.T) {
			input, err := os.CreateTemp(dir, "input")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			if _, err := input.WriteString("inherited\n"); err != nil {
				t.Fatal(err)
			}
			if _, err := input.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, script)
			cmd.Env = append(os.Environ(), "BASHY_RECEIPT="+receipt)
			cmd.ExtraFiles = make([]*os.File, 7)
			cmd.ExtraFiles[6] = input
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			pid := cmd.Process.Pid
			line, err := bufio.NewReader(out).ReadString('\n')
			want := fmt.Sprintf("job %d %d inherited\n", pid, os.Getpid())
			if err != nil || line != want {
				t.Fatalf("PID, PPID, fd 9 or job changed: got %q (%v), want %q", line, err, want)
			}
			if pgid, err := syscall.Getpgid(pid); err != nil || pgid != pid {
				t.Fatalf("process group = %d, want %d: %v", pgid, pid, err)
			}
			_, _ = in.Write([]byte("finish\n"))
			_ = in.Close()
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestScriptRanGroupInterrupt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("BASHY_HOME", dir)
	body := "trap 'exit 42' INT\necho ready\n/bin/sleep 10\n"
	file := filepath.Join(dir, "interrupt.bsh")
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	bin := builtBashyBin(t)
	for _, receipt := range []string{"off", "on"} {
		t.Run(receipt, func(t *testing.T) {
			cmd := exec.Command(bin, file)
			cmd.Env = append(os.Environ(), "BASHY_RECEIPT="+receipt)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			ready, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
					_ = cmd.Wait()
				}
			}()
			got := make(chan string, 1)
			go func() {
				line, _ := bufio.NewReader(ready).ReadString('\n')
				got <- line
			}()
			select {
			case line := <-got:
				if line != "ready\n" {
					t.Fatalf("unexpected startup: %q", line)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("script did not start")
			}
			if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			if cmd.ProcessState.ExitCode() != 42 {
				t.Fatalf("INT: %v", cmd.ProcessState)
			}
		})
	}
	out, _ := exec.Command(bin, "inspect", "ran", file).CombinedOutput()
	if !strings.Contains(string(out), "ended with status 42") {
		t.Fatalf("missing trap exit record: %s", out)
	}
}

func TestScriptRanOriginalText(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("BASHY_HOME", dir)
	body := "printf ': changed\\n' > \"$0\"\n"
	file := filepath.Join(dir, "replace.bsh")
	old := filepath.Join(dir, "original.bsh")
	for _, path := range []string{file, old} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	bin := builtBashyBin(t)
	if out, err := exec.Command(bin, file).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if out, err := exec.Command(bin, "inspect", "ran", old).CombinedOutput(); err != nil {
		t.Fatalf("original bytes: %v: %s", err, out)
	}
	if out, err := exec.Command(bin, "inspect", "ran", file).CombinedOutput(); err == nil || !strings.Contains(string(out), "never ran here") {
		t.Fatalf("changed bytes: %v: %s", err, out)
	}
}

func TestScriptRanKilledExternally(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("BASHY_HOME", dir)
	file := filepath.Join(dir, "waiting.bsh")
	if err := os.WriteFile(file, []byte("echo ready > ready\nsleep 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bin := builtBashyBin(t)
	cmd := exec.Command(bin, file)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("script did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	out, err := exec.Command(bin, "inspect", "ran", file).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "started, did not end") {
		t.Fatalf("%v: %s", err, out)
	}
}
