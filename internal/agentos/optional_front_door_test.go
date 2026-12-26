package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/shape/slot"
)

func buildPart2Bashy(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bashy")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", bin, "../../cmd/bashy")
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build bashy: %v\n%s", err, out)
	}
	return bin
}

func TestOptionalFrontDoorRunsLinkedWithoutGoOrCache(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	cache := filepath.Join(home, "cache")
	emptyBin := t.TempDir()
	env := []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + cache,
		"PATH=" + emptyBin + ":/usr/bin:/bin",
		"HTTP_PROXY=http://127.0.0.1:1",
		"HTTPS_PROXY=http://127.0.0.1:1",
	}

	// Plain call + help checks for representative linked tools incl. dir/vdir.
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"seq", "3"}, "1\n2\n3\n"},
		{[]string{"dir", "--help"}, "dir"},
		{[]string{"vdir", "--help"}, "vdir"},
		{[]string{"tar", "--help"}, "tar"},
		{[]string{"tree", "--help"}, "tree"},
		{[]string{"stat", "--help"}, "stat"},
		{[]string{"atq", "--help"}, "atq"},
		{[]string{"atrm", "--help"}, "atrm"},
		{[]string{"watch", "--help"}, "watch"},
	} {
		cmd := exec.Command(bin, tc.args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%v failed: %v\n%s", tc.args, err, out)
			continue
		}
		if !strings.Contains(string(out), tc.want) {
			t.Errorf("%v output %q does not contain %q", tc.args, out, tc.want)
		}
	}

	// Trampoline env vars must not leak into the tool environment.
	cmd := exec.Command(bin, "printenv")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("printenv failed: %v", err)
	}
	for _, key := range []string{"BASHY_SELF=", adapterSelfEnv + "=", adapterExecEnv + "=", adapterInprocEnv + "=", invokedAsEnv + "="} {
		if strings.Contains(string(out), "\n"+key) || strings.HasPrefix(string(out), key) {
			t.Errorf("printenv leaked trampoline var %s", key)
		}
	}

	// Nothing must have been compiled into the adapter cache.
	if entries, err := os.ReadDir(cache); err == nil && len(entries) != 0 {
		t.Errorf("adapter cache is not empty: %v", entries)
	}
}

func TestOptionalFrontDoorPassesExitAndSignal(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	env := []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=/usr/bin:/bin",
	}

	// Exit status passthrough: timeout returns 124.
	cmd := exec.Command(bin, "timeout", "0.05s", "sleep", "5")
	cmd.Env = env
	err := cmd.Run()
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 124 {
		t.Fatalf("timeout exit = %v; want ExitError(124)", err)
	}

	// Signal passthrough: killing bashy running `timeout 30 sleep 30` propagates termination.
	killed := exec.Command(bin, "timeout", "30", "sleep", "30")
	killed.Env = env
	if err := killed.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	_ = killed.Process.Signal(syscall.SIGTERM)
	err = killed.Wait()
	if err == nil {
		t.Fatal("expected non-zero exit after SIGTERM")
	}
}

func TestOptionalFrontDoorAdaptersRootOverridesLinked(t *testing.T) {
	emptyRoot := t.TempDir()
	t.Setenv(adaptersRootEnv, emptyRoot)
	origSelect := shapeSlotSelect
	shapeSlotSelect = func(string) (slot.Version, bool, error) { return slot.Version{}, false, nil }
	t.Cleanup(func() { shapeSlotSelect = origSelect })

	oldStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := runCommandAdapter("optional", "seq", "seq", []string{"3"})
	_ = w.Close()
	os.Stderr = oldStderr
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	if code != 127 || !strings.Contains(buf.String(), adaptersRootEnv) {
		t.Fatalf("code=%d stderr=%q; want 127 naming %s", code, buf.String(), adaptersRootEnv)
	}
}

func TestOptionalFrontDoorShapeSlotWins(t *testing.T) {
	t.Setenv(adaptersRootEnv, "")
	origSelect, origLaunch := shapeSlotSelect, shapeSlotLaunch
	t.Cleanup(func() { shapeSlotSelect, shapeSlotLaunch = origSelect, origLaunch })

	shapeSlotSelect = func(name string) (slot.Version, bool, error) {
		if name == "seq" {
			return slot.Version{Path: "/fake/slot/seq"}, true, nil
		}
		return slot.Version{}, false, nil
	}
	called := ""
	shapeSlotLaunch = func(path string, args, _ []string) int {
		called = path + ":" + strings.Join(args, " ")
		return 42
	}
	code := runCommandAdapter("optional", "seq", "seq", []string{"3"})
	if code != 42 || called != "/fake/slot/seq:seq 3" {
		t.Fatalf("code=%d called=%q; want 42 and /fake/slot/seq:seq 3", code, called)
	}
}
