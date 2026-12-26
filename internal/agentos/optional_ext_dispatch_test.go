package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/shape/slot"
)

// optionalExtExempt lists every optional/<dir>/main.go (not calling
// toolrun.Main) that intentionally keeps its standalone adapter, with reason.
var optionalExtExempt = map[string]string{
	"govulncheck": "built via `go install`; still requires a Go toolchain",
	"otel":        "custom Cobra wrapper (not a plain registry.Entry)",
	"podman":      "custom sameFile / engine routing logic",
	"agent-cli":   "agent CLI launcher",
	"agy":         "agent CLI launcher",
	"aider":       "agent CLI launcher",
	"claude":      "agent CLI launcher",
	"codex":       "agent CLI launcher",
	"copilot":     "agent CLI launcher",
	"dsh":         "agent CLI launcher",
	"grok":        "agent CLI launcher",
	"muse":        "agent CLI launcher",
	"opencode":    "agent CLI launcher",
	"zcode":       "agent CLI launcher",
}

var allLinkedOptionalExt = []string{
	"act", "act-runner", "gh", "helm", "kopia", "kubectl", "loom", "rclone",
	"seaweedfs", "zot", "grype", "osv-scanner",
	"aws", "az", "doctl", "gam", "gcloud", "gitea", "glab", "gws",
	"karmadactl", "kcat", "m365", "mongosh", "mosquitto", "psql",
	"rabbitmqadmin", "rg", "sf", "slack", "snow", "stripe", "tofu",
	"twilio", "valkey-cli",
}

// TestAllOptionalExtWrappersLinkedOrExempt guards S990.2 part 3: every
// optional/*/main.go not using toolrun.Main must either route through
// hasLinkedOptionalExt (no compiled wrapper) or appear in optionalExtExempt
// with its reason.
func TestAllOptionalExtWrappersLinkedOrExempt(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("..", "..", "optional"))
	if err != nil {
		t.Fatal(err)
	}
	linked, exempt := 0, 0
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "internal" {
			continue
		}
		mainPath := filepath.Join("..", "..", "optional", entry.Name(), "main.go")
		data, err := os.ReadFile(mainPath)
		if err != nil {
			continue
		}
		if strings.Contains(string(data), "toolrun.Main(") {
			continue
		}
		name := entry.Name()
		if hasLinkedOptionalExt(name) {
			linked++
			if _, ok := optionalExtExempt[name]; ok {
				t.Errorf("optional/%s is linked via hasLinkedOptionalExt and should be removed from optionalExtExempt", name)
			}
			continue
		}
		if reason := optionalExtExempt[name]; reason != "" {
			exempt++
			continue
		}
		t.Errorf("optional/%s is neither routed via hasLinkedOptionalExt nor listed in optionalExtExempt", name)
	}
	if linked < 35 {
		t.Fatalf("expected at least 35 linked optional external-CLI wrappers, got %d", linked)
	}
	if exempt == 0 {
		t.Fatal("expected non-empty exempt list")
	}
}

func TestOptionalExtReachesDownloaderWithoutGoOrCache(t *testing.T) {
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

	var wg sync.WaitGroup
	errs := make(chan string, len(allLinkedOptionalExt))
	for _, name := range allLinkedOptionalExt {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			cmd := exec.Command(bin, name, "--help")
			cmd.Env = env
			out, _ := cmd.CombinedOutput()
			text := string(out)
			if strings.Contains(text, "gotoolchain") || strings.Contains(text, "build in ") {
				errs <- name + " attempted to compile a wrapper:\n" + text
			}
		}(name)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}

	if entries, err := os.ReadDir(cache); err == nil && len(entries) != 0 {
		t.Errorf("adapter cache is not empty: %v", entries)
	}
}

func TestOptionalExtHostFirstAndExitCodeAndSignal(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()

	// Host-first check for aws, az, gcloud: exact stderr match on exit 7,
	// and --explain must not run the stub.
	for _, name := range []string{"aws", "az", "gcloud"} {
		marker := filepath.Join(t.TempDir(), name+"-ran")
		script := filepath.Join(hostBin, name)
		body := "#!/bin/sh\n" +
			"echo ran > " + marker + "\n" +
			"echo \"host-" + name + ":$*\"\n" +
			"echo \"stub-" + name + "-err\" >&2\n" +
			"exit 7\n"
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		env := []string{
			"HOME=" + home,
			"BASHY_HOME=" + filepath.Join(home, ".bashy"),
			"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
			"PATH=" + hostBin + ":/usr/bin:/bin",
		}

		// --explain must not execute the stub.
		expCmd := exec.Command(bin, name, "--explain")
		expCmd.Env = env
		expOut, expErr := expCmd.CombinedOutput()
		if expErr != nil {
			t.Errorf("%s --explain failed: %v\n%s", name, expErr, expOut)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("%s --explain executed the host stub", name)
		}

		// Exit 7: stdout and stderr match the stub verbatim (no Cobra error line).
		cmd := exec.Command(bin, name, "whoami")
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		exitErr, ok := err.(*exec.ExitError)
		if !ok || exitErr.ExitCode() != 7 {
			t.Errorf("%s exit = %v; want ExitError(7); stderr=%q", name, err, stderr.String())
		}
		if got, want := stdout.String(), "host-"+name+":whoami\n"; got != want {
			t.Errorf("%s stdout = %q; want %q", name, got, want)
		}
		if got, want := stderr.String(), "stub-"+name+"-err\n"; got != want {
			t.Errorf("%s stderr = %q; want %q", name, got, want)
		}
	}

	// Missing host tool exits 1 (not 126).
	emptyBin := t.TempDir()
	missingCmd := exec.Command(bin, "aws", "whoami")
	missingCmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
		"PATH=" + emptyBin + ":/usr/bin:/bin",
	}
	missingOut, missingErr := missingCmd.CombinedOutput()
	if ee, ok := missingErr.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		t.Errorf("missing aws exit = %v; want ExitError(1); out=%s", missingErr, missingOut)
	}

	// Signal passthrough: verify the stub child process itself is gone after SIGTERM.
	pidFile := filepath.Join(t.TempDir(), "stub.pid")
	sleeper := filepath.Join(hostBin, "aws")
	if err := os.WriteFile(sleeper, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "aws", "wait")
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
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("stub did not publish its PID")
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected non-zero exit after SIGTERM")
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
		t.Fatalf("stub process %d is still alive after SIGTERM", stubPID)
	}
}

func TestOptionalExtAdaptersRootOverrides(t *testing.T) {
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
	code := runCommandAdapter("optional", "gh", "gh", []string{"--help"})
	_ = w.Close()
	os.Stderr = oldStderr
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	if code != 127 || !strings.Contains(buf.String(), adaptersRootEnv) {
		t.Fatalf("code=%d stderr=%q; want 127 naming %s", code, buf.String(), adaptersRootEnv)
	}
}
