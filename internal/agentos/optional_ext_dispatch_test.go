package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/qiangli/coreutils/tool"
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

// TestAllOptionalExtWrappersLinkedOrExempt checks every adaptedVerbs entry
// whose folder is "optional" to ensure it is linked in-process (either via
// tool.Lookup or hasLinkedOptionalExt). No optional/ checkout is required.
func TestAllOptionalExtWrappersLinkedOrExempt(t *testing.T) {
	linkedTool, linkedExt := 0, 0
	for name, fe := range adaptedVerbs {
		if fe[0] != "optional" {
			continue
		}
		if tool.Lookup(name) != nil {
			linkedTool++
			continue
		}
		if hasLinkedOptionalExt(name) {
			linkedExt++
			continue
		}
		t.Errorf("optional verb %q (entry %q) is neither in tool.Lookup nor hasLinkedOptionalExt", name, fe[1])
	}
	if linkedExt < 35 {
		t.Fatalf("expected at least 35 linked optional external-CLI wrappers, got %d", linkedExt)
	}
	if linkedTool < 50 {
		t.Fatalf("expected at least 50 linked optional tool.Lookup entries, got %d", linkedTool)
	}
}

func TestOptionalExtReachesDownloaderWithoutGoOrCache(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	cache := filepath.Join(home, "cache")
	emptyBin := t.TempDir()
	env := append(optionalToolEnv(home, emptyBin),
		"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1")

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
		if runtime.GOOS == "windows" {
			script += ".cmd"
			body = "@echo off\r\n" +
				"echo ran>\"" + marker + "\"\r\n" +
				"echo host-" + name + ":%*\r\n" +
				"echo stub-" + name + "-err>&2\r\n" +
				"exit /b 7\r\n"
		}
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		env := optionalToolEnv(home, hostBin)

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
		if got, want := strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "host-"+name+":whoami\n"; got != want {
			t.Errorf("%s stdout = %q; want %q", name, got, want)
		}
		if got, want := strings.ReplaceAll(stderr.String(), "\r\n", "\n"), "stub-"+name+"-err\n"; got != want {
			t.Errorf("%s stderr = %q; want %q", name, got, want)
		}
	}

	// Missing host tool exits 1 (not 126).
	emptyBin := t.TempDir()
	missingCmd := exec.Command(bin, "aws", "whoami")
	missingCmd.Env = optionalToolEnv(home, emptyBin)
	missingOut, missingErr := missingCmd.CombinedOutput()
	if ee, ok := missingErr.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		t.Errorf("missing aws exit = %v; want ExitError(1); out=%s", missingErr, missingOut)
	}
}

func TestOptionalExtAdaptersRootOverrides(t *testing.T) {
	// See TestOptionalFrontDoorAdaptersRootOverridesLinked: a real bashy.
	t.Setenv("BASHY_SELF", buildPart2Bashy(t))
	emptyRoot := t.TempDir()
	t.Setenv(adaptersRootEnv, emptyRoot)
	// The linked gh adapter rejects an unpinned version before any network
	// request. This proves dispatch reached it without using a managed binary.
	t.Setenv("GH_VERSION", "v0.0.0-s997-unpinned")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("NO_PROXY", "")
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
	if code == 0 || !strings.Contains(buf.String(), "gh: v0.0.0-s997-unpinned has no committed sha256 pin") {
		t.Fatalf("optional/gh absent under %s should reach the linked unpinned-version refusal; code=%d stderr=%q", adaptersRootEnv, code, buf.String())
	}
	t.Logf("linked gh refused the unpinned version: %s", strings.TrimSpace(buf.String()))
}
