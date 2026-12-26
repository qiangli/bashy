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
		"curl":     "Commit 2: Windows mapNullDevice (/dev/null -> NUL)",
		"git-scm":  "splitGitExternal (--external / --external=BOOL) and SilenceErrors",
		"go":       "Commit 2: ApplyAllProxyFallback and BASHY_ADAPTER_INPROC check",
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
		"cargo", "clang", "cmake", "mise", "node", "npm", "npx",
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
				wantHit := strings.Contains(text, "BASHY_OFFLINE=1") || strings.Contains(text, "no system clang")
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
