package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestToolchainAllWrappersLinkedOrExempt(t *testing.T) {
	exempt := map[string]string{
		"internal": "shared helper package",
		"git-scm":  "splitGitExternal (--external / --external=BOOL) and SilenceErrors",
	}
	entries, err := os.ReadDir(filepath.Join("..", "..", "toolchain"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if _, ok := exempt[name]; ok {
			continue
		}
		if !hasLinkedToolchainExt(name) {
			t.Errorf("toolchain/%s is neither linked in toolchainDirectCobra nor exempt with a reason", name)
		}
		if cmd, ok := optionalLinkedCobra(name); !ok || cmd == nil {
			t.Errorf("optionalLinkedCobra(%q) failed; must resolve via cobraVerb", name)
		}
	}
}

func TestToolchainFrontDoorRunsLinkedWithoutGoOrCache(t *testing.T) {
	bin := buildPart2Bashy(t)
	names := []string{
		"cargo", "clang", "cmake", "curl", "go", "mise", "node", "npm", "npx",
		"pip", "pnpm", "pwsh", "python", "rust", "rustc", "rustup",
		"uv", "yarn", "zig",
	}
	var wg sync.WaitGroup
	for _, name := range names {
		name := name
		wg.Add(1)
		go func() {
			defer wg.Done()
			t.Run(name, func(t *testing.T) {
				home := t.TempDir()
				adapterCache := filepath.Join(home, "adapter-cache")
				cmd := exec.Command(bin, name, "--help")
				cmd.Env = []string{
					"HOME=" + home,
					"BASHY_HOME=" + filepath.Join(home, ".bashy"),
					"BASHY_ADAPTER_CACHE=" + adapterCache,
					"BASHY_BIN_CACHE=" + filepath.Join(home, "bin-cache"),
					"BASHY_OFFLINE=1",
					"PATH=" + t.TempDir(),
				}
				out, err := cmd.CombinedOutput()
				text := string(out)
				if strings.Contains(text, "go build") || strings.Contains(text, "Go toolchain") || strings.Contains(text, "source pin") {
					t.Fatalf("bashy %s --help tried to build from Go source: err=%v out=%q", name, err, text)
				}
				if err == nil {
					t.Fatalf("expected offline downloader/host error for %s with empty cache, got exit 0: %q", name, text)
				}
				wantHit := strings.Contains(text, "BASHY_OFFLINE=1") || strings.Contains(text, "no system clang") || strings.Contains(text, "curl: not found on PATH") || strings.Contains(text, "bashy self install --seed") || strings.Contains(text, "toolchain not in local artifact store")
				if !wantHit {
					t.Fatalf("bashy %s --help did not reach linked downloader/handler: err=%v out=%q", name, err, text)
				}
				if entries, _ := os.ReadDir(adapterCache); len(entries) != 0 {
					t.Fatalf("bashy %s --help populated adapter cache %s: %v", name, adapterCache, entries)
				}
			})
		}()
	}
	wg.Wait()
}

func TestToolchainGoInprocAdapterBuild(t *testing.T) {
	bin := buildPart2Bashy(t)
	home := t.TempDir()
	adapterCache := filepath.Join(home, "adapter-cache")
	cmd := exec.Command(bin, "go", "version")
	// Simulate another adapter invoking `bashy go` while BASHY_ADAPTER_INPROC=1
	// is set in the environment: it must still resolve via the linked go command
	// (no adapter compile, no source-pin error).
	cmd.Env = []string{
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_ADAPTER_CACHE=" + adapterCache,
		"BASHY_BIN_CACHE=" + filepath.Join(home, "bin-cache"),
		"BASHY_ADAPTER_INPROC=1",
		"BASHY_OFFLINE=1",
		"PATH=" + t.TempDir(),
	}
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err == nil {
		t.Fatalf("expected offline refusal with empty cache, got exit 0: %q", text)
	}
	if !strings.Contains(text, "toolchain not in local artifact store") && !(strings.Contains(text, "BASHY_OFFLINE=1") && strings.Contains(text, "bashy self install --seed")) {
		t.Fatalf("expected linked go offline refusal (no Go build), got err=%v out=%q", err, text)
	}
	if entries, _ := os.ReadDir(adapterCache); len(entries) != 0 {
		t.Fatalf("bashy go populated adapter cache %s: %v", adapterCache, entries)
	}
}
