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
	for _, wrong := range []string{"@claim(\"\")", "@claim(\"x\", wait: \"soon\")", "@claim(\"x\", \"y\")"} {
		if code, _ := run("wrong.bsh", wrong+"\ntouch no\n"); code == 0 || exists("no") {
			t.Errorf("%s: exit %d", wrong, code)
		}
	}
}
