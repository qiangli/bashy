// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

// TestLeavingExampleScriptsByNameOnlineAndOffline proves every one of the 15
// leaving built-in scripts (ANSWER-972cc34b.md point 3) still resolves by name:
//   - online: fetches the pinned source and resolves from the hydrated checkout
//   - offline (no checkout, fetch fails): fails and names the fix
func TestLeavingExampleScriptsByNameOnlineAndOffline(t *testing.T) {
	scripts := []struct {
		name string
		rel  string
		ship bool // also indexed by lookupShippedTool
	}{
		{"storefront", "examples/storefront/storefront.bsh", true},
		{"professional", "examples/professional/professional.bsh", true},
		{"club", "examples/club/club.bsh", true},
		{"artisan", "examples/artisan/artisan.bsh", true},
		{"household", "examples/household/household.bsh", true},
		{"table", "examples/table/table.bsh", true},
		{"research", "examples/research/research.bsh", true},
		{"cast", "examples/cast/cast.bsh", true},
		{"site/chat", "examples/site/chat/chat.bsh", false},
		{"site-check", "examples/site-check/site-check.bsh", true},
		{"record", "examples/record/record.bsh", true},
		{"shaping/profile-page", "examples/shaping/profile-page/profile-page.bsh", false},
		{"fix-hub-storage", "examples/circle-storage/fix-hub-storage.bsh", true},
		{"fix-recipient-membership", "examples/circle-storage/fix-recipient-membership.bsh", true},
		{"sentence-exam", "examples/sentence-exam/sentence-exam.bsh", true},
	}

	if got := layout.ResolveBundledPath("examples/storefront/storefront.bsh"); got != "examples/storefront/storefront.bsh" {
		t.Fatalf("ResolveBundledPath moved non-bundled storefront to %q", got)
	}

	for _, sc := range scripts {
		t.Run(sc.name, func(t *testing.T) {
			// Shipped front-door lookup for named commands (online checkout + offline fix message).
			if sc.ship {
				shippedTestHome(t)
				tool, ok := lookupShippedTool(sc.name)
				if !ok {
					t.Fatalf("lookupShippedTool(%q) = false, want true", sc.name)
				}
				oldCheckout, oldFetch := shippedCheckout, shippedSourceFetch
				t.Cleanup(func() { shippedCheckout, shippedSourceFetch = oldCheckout, oldFetch })

				// Offline: fetch/checkout fails and stderr names the fix.
				shippedCheckout = func(string, string) (string, error) {
					return "", errors.New("offline")
				}
				shippedSourceFetch = func(string) error {
					return errors.New("offline")
				}
				_, stderr, code := captureShippedDispatch(t, sc.name)
				if code == 0 {
					t.Fatalf("offline %s exited 0, want non-zero", sc.name)
				}
				if !strings.Contains(stderr, "bashy src fetch bashy") {
					t.Fatalf("offline %s stderr missing fix hint:\n%s", sc.name, stderr)
				}

				// Online: checkout supplies the script path and setup runs from it.
				checkout := t.TempDir()
				srcPath := filepath.Join(checkout, filepath.FromSlash(tool.Source))
				if err := os.MkdirAll(filepath.Dir(srcPath), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(srcPath, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				shippedCheckout = func(string, string) (string, error) {
					return checkout, nil
				}
				if tool.Kind == shippedRegister {
					body := shippedEchoRegister(sc.name, "ran-"+sc.name, "")
					if err := os.WriteFile(srcPath, []byte(body), 0o755); err != nil {
						t.Fatal(err)
					}
					stdout, stderr, code := captureShippedDispatch(t, sc.name)
					if code != 0 || !strings.Contains(stdout, "ran-"+sc.name) {
						t.Fatalf("online %s code=%d stdout=%q stderr=%q", sc.name, code, stdout, stderr)
					}
				}
			}

			// Direct resolveAdapterScript path for directory-style entries (e.g. site/chat, shaping/profile-page).
			if !strings.HasPrefix(sc.name, "fix-") {
				home := t.TempDir()
				t.Setenv("BASHY_HOME", home)
				oldRoots := adapterCandidateRoots
				oldFetch := adapterSourceFetch
				t.Cleanup(func() {
					adapterCandidateRoots = oldRoots
					adapterSourceFetch = oldFetch
				})
				adapterCandidateRoots = func() []string { return nil }

				// Offline: fetch fails and returns empty path (with stderr hint).
				fetched := false
				adapterSourceFetch = func(string) error {
					fetched = true
					return errors.New("offline")
				}
				_, stderr, _ := captureShipped(t, func() int {
					if p := resolveAdapterScript("examples", sc.name); p != "" {
						t.Errorf("offline resolveAdapterScript(examples, %q) = %q, want empty", sc.name, p)
					}
					return 0
				})
				if !fetched {
					t.Errorf("resolveAdapterScript(examples, %q) did not attempt fetch when missing", sc.name)
				}
				if !strings.Contains(stderr, "bashy src fetch bashy") {
					t.Errorf("offline resolveAdapterScript(examples, %q) stderr missing fix hint: %q", sc.name, stderr)
				}
			}
		})
	}
}
