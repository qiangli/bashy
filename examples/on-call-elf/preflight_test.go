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

func runPreflightSnippet(t *testing.T, snippet, elfHome, pathEnv string) (string, error) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", snippet)
	cmd.Env = []string{"HOME=" + t.TempDir(), "ELF_HOME=" + elfHome, "PATH=" + pathEnv}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestPreflightSkipsCargoAndProtocWhenPrebuiltVerified(t *testing.T) {
	snippet := extractPreflightToolCheck(t)
	elfHome := t.TempDir()
	binDir := filepath.Join(elfHome, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for _, name := range openshellPrebuilt {
		body := []byte("#!/bin/sh\nexit 0\n")
		writeFakeBin(t, binDir, name, body)
		h := sha256.Sum256(body)
		sums.WriteString(hex.EncodeToString(h[:]) + "  " + name + "\n")
	}
	if err := os.WriteFile(filepath.Join(binDir, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	// Only go and git on PATH — no cargo or protoc.
	toolDir := t.TempDir()
	writeFakeBin(t, toolDir, "go", []byte("#!/bin/sh\nexit 0\n"))
	writeFakeBin(t, toolDir, "git", []byte("#!/bin/sh\nexit 0\n"))
	if _, err := exec.LookPath("sha256sum"); err == nil {
		p, _ := exec.LookPath("sha256sum")
		toolDir = toolDir + string(os.PathListSeparator) + filepath.Dir(p)
	}

	out, err := runPreflightSnippet(t, snippet, elfHome, toolDir)
	if err != nil {
		t.Fatalf("expected preflight to skip cargo/protoc when all 5 prebuilt binaries verify: %v\n%s", err, out)
	}
	if !strings.Contains(out, "cargo not required") || !strings.Contains(out, "protoc not required") || !strings.Contains(out, "verified in ") {
		t.Fatalf("missing verified skip messages:\n%s", out)
	}
}

func TestPreflightSkipsWhenPrebuiltPresentWithoutManifest(t *testing.T) {
	snippet := extractPreflightToolCheck(t)
	elfHome := t.TempDir()
	binDir := filepath.Join(elfHome, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range openshellPrebuilt {
		writeFakeBin(t, binDir, name, []byte("#!/bin/sh\nexit 0\n"))
	}
	toolDir := t.TempDir()
	writeFakeBin(t, toolDir, "go", []byte("#!/bin/sh\nexit 0\n"))
	writeFakeBin(t, toolDir, "git", []byte("#!/bin/sh\nexit 0\n"))

	out, err := runPreflightSnippet(t, snippet, elfHome, toolDir)
	if err != nil {
		t.Fatalf("expected preflight to skip cargo/protoc when all 5 prebuilt binaries are present without SHA256SUMS: %v\n%s", err, out)
	}
	if !strings.Contains(out, "present, not verified") {
		t.Fatalf("expected 'present, not verified' when SHA256SUMS is absent:\n%s", out)
	}
}

func TestPreflightRequiresCargoAndProtocWhenMissingOrBadChecksum(t *testing.T) {
	snippet := extractPreflightToolCheck(t)
	toolDir := t.TempDir()
	writeFakeBin(t, toolDir, "go", []byte("#!/bin/sh\nexit 0\n"))
	writeFakeBin(t, toolDir, "git", []byte("#!/bin/sh\nexit 0\n"))
	if p, err := exec.LookPath("sha256sum"); err == nil {
		toolDir = toolDir + string(os.PathListSeparator) + filepath.Dir(p)
	}

	t.Run("missing_binary", func(t *testing.T) {
		elfHome := t.TempDir()
		binDir := filepath.Join(elfHome, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		// Only 4 of 5 binaries present.
		for _, name := range openshellPrebuilt[:4] {
			writeFakeBin(t, binDir, name, []byte("#!/bin/sh\nexit 0\n"))
		}
		out, err := runPreflightSnippet(t, snippet, elfHome, toolDir)
		if err == nil {
			t.Fatalf("expected preflight failure when a prebuilt binary is missing:\n%s", out)
		}
		if !strings.Contains(out, "cargo is not on PATH") || !strings.Contains(out, "protoc is not on PATH") {
			t.Fatalf("expected cargo & protoc failures:\n%s", out)
		}
	})

	t.Run("bad_checksum", func(t *testing.T) {
		elfHome := t.TempDir()
		binDir := filepath.Join(elfHome, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		var sums strings.Builder
		for _, name := range openshellPrebuilt {
			writeFakeBin(t, binDir, name, []byte("#!/bin/sh\nexit 0\n"))
			sums.WriteString(strings.Repeat("0", 64) + "  " + name + "\n")
		}
		if err := os.WriteFile(filepath.Join(binDir, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := runPreflightSnippet(t, snippet, elfHome, toolDir)
		if err == nil {
			t.Fatalf("expected preflight failure when checksum fails:\n%s", out)
		}
		if !strings.Contains(out, "cargo is not on PATH") || !strings.Contains(out, "protoc is not on PATH") {
			t.Fatalf("expected cargo & protoc failures:\n%s", out)
		}
	})
}
