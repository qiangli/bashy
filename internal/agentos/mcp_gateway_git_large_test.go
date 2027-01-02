//go:build unix

package agentos

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const gatewayChildPeakEnv = "BASHY_TEST_CHILD_PEAK"

func init() {
	gatewayChildDone = func() {
		name := os.Getenv(gatewayChildPeakEnv)
		if name == "" {
			return
		}
		peak, ok := gatewayChildPeak()
		if !ok {
			return
		}
		_ = os.WriteFile(name, []byte(strconv.FormatInt(peak, 10)), 0600)
	}
}

// gatewayChildPeak is the most memory this program has held, in bytes. On
// Linux ru_maxrss outlives exec: a child would still report the peak of the
// test that started it, fixture and all. VmHWM counts from the exec, so there
// the child reads its own. Without that line it leaves no measure, and the
// test says so, instead of one that is not the child's.
func gatewayChildPeak() (int64, bool) {
	if runtime.GOOS == "linux" {
		status, err := os.ReadFile("/proc/self/status")
		if err != nil {
			return 0, false
		}
		for _, line := range strings.Split(string(status), "\n") {
			rest, found := strings.CutPrefix(line, "VmHWM:")
			if !found {
				continue
			}
			f := strings.Fields(rest)
			if len(f) != 2 || f[1] != "kB" {
				return 0, false
			}
			kb, err := strconv.ParseInt(f[0], 10, 64)
			return kb << 10, err == nil
		}
		return 0, false
	}
	var use syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &use) != nil {
		return 0, false
	}
	peak := int64(use.Maxrss)
	if runtime.GOOS != "darwin" {
		peak <<= 10 // kilobytes everywhere but there
	}
	return peak, true
}

// TestGatewayLargeFileChild asks through the gateway for a repository in
// which a file of 50 MB changed next to a small one. The child that reads
// it stays under 300 MB and 10 seconds, the answer has the one line for the
// large file, and the small file's change is there.
func TestGatewayLargeFileChild(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a 50 MB fixture")
	}
	ctx, connect := mcpOutpostGatewayServer(t, "")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defaults := filepath.Join(os.Getenv("BASHY_HOME"), "defaults")
	if err := os.MkdirAll(defaults, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaults, "gateway-groups.yaml"), []byte(fmt.Sprintf("workspaces: [%q]\n", root)), 0600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.test"}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s %v", args, out, err)
		}
	}
	write := func(tag string) {
		t.Helper()
		var big bytes.Buffer
		for i := 0; big.Len() < 50<<20; i++ {
			fmt.Fprintf(&big, "%s %d\n", tag, i)
		}
		for name, data := range map[string][]byte{"data.txt": big.Bytes(), "other.txt": []byte(tag + " small\n")} {
			if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	git("init", "-q", "-b", "main")
	for _, tag := range []string{"first", "second"} {
		write(tag)
		git("add", "data.txt", "other.txt")
		git("commit", "-q", "-m", tag)
	}
	write("third")

	peakFile := filepath.Join(t.TempDir(), "peak")
	self := filepath.Join(t.TempDir(), "child")
	script := fmt.Sprintf("#!/bin/sh\nexport BASHY_TEST_DATE_CHILD=1 %s=%s\nexec %s -test.run=^TestGatewayDateChildHelper$ -- \"$@\"\n", gatewayChildPeakEnv, shellQuote(peakFile), shellQuote(os.Args[0]))
	if err := os.WriteFile(self, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", self)
	for i, tc := range []struct{ args, other string }{
		{"show HEAD:data.txt", ""},
		{"diff", "+third small"},
		{"show", "+second small"},
	} {
		key := fmt.Sprintf("large-%d", i)
		os.Remove(peakFile)
		start := time.Now()
		out := mcpVerbDecode(t, mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), "run_tool", map[string]any{"name": "git", "args": strings.Fields(tc.args), "dir": root}))
		took := time.Since(start)
		raw, _ := os.ReadFile(peakFile)
		peak, err := strconv.ParseInt(string(raw), 10, 64)
		if err != nil {
			t.Fatalf("%s: the child left no measure: %+.300v", tc.args, out)
		}
		t.Logf("%-20s child peak %d MB, answer in %v", tc.args, peak>>20, took.Round(time.Millisecond))
		if peak > 300<<20 || took > 10*time.Second {
			t.Errorf("%s: child peak %d MB, answer in %v", tc.args, peak>>20, took)
		}
		if out.ExitCode != 0 || !strings.Contains(out.Stdout, "data.txt: too large to show from away (51 MB)\n") || !strings.Contains(out.Stdout, tc.other) {
			t.Errorf("%s: exit %d: %.300q %.300q", tc.args, out.ExitCode, out.Stdout, out.Stderr)
		}
		if all := out.Stdout + out.Stderr; strings.Contains(all, "goroutine ") || strings.Contains(all, ".go:") || strings.Contains(all, root) {
			t.Errorf("%s: crash text or a path in the answer: %.300q", tc.args, all)
		}
	}
}
