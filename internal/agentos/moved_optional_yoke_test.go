package agentos

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

func TestMovedOptionalToYokePaths(t *testing.T) {
	for name := range layout.MovedOptionalToYoke {
		oldPath := "optional/" + name + "/" + name + ".bsh"
		want := "yoke/" + name + "/" + name + ".bsh"
		if got := layout.ResolveBundledPath(oldPath); got != want {
			t.Errorf("ResolveBundledPath(%q) = %q, want %q", oldPath, got, want)
		}
		if _, err := adapterembed.FS.ReadFile(want); err != nil {
			t.Errorf("embedded mirror missing %q: %v", want, err)
		}
	}

	// An explicit BASHY_ADAPTERS_ROOT using the legacy optional/<name>/<name>.bsh
	// layout must still resolve.
	root := t.TempDir()
	legacy := filepath.Join(root, "optional", "podman", "podman.bsh")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("#!/bin/sh\necho legacy\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(adaptersRootEnv, root)
	got := resolveAdapterScript("yoke", "podman")
	if got == "" {
		t.Fatalf("resolveAdapterScript(yoke, podman) returned empty for legacy BASHY_ADAPTERS_ROOT %s", root)
	}
	if want := adapterScriptPath(legacy); got != want {
		t.Fatalf("resolveAdapterScript(yoke, podman) = %q, want %q", got, want)
	}
}
