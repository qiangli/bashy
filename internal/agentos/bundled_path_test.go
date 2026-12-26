// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

func TestResolveBundledPath(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"examples/today/today.bsh", "bundled/today/today.bsh"},
		{"examples/desk/kit/outpost.bsh", "bundled/desk/kit/outpost.bsh"},
		{"examples/defaults/bashy-defaults.bsh", "bundled/defaults/bashy-defaults.bsh"},
		{"examples/wakeup/wakeup.bsh", "bundled/wakeup/wakeup.bsh"},
		{"examples/outpost-check/outpost-check.bsh", "bundled/outpost-check/outpost-check.bsh"},
		{"examples/board/register.sh", "bundled/board/register.sh"},
		{"./examples/apps/apps.bsh", "bundled/apps/apps.bsh"},
		{"bundled/today/today.bsh", "bundled/today/today.bsh"},
		{"examples/club/club.bsh", "examples/club/club.bsh"},
		{"examples/storefront/register.sh", "examples/storefront/register.sh"},
	}
	for _, tc := range cases {
		if got := layout.ResolveBundledPath(tc.in); got != tc.want {
			t.Errorf("ResolveBundledPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestRC61UpgradeRecordedPaths simulates an rc.61 install whose recorded paths
// still spell examples/<bundled>/... upgrading to the split layout where
// bundled/ holds the 12 core apps and examples/ is empty or hydrated from
// dhnt/examples (ANSWER-972cc34b.md points 4 & 5).
func TestRC61UpgradeRecordedPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(home, "adapters"))
	t.Setenv(adaptersRootEnv, "")

	origRoots, origFetch := adapterCandidateRoots, adapterSourceFetch
	t.Cleanup(func() {
		adapterCandidateRoots, adapterSourceFetch = origRoots, origFetch
	})

	// 1. When both bundled/ and examples/ exist, bundled/ wins.
	root := t.TempDir()
	for _, rel := range []string{"bundled/today/today.bsh", "examples/today/today.bsh"} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho "+rel+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	adapterCandidateRoots = func() []string { return []string{root} }
	adapterSourceFetch = func(string) error { return errors.New("offline") }
	if got := filepath.ToSlash(resolveAdapterScript("examples", "today")); !strings.HasSuffix(got, "/bundled/today/today.bsh") {
		t.Fatalf("both exist: got %q, want bundled/today/today.bsh to win", got)
	}

	// 2. Real rc.61 recorded bundled paths resolve to embedded bundled/ when examples/ is empty.
	adapterCandidateRoots = func() []string { return nil }
	for _, entry := range []string{"today", "apps", "desk/form", "self-heal", "wakeup", "defaults"} {
		got := filepath.ToSlash(resolveAdapterScript("examples", entry))
		if got == "" {
			t.Fatalf("rc.61 path examples/%s failed to resolve", entry)
		}
		if !strings.Contains(got, "/bundled/") {
			t.Fatalf("rc.61 path examples/%s resolved to %q, want under /bundled/", entry, got)
		}
	}

	// 3. A path in neither bundled/ nor examples/ fails and names the fix.
	_, stderr, _ := captureShipped(t, func() int {
		if got := resolveAdapterScript("examples", "nonexistent-rc61-app"); got != "" {
			t.Errorf("missing path resolved to %q, want empty", got)
		}
		return 0
	})
	if !strings.Contains(stderr, "bashy src fetch bashy") {
		t.Fatalf("missing path stderr lacks fix hint: %q", stderr)
	}
}

// TestNoShippedOldBundledPaths guards against shipped code and KB pages naming
// examples/<bundled>/... (joined or split form) after those 13 apps moved to
// bundled/. Uses exact line-level exemptions only — never whole-file exemptions.
func TestNoShippedOldBundledPaths(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	const bundledAlt = `(apps|board|defaults|desk|outpost-check|outpost-profile|self-heal|shape-lint|source|today|toolbox|tray|wakeup)`
	reOld := regexp.MustCompile(`examples/` + bundledAlt + `(/|$|[\s` + "`" + `"'),])`)
	reSplit := regexp.MustCompile(`"examples"\s*,\s*"` + bundledAlt + `"`)

	allowLine := func(rel, line string) bool {
		// Go module paths keep their original import path.
		if strings.Contains(line, "github.com/qiangli/bashy/examples/") {
			return true
		}
		// Historical KB evidence lines record what ran at the time.
		if strings.HasPrefix(rel, "kb/") && strings.HasPrefix(line, "evidence:") {
			return true
		}
		// Explicit legacy-path alias/fallback lines annotated in source or known exact forms.
		if strings.Contains(line, "legacy-bundled-alias") {
			return true
		}
		// runCommandAdapter / resolveAdapterScript go through layout.ResolveBundledPath.
		if strings.Contains(line, "runCommandAdapter(") || strings.Contains(line, "resolveAdapterScript(") {
			return true
		}
		// Exact legacy-path alias lines in the dispatcher / defaults / layout.
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.Contains(line, `*/examples/defaults/bashy-defaults.bsh`):
			return true
		case strings.Contains(line, `"examples/defaults/bashy-defaults.bsh"`):
			return true
		case strings.Contains(line, `"examples/desk/kit/outpost.bsh"`):
			return true
		case strings.Contains(line, `"examples/apps/apps.bsh"`):
			return true
		case strings.Contains(line, `"examples", "apps"`):
			return true
		case strings.Contains(line, `"examples", "today"`):
			return true
		case strings.Contains(line, `filepath.Join("examples", "apps")`):
			return true
		case strings.HasPrefix(trimmed, "examples/*)"):
			return true
		case rel == "internal/agentos/adapterembed/layout/layout.go" && strings.Contains(line, `"examples/`):
			return true
		// The Go module paths are still .../examples/desk/kit and .../examples/desk/chart;
		// restoring these two comments preserves the published v0.5.2 tree hash.
		case rel == "bundled/desk/kit/kit.go" && strings.Contains(line, "// Placement: examples/desk/kit (confirmed in K0)."):
			return true
		case rel == "bundled/desk/kit/render/fences.go" && strings.Contains(line, "// renderer is reused: examples/desk/chart exports it"):
			return true
		}
		return false
	}

	scanFile := func(abs string) {
		rel, _ := filepath.Rel(root, abs)
		rel = filepath.ToSlash(rel)
		data, err := os.ReadFile(abs)
		if err != nil {
			t.Errorf("read %s: %v", rel, err)
			return
		}
		for i, line := range strings.Split(string(data), "\n") {
			if (reOld.MatchString(line) || reSplit.MatchString(line)) && !allowLine(rel, line) {
				t.Errorf("%s:%d names old bundled path: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
	}

	walkTree := func(sub string, match func(rel string) bool) {
		base := filepath.Join(root, sub)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			return
		}
		err := filepath.WalkDir(base, func(p string, d os.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if match(rel) {
				scanFile(p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Scan shipped KB pages.
	walkTree("kb/defaults/pages", func(rel string) bool {
		return strings.HasSuffix(rel, ".md")
	})
	// Scan shipped code in internal/, bundled/, cmd/, tools/ (no _test.go).
	for _, tree := range []string{"internal", "bundled", "cmd", "tools"} {
		walkTree(tree, func(rel string) bool {
			if strings.HasSuffix(rel, "_test.go") {
				return false
			}
			if strings.Contains(rel, "adapterembed/bundled/") {
				return false // mirror of bundled/, scanned directly
			}
			return strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, ".bsh")
		})
	}
}
