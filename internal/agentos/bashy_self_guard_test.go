package agentos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests that in any test run bashySelfPath never falls back to the installed
// bashy on PATH — even when the test binary is a `go test -c` build renamed
// without the `.test` suffix. That fault (29 Dec 2025) started a second
// `bashy app serve` + `bashy mcp serve` and stole ports 22749/22750.

func TestSelfPathGuardIsTestBinary(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skip("no executable")
	}
	// BASHY_SELF is pinned in TestMain; bashySelfPath must return it.
	if got := os.Getenv("BASHY_SELF"); got != exe {
		t.Fatalf("BASHY_SELF=%q, want test binary %q (TestMain must pin it)", got, exe)
	}
	if got := bashySelfPath(); got != exe {
		t.Fatalf("bashySelfPath()=%q, want test binary %q (would reach installed bashy)", got, exe)
	}
}

func TestSelfPathGuardIgnoresInstalledBashyOnPATH(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skip("no executable")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "bashy")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho fake\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+origPath)
	// Even with a fake `bashy` first on PATH, in-test path must stay the test binary.
	// BASHY_SELF is set above, so first branch wins. Also clear it momentarily
	// to exercise the testing.Testing / isolationSentinel fallback.
	t.Setenv("BASHY_SELF", "")
	// Re-pin after clear for other tests.
	t.Cleanup(func() { _ = os.Setenv("BASHY_SELF", exe) })
	if got := bashySelfPath(); got != exe {
		t.Fatalf("with fake bashy on PATH, bashySelfPath()=%q, want %q (must not reach installed bashy)", got, exe)
	}
	// With BASHY_SELF restored, same expectation.
	_ = os.Setenv("BASHY_SELF", exe)
	if got := bashySelfPath(); got != exe {
		t.Fatalf("with BASHY_SELF pinned, bashySelfPath()=%q, want %q", got, exe)
	}
	// Isolation marker must be set so renamed `go test -c` binaries are also covered.
	if v := strings.TrimSpace(os.Getenv(isolationSentinel)); v == "" {
		t.Fatalf("isolation marker %s not set (TestMain must set it)", isolationSentinel)
	}
}

func TestSelfPathGuardStandInPATHFirst(t *testing.T) {
	// Proves the stand-in program pattern the task requires: a `bashy`
	// earlier on PATH must not be the one bashySelfPath returns inside a test.
	dir := t.TempDir()
	standin := filepath.Join(dir, "bashy")
	if err := os.WriteFile(standin, []byte("#!/bin/sh\necho standin\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+orig)
	exe, _ := os.Executable()
	if got := bashySelfPath(); got == standin {
		t.Fatalf("bashySelfPath returned stand-in %q, must return test binary %q", got, exe)
	}
}
