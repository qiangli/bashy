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
	if linked < 30 {
		t.Fatalf("expected at least 30 linked optional external-CLI wrappers, got %d", linked)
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

	for _, name := range []string{"gh", "rg", "kubectl", "helm", "aws", "az", "gcloud", "doctl", "tofu", "stripe", "grype", "osv-scanner"} {
		cmd := exec.Command(bin, name, "--help")
		cmd.Env = env
		out, _ := cmd.CombinedOutput()
		text := string(out)
		if strings.Contains(text, "gotoolchain") || strings.Contains(text, "build in ") {
			t.Errorf("%s attempted to compile a wrapper instead of dispatching linked code:\n%s", name, text)
		}
	}

	if entries, err := os.ReadDir(cache); err == nil && len(entries) != 0 {
		t.Errorf("adapter cache is not empty: %v", entries)
	}
}

func TestOptionalExtHostFirstAndExitCodeAndSignal(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	hostBin := t.TempDir()

	// Host-first check for aws, az, gcloud.
	for _, name := range []string{"aws", "az", "gcloud"} {
		script := filepath.Join(hostBin, name)
		body := "#!/bin/sh\necho \"host-" + name + ":$*\"\nexit 7\n"
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, name, "whoami")
		cmd.Env = []string{
			"HOME=" + home,
			"BASHY_HOME=" + filepath.Join(home, ".bashy"),
			"BASHY_ADAPTER_CACHE=" + filepath.Join(home, "cache"),
			"PATH=" + hostBin + ":/usr/bin:/bin",
		}
		out, err := cmd.CombinedOutput()
		exitErr, ok := err.(*exec.ExitError)
		if !ok || exitErr.ExitCode() != 7 {
			t.Errorf("%s exit = %v; want ExitError(7); out=%s", name, err, out)
		}
		if !strings.Contains(string(out), "host-"+name+":whoami") {
			t.Errorf("%s did not run host tool: %q", name, out)
		}
	}

	// Signal passthrough via host stub sleeping.
	sleeper := filepath.Join(hostBin, "aws")
	if err := os.WriteFile(sleeper, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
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
	time.Sleep(150 * time.Millisecond)
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected non-zero exit after SIGTERM")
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
