package agentos

import (
	"os"
	"slices"
	"testing"
)

func TestBindProfile(t *testing.T) {
	setup := func(t *testing.T) (home string, root *os.Root, navPath, smallPath string) {
		t.Helper()
		home = t.TempDir()
		t.Setenv("BASHY_HOME", home)
		navPath = writeGrantFixture(t, home, "nav", []string{"pwd", "cd"})
		smallPath = writeGrantFixture(t, home, "small", []string{"pwd"})
		var err error
		root, err = os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = root.Close() })
		return home, root, navPath, smallPath
	}

	t.Run("valid bind and delegation", func(t *testing.T) {
		_, root, _, _ := setup(t)

		nav, err := bindProfile("nav", root, nil, "shell")
		if err != nil {
			t.Fatalf("bind nav on shell: %v", err)
		}
		if nav.name != "nav" || nav.root != root || nav.parent != nil || !slices.Equal(nav.tools, []string{"pwd", "cd"}) {
			t.Fatalf("unexpected nav grant: %+v", nav)
		}
		if err := nav.checkCurrent(); err != nil {
			t.Fatalf("nav checkCurrent: %v", err)
		}

		small, err := bindProfile("small", root, nav, "mcp")
		if err != nil {
			t.Fatalf("bind small on mcp: %v", err)
		}
		if small.name != "small" || small.root != root || small.parent != nav || !slices.Equal(small.tools, []string{"pwd"}) {
			t.Fatalf("unexpected small grant: %+v", small)
		}
		if err := small.checkCurrent(); err != nil {
			t.Fatalf("small checkCurrent: %v", err)
		}
	})

	t.Run("reject vendor nil closed and missing", func(t *testing.T) {
		_, root, _, _ := setup(t)

		closedRoot, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		_ = closedRoot.Close()

		cases := []struct {
			name  string
			prof  string
			root  *os.Root
			route string
		}{
			{"vendor route", "nav", root, "vendor"},
			{"opencode unverified raw route", "nav", root, "opencode"},
			{"agy route", "nav", root, "agy"},
			{"muse route", "nav", root, "muse"},
			{"claude route", "nav", root, "claude"},
			{"codex route", "nav", root, "codex"},
			{"ycode route", "nav", root, "ycode"},
			{"nil root", "nav", nil, "shell"},
			{"closed root", "nav", closedRoot, "shell"},
			{"empty name", "", root, "shell"},
			{"missing profile", "missing", root, "mcp"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if g, err := bindProfile(tc.prof, tc.root, nil, tc.route); err == nil {
					t.Fatalf("expected error for %s, got %+v", tc.name, g)
				}
			})
		}
	})

	t.Run("reject expanded child", func(t *testing.T) {
		_, root, _, _ := setup(t)

		small, err := bindProfile("small", root, nil, "shell")
		if err != nil {
			t.Fatal(err)
		}
		if g, err := bindProfile("nav", root, small, "mcp"); err == nil {
			t.Fatalf("expected expansion error, got %+v", g)
		}
	})

	t.Run("reject wrong root", func(t *testing.T) {
		_, root, _, _ := setup(t)

		otherRoot, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = otherRoot.Close() })

		nav, err := bindProfile("nav", root, nil, "shell")
		if err != nil {
			t.Fatal(err)
		}
		if g, err := bindProfile("small", otherRoot, nav, "mcp"); err == nil {
			t.Fatalf("expected wrong root error, got %+v", g)
		}
	})

	t.Run("reject revoked parent", func(t *testing.T) {
		_, root, navPath, _ := setup(t)

		nav, err := bindProfile("nav", root, nil, "shell")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(navPath); err != nil {
			t.Fatal(err)
		}
		if g, err := bindProfile("small", root, nav, "mcp"); err == nil {
			t.Fatalf("expected revoked parent error, got %+v", g)
		}
	})

	t.Run("changed profile after bind fails checkCurrent", func(t *testing.T) {
		home, root, _, _ := setup(t)

		nav, err := bindProfile("nav", root, nil, "shell")
		if err != nil {
			t.Fatal(err)
		}
		small, err := bindProfile("small", root, nav, "mcp")
		if err != nil {
			t.Fatal(err)
		}

		writeGrantFixture(t, home, "small", []string{"pwd", "cd"})
		if err := small.checkCurrent(); err == nil {
			t.Fatal("expected checkCurrent error after child profile changed")
		}

		writeGrantFixture(t, home, "nav", []string{"pwd"})
		if err := nav.checkCurrent(); err == nil {
			t.Fatal("expected checkCurrent error after parent profile changed")
		}
	})
}
