// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/qiangli/yoke/external/gh"
	"github.com/qiangli/yoke/external/python"
	"github.com/qiangli/yoke/pkg/muslrt"
)

const externalToolStubEnv = "BASHY_TEST_EXTERNAL_TOOL_STATUS"

func TestExternalToolExitStatus(t *testing.T) {
	binCache := t.TempDir()
	t.Setenv("BASHY_BIN_CACHE", binCache)
	t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(t.TempDir(), "adapters"))
	t.Setenv("BASHY_UV_VERSION", "")
	t.Setenv("GH_VERSION", "")
	t.Setenv("BASHY_SELF", "")
	t.Setenv(adaptersRootEnv, "")
	t.Setenv("GOWORK", "off")

	var uvArchiveOS string
	uvVersion := python.DefaultVersion
	switch runtime.GOOS {
	case "linux":
		uvArchiveOS = "unknown-linux-gnu"
		if !muslrt.HasGlibc() {
			uvArchiveOS, uvVersion = "unknown-linux-musl", python.MuslUvVersion
		}
	case "darwin":
		uvArchiveOS = "apple-darwin"
	case "windows":
	default:
		t.Skipf("uv cache layout unavailable on %s", runtime.GOOS)
	}
	uvArch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if uvArch == "" {
		t.Skipf("uv cache layout unavailable on %s", runtime.GOARCH)
	}
	uvDir := filepath.Join(binCache, "uv", uvVersion)
	uvBin := filepath.Join(uvDir, "uv-"+uvArch+"-"+uvArchiveOS, "uv")
	ghBin := filepath.Join(binCache, "gh", gh.DefaultVersion, "gh")
	if runtime.GOOS == "windows" {
		uvBin = filepath.Join(uvDir, "uv.exe")
		ghBin += ".exe"
	}

	if err := os.MkdirAll(uvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uvDir, ".binmgr-tree-complete"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []struct {
		folder, name, bin string
	}{
		{"toolchain", "uv", uvBin},
		{"optional", "gh", ghBin},
	} {
		t.Run(tool.name, func(t *testing.T) {
			installExternalToolStub(t, tool.bin)
			for _, status := range []struct {
				name string
				code int
			}{
				{"success", 0},
				{"exit3", 3},
				{"sigkill", 128 + 9},
			} {
				t.Run(status.name, func(t *testing.T) {
					if status.name == "sigkill" && runtime.GOOS == "windows" {
						t.Skip("Windows does not report POSIX signal exits")
					}
					t.Setenv(externalToolStubEnv, status.name)
					out, stderr, code := captureCommandAdapterRun(t, tool.folder, tool.name, tool.name,
						[]string{"-test.run=^TestExternalToolExitStatusStub$"})
					if code != status.code || out != "stub ran\n" || stderr != "" {
						t.Fatalf("code=%d, stdout=%q, stderr=%q; want %d, stub output, and empty stderr", code, out, stderr, status.code)
					}
				})
			}
		})
	}
}

func installExternalToolStub(t *testing.T, dest string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		t.Fatalf("copying stub: %v, closing stub: %v", copyErr, closeErr)
	}
}

func TestExternalToolExitStatusStub(t *testing.T) {
	status := os.Getenv(externalToolStubEnv)
	if status == "" {
		return
	}
	_, _ = io.WriteString(os.Stdout, "stub ran\n")
	switch status {
	case "success":
		os.Exit(0)
	case "exit3":
		os.Exit(3)
	case "sigkill":
		process, err := os.FindProcess(os.Getpid())
		if err == nil {
			err = process.Kill()
		}
		t.Fatalf("stub survived kill: %v", err)
	default:
		t.Fatalf("unknown stub status %q", status)
	}
}
