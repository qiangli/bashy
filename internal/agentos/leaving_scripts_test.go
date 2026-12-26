// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"errors"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

// TestLeavingExampleScriptsLookupAndOfflineMessage is a unit test proving the
// lookup path and offline error message for the leaving scripts
// (ANSWER-972cc34b.md point 3). It stubs checkout/fetch and does NOT prove
// the real scripts execute; that proof runs from the pinned dhnt/examples
// submodule.
func TestLeavingExampleScriptsLookupAndOfflineMessage(t *testing.T) {
	scripts := []struct {
		name string
		rel  string
		ship bool // indexed by lookupShippedTool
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
		{"sentence-exam", "examples/sentence-exam/sentence-exam.bsh", false},
	}

	if got := layout.ResolveBundledPath("examples/storefront/storefront.bsh"); got != "examples/storefront/storefront.bsh" {
		t.Fatalf("ResolveBundledPath moved non-bundled storefront to %q", got)
	}

	for _, sc := range scripts {
		t.Run(sc.name, func(t *testing.T) {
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
				if tool.Source == "" {
					t.Fatalf("%s has empty Source", sc.name)
				}
			}

			// Direct resolveAdapterScript path: offline vs non-offline error distinction.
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

				// Offline error says "not available offline" and names the fix.
				adapterSourceFetch = func(string) error { return errors.New("offline") }
				_, stderr, _ := captureShipped(t, func() int {
					if p := resolveAdapterScript("examples", sc.name); p != "" {
						t.Errorf("offline resolveAdapterScript(examples, %q) = %q, want empty", sc.name, p)
					}
					return 0
				})
				if !strings.Contains(stderr, "not available offline") || !strings.Contains(stderr, "bashy src fetch bashy") {
					t.Errorf("offline stderr = %q, want offline + fix hint", stderr)
				}

				// Non-offline error prints real cause and does NOT falsely say "offline".
				adapterSourceFetch = func(string) error { return errors.New("checksum mismatch") }
				_, stderr, _ = captureShipped(t, func() int {
					if p := resolveAdapterScript("examples", sc.name); p != "" {
						t.Errorf("bad-fetch resolveAdapterScript(examples, %q) = %q, want empty", sc.name, p)
					}
					return 0
				})
				if strings.Contains(stderr, "not available offline") {
					t.Errorf("non-offline error falsely reported offline: %q", stderr)
				}
				if !strings.Contains(stderr, "checksum mismatch") || !strings.Contains(stderr, "bashy src fetch bashy") {
					t.Errorf("non-offline stderr = %q, want real cause + fix hint", stderr)
				}
			}
		})
	}
}
