//go:build !windows

package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A parent invoked under a shell name does not satisfy the gateway parent
// proof, so a record handed on descriptor 3 by such a parent records
// assistant via gateway rather than the owner.
func TestGatewayRecordRejectsShellParent(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bashy")
	build := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", bin, "./cmd/bashy")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/bashy: %v\n%s", err, out)
	}
	if err := os.Symlink("bashy", filepath.Join(dir, "bash")); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"HOME=" + home, "BASHY_HOME=" + filepath.Join(home, ".bashy"), "BASHY_ASK_DIR=" + filepath.Join(home, "ask"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "BASHY_HINTS=off", "BASHY_SPRINT_ANNOUNCE=0",
		"BASHY_ADAPTER_INPROC=1", "TMPDIR=" + dir, "PATH=/usr/bin:/bin", "USER=tester", "LOGNAME=tester",
	}
	// Each step runs detached (double fork) so no agent session is above it.
	detached := func(name, line string) string {
		t.Helper()
		step := filepath.Join(dir, name+".sh")
		if err := os.WriteFile(step, []byte(line+" > "+name+".log 2>&1 < /dev/null\necho $? > "+name+".done\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		start := exec.CommandContext(t.Context(), "/bin/sh", "-c", "/bin/sh "+step+" &")
		start.Dir, start.Env = dir, env
		if out, err := start.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			if b, err := os.ReadFile(filepath.Join(dir, name+".done")); err == nil && len(b) > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not finish", name)
			}
		}
		out, _ := os.ReadFile(filepath.Join(dir, name+".log"))
		return string(out)
	}
	for i, parent := range []string{"mcp serve", "gateway run"} {
		script, _, _ := strings.Cut(parent, " ")
		id := []string{"aaaa11112222", "bbbb11112222"}[i]
		fifo := filepath.Join(dir, script+".fifo")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		body := EnvGatewayCap + "=read,write " + gatewayRecordMarker + "=3 " + bin + " todo add ShellParentCheck --user --id " + id + " 3< " + fifo + "\n"
		if err := os.WriteFile(filepath.Join(dir, script), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		go func() {
			if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
				_, _ = f.WriteString(`{"Owner":"owner@example.test","Client":"Dots"}` + "\n")
				f.Close()
			}
		}()
		t.Log(detached(script+"-shell", "./bash "+parent))
		out := detached(script+"-show", bin+" todo show --user "+id[:8])
		if strings.Contains(out, "owner@example.test") || !strings.Contains(out, "assistant via gateway") {
			t.Errorf("./bash %s: record from shell parent named the owner:\n%s", parent, out)
		}
	}
}
