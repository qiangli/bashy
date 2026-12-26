package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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
	if len(entries) == 0 {
		if os.Getenv("BASHY_RELEASE_CHECK") == "1" {
			t.Fatal("optional submodule is missing in release check (run: git submodule update --init optional)")
		}
		t.Skip("optional submodule not initialized (lives in dhnt/optional)")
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
	if exempt != 0 {
		t.Fatalf("expected zero exempt optional/ folders after moving the 14 to yoke/, got %d", exempt)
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
