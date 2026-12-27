//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// @claim lets one script at a time do its work, in any process of the host, and
// gives the claim back however the script ends.
func TestClaimDecorator(t *testing.T) {
	bin, dir := builtBashyBin(t), t.TempDir()
	start := func(name, script string, args ...string) (*exec.Cmd, *strings.Builder) {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd, errs := exec.Command(bin, append([]string{file}, args...)...), &strings.Builder{}
		cmd.Dir, cmd.Stderr = dir, errs
		cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "BASHY_COORD_DIR="+filepath.Join(dir, "claims"))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd, errs
	}
	run := func(name, script string) (int, string) {
		cmd, errs := start(name, script)
		_ = cmd.Wait()
		return cmd.ProcessState.ExitCode(), errs.String()
	}
	exists := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	claim := "@claim(\"name:" + filepath.Base(dir) + strings.ReplaceAll(t.Name(), "/", "") + "\", wait: \"200ms\")\n"

	turns := "# Writes only: log\n" + strings.Replace(claim, "200ms", "30s", 1) + "@ensure(\"test -s log\")\n{ echo \"$1\" >> log; sleep 0.3; echo \"$1\" >> log; }\n"
	a, errsA := start("a.bsh", turns, "a")
	b, errsB := start("b.bsh", turns, "b")
	if a.Wait() != nil || b.Wait() != nil {
		t.Fatalf("%s\n%s", errsA, errsB)
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "log")); string(log) != "a\na\nb\nb\n" && string(log) != "b\nb\na\na\n" {
		t.Errorf("not one after the other: %q", log)
	}

	holder, _ := start("hold.bsh", claim+"{ touch held; sleep 30; }\n")
	for deadline := time.Now().Add(20 * time.Second); !exists("held"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the claim was not taken")
		}
	}
	if code, errs := run("late.bsh", claim+"touch no\ntouch later\n"); code != 9 || exists("no") || exists("later") || !strings.Contains(errs, "not run: no claim on") {
		t.Errorf("without its turn: exit %d\n%s", code, errs)
	}
	_ = holder.Process.Kill()
	_ = holder.Wait()

	for _, body := range []string{"exit 4", "(exit 5)", "@guard(\"read\")\ntouch no", "exec /bin/sh -c :"} {
		run("ends.bsh", claim+body+"\n")
		if code, errs := run("next.bsh", claim+claim+"true\n"); code != 0 {
			t.Errorf("after %q: exit %d\n%s", body, code, errs)
		}
	}
	turn := "# One at a time: name:" + filepath.Base(dir) + "turn"
	whole := "# Writes only: turns\n" + turn + "\necho \"$1\" >> turns; sleep 0.3; echo \"$1\" >> turns\n@ensure(\"test -s turns\")\n"
	a, errsA = start("ta.bsh", whole, "a")
	b, errsB = start("tb.bsh", whole, "b")
	if a.Wait() != nil || b.Wait() != nil {
		t.Fatalf("%s\n%s", errsA, errsB)
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "turns")); string(log) != "a\na\nb\nb\n" && string(log) != "b\nb\na\na\n" {
		t.Errorf("scripts that take turns: %q", log)
	}
	holder, _ = start("whole.bsh", turn+"\ntouch whole\nsleep 30\n")
	for deadline := time.Now().Add(20 * time.Second); !exists("whole"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the turn was not taken")
		}
	}
	if code, errs := run("without.bsh", turn+", wait 200ms\ntouch without\n"); code != 9 || exists("without") || !strings.Contains(errs, "nothing was run") {
		t.Errorf("a script without its turn: exit %d\n%s", code, errs)
	}
	_ = holder.Process.Kill()
	_ = holder.Wait()
	inside := turn + ", wait 5s\n" + "@claim(\"name:" + filepath.Base(dir) + "turn\", wait: \"200ms\")\ntouch inside\nexit 4\n"
	if code, errs := run("inside.bsh", inside); code != 4 || !exists("inside") {
		t.Errorf("a claim inside the turn of its script: exit %d\n%s", code, errs)
	}
	for _, wrong := range []string{"", "path:", "$x", "path:$PWDX", "story:12", "a b", "x, 5m", "x, wait soon"} {
		if code, errs := run("wrong.bsh", "# One at a time: "+wrong+"\ntouch wrong\n"); code != 2 || exists("wrong") {
			t.Errorf("One at a time: %s: exit %d\n%s", wrong, code, errs)
		}
	}
	for _, wrong := range []string{"@claim(\"\")", "@claim(\"x\", wait: \"soon\")", "@claim(\"x\", \"y\")"} {
		if code, _ := run("wrong.bsh", wrong+"\ntouch no\n"); code == 0 || exists("no") {
			t.Errorf("%s: exit %d", wrong, code)
		}
	}
}
