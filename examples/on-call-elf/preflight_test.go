package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var openshellPrebuilt = []string{
	"openshell",
	"openshell-gateway",
	"openshell-driver-podman",
	"openshell-sandbox",
	"openshell-supervisor",
}

func extractPreflightToolCheck(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("dag.md")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	start := strings.Index(src, `ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"`)
	end := strings.Index(src, `if "$BASHY" podman --version`)
	if start < 0 || end <= start {
		t.Fatal("could not locate preflight tool check in dag.md")
	}
	return "set -u\nfail=0\n" + src[start:end] + "exit $fail\n"
}

func writeFakeBin(t *testing.T, dir, name string, body []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, body, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func baseToolPath(t *testing.T) string {
	t.Helper()
	toolDir := t.TempDir()
	writeFakeBin(t, toolDir, "go", []byte("#!/bin/sh\nexit 0\n"))
	writeFakeBin(t, toolDir, "git", []byte("#!/bin/sh\nexit 0\n"))
	seen := map[string]bool{toolDir: true}
	for _, util := range []string{"sha256sum", "sed", "cat"} {
		if p, err := exec.LookPath(util); err == nil {
			dir := filepath.Dir(p)
			if !seen[dir] {
				seen[dir] = true
				toolDir = toolDir + string(os.PathListSeparator) + dir
			}
		}
	}
	return toolDir
}

func readPinnedOpenShellRev(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `sed -n 's|^# .*[(]https://github.com/[A-Za-z0-9_./-]*/tree/\([0-9a-f]\{40\}\)[)]$|\1|p' ../dag/openshell/dag.md`)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	rev := strings.TrimSpace(string(out))
	if len(rev) != 40 {
		t.Fatalf("unexpected pinned rev: %q", rev)
	}
	return rev
}

func writePrebuiltWithManifest(t *testing.T, binDir, rev string, corruptSum bool) {
	t.Helper()
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for _, name := range openshellPrebuilt {
		body := []byte("#!/bin/sh\nexit 0\n")
		writeFakeBin(t, binDir, name, body)
		if corruptSum {
			sums.WriteString(strings.Repeat("0", 64) + "  " + name + "\n")
		} else {
			h := sha256.Sum256(body)
			sums.WriteString(hex.EncodeToString(h[:]) + "  " + name + "\n")
		}
	}
	if err := os.WriteFile(filepath.Join(binDir, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "OPENSHELL_REV"), []byte(rev+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func preflightShell(t *testing.T) string {
	t.Helper()
	// Run the dag.md block with bashy, as a user does (Ubuntu's /bin/sh is dash).
	if p, err := exec.LookPath("bashy"); err == nil {
		return p
	}
	t.Fatal("bashy is not on PATH; required to run the dag.md preflight block")
	return ""
}

func runPreflightSnippet(t *testing.T, snippet, elfHome, pathEnv string) (string, error) {
	t.Helper()
	cmd := exec.Command(preflightShell(t), "-c", snippet)
	cmd.Env = []string{"HOME=" + t.TempDir(), "ELF_HOME=" + elfHome, "PATH=" + pathEnv}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestPreflightOpenShellReuseContract(t *testing.T) {
	snippet := extractPreflightToolCheck(t)
	toolPath := baseToolPath(t)
	pinnedRev := readPinnedOpenShellRev(t)

	t.Run("match", func(t *testing.T) {
		elfHome := t.TempDir()
		writePrebuiltWithManifest(t, filepath.Join(elfHome, "bin"), pinnedRev, false)
		out, err := runPreflightSnippet(t, snippet, elfHome, toolPath)
		if err != nil {
			t.Fatalf("expected match to skip cargo/protoc: %v\n%s", err, out)
		}
		if !strings.Contains(out, "cargo not required") || !strings.Contains(out, "protoc not required") || !strings.Contains(out, pinnedRev) {
			t.Fatalf("missing match message:\n%s", out)
		}
	})

	t.Run("wrong_revision", func(t *testing.T) {
		elfHome := t.TempDir()
		writePrebuiltWithManifest(t, filepath.Join(elfHome, "bin"), strings.Repeat("a", 40), false)
		out, err := runPreflightSnippet(t, snippet, elfHome, toolPath)
		if err == nil {
			t.Fatalf("expected wrong revision to require cargo/protoc:\n%s", out)
		}
		if !strings.Contains(out, "revision mismatch") || !strings.Contains(out, "cargo is not on PATH") || !strings.Contains(out, "protoc is not on PATH") {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})

	t.Run("no_manifest", func(t *testing.T) {
		elfHome := t.TempDir()
		binDir := filepath.Join(elfHome, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range openshellPrebuilt {
			writeFakeBin(t, binDir, name, []byte("#!/bin/sh\nexit 0\n"))
		}
		out, err := runPreflightSnippet(t, snippet, elfHome, toolPath)
		if err == nil {
			t.Fatalf("expected missing manifest to require cargo/protoc:\n%s", out)
		}
		if !strings.Contains(out, "no manifest") || !strings.Contains(out, "cargo is not on PATH") || !strings.Contains(out, "protoc is not on PATH") {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})

	t.Run("bad_checksum", func(t *testing.T) {
		elfHome := t.TempDir()
		writePrebuiltWithManifest(t, filepath.Join(elfHome, "bin"), pinnedRev, true)
		out, err := runPreflightSnippet(t, snippet, elfHome, toolPath)
		if err == nil {
			t.Fatalf("expected bad checksum to require cargo/protoc:\n%s", out)
		}
		if !strings.Contains(out, "SHA256SUMS check failed") || !strings.Contains(out, "cargo is not on PATH") || !strings.Contains(out, "protoc is not on PATH") {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})

	t.Run("missing_binary", func(t *testing.T) {
		elfHome := t.TempDir()
		binDir := filepath.Join(elfHome, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range openshellPrebuilt[:4] {
			writeFakeBin(t, binDir, name, []byte("#!/bin/sh\nexit 0\n"))
		}
		out, err := runPreflightSnippet(t, snippet, elfHome, toolPath)
		if err == nil {
			t.Fatalf("expected missing binary to require cargo/protoc:\n%s", out)
		}
		if !strings.Contains(out, "cargo is not on PATH") || !strings.Contains(out, "protoc is not on PATH") {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})

	t.Run("unreadable_pin", func(t *testing.T) {
		// Simulate missing examples/dag/openshell/dag.md by running from a temp dir.
		elfHome := t.TempDir()
		writePrebuiltWithManifest(t, filepath.Join(elfHome, "bin"), pinnedRev, false)
		cmd := exec.Command(preflightShell(t), "-c", snippet)
		cmd.Dir = t.TempDir()
		cmd.Env = []string{"HOME=" + t.TempDir(), "ELF_HOME=" + elfHome, "PATH=" + toolPath}
		outBytes, err := cmd.CombinedOutput()
		out := string(outBytes)
		if err == nil {
			t.Fatalf("expected unreadable pin to refuse reuse and require cargo/protoc:\n%s", out)
		}
		if !strings.Contains(out, "cannot read pinned revision") || !strings.Contains(out, "cargo is not on PATH") {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})
}
