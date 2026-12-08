package blogger

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Sandbox e2e against a fake hub: the publisher publishes once, then N
// followers follow and read. Publisher work must not grow with N.
func TestBloggerSandboxManyFollowers(t *testing.T) {
	const fakeVerb = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$TRACE"
cd "$SANDBOX"
case "$1 $2" in
    'profile set') printf '%s' "$3" > "$HUB/card" ;;
    'profile visibility') test "$3" = public && test -f "$HUB/card" && touch "$HUB/public" ;;
    'profile card') test "$3" = agent && test "$4" = add && test -f "$HUB/public" && printf '%s' "$5" > "$HUB/agent" ;;
    'feed post') test -f "$HUB/public" && cat "$3" >> "$HUB/posts" ;;
    'contacts add') printf '%s' "$3" > followed ;;
    'feed follow') test -f followed && test -f "$HUB/posts" && touch sink ;;
    'feed fetch') test -f sink && cp "$HUB/posts" spool ;;
    'feed read') test -f spool && touch read ;;
    'contacts reach') test -f followed && test -f "$HUB/agent" && echo "route: $3 via $(cat "$HUB/agent")" ;;
    *) exit 2 ;;
esac
`
	runScenario := func(t *testing.T, n int) (publisherOps int, followerOps int) {
		t.Helper()
		base := t.TempDir()
		hub := filepath.Join(base, "hub")
		if err := os.MkdirAll(hub, 0700); err != nil {
			t.Fatal(err)
		}
		fake := filepath.Join(base, "verb")
		if err := os.WriteFile(fake, []byte(fakeVerb), 0700); err != nil {
			t.Fatal(err)
		}
		pubDir := filepath.Join(base, "pub")
		if err := os.MkdirAll(pubDir, 0700); err != nil {
			t.Fatal(err)
		}
		pubTrace := filepath.Join(base, "pubtrace")
		runAs := func(sandbox, trace string, args ...string) string {
			t.Helper()
			cmd := exec.Command("bashy", append([]string{"--bashsharp", "blogger.bsh"}, args...)...)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + sandbox, "XDG_CONFIG_HOME=" + sandbox, "BLOGGER_BASHY_BIN=" + fake, "SANDBOX=" + sandbox, "TRACE=" + trace, "HUB=" + hub}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %v %s", args, err, out)
			}
			return string(out)
		}
		post := filepath.Join(pubDir, "hello.md")
		if err := os.WriteFile(post, []byte("# Hello\nFirst post.\n"), 0600); err != nil {
			t.Fatal(err)
		}
		runAs(pubDir, pubTrace, "publish", "niwota", "Niwota")
		runAs(pubDir, pubTrace, "agent", "niwota", "helper", "--mcp", "https://satellite.invalid/mcp")
		runAs(pubDir, pubTrace, "post", "niwota", post, "--headline", "Hello")
		followerTrace := filepath.Join(base, "followtrace")
		for i := 0; i < n; i++ {
			fdir := filepath.Join(base, fmt.Sprintf("f%03d", i))
			if err := os.MkdirAll(fdir, 0700); err != nil {
				t.Fatal(err)
			}
			runAs(fdir, followerTrace, "follow", "https://satellite.invalid/feed/niwota")
			runAs(fdir, followerTrace, "read")
			reach := runAs(fdir, followerTrace, "reach", "niwota")
			if !strings.Contains(reach, "route: niwota via helper") {
				t.Fatalf("follower %d reach: %q", i, reach)
			}
		}
		pub, err := os.ReadFile(pubTrace)
		if err != nil {
			t.Fatal(err)
		}
		fol, err := os.ReadFile(followerTrace)
		if err != nil {
			t.Fatal(err)
		}
		return len(strings.Split(strings.TrimSpace(string(pub)), "\n")), len(strings.Split(strings.TrimSpace(string(fol)), "\n"))
	}

	pub5, fol5 := runScenario(t, 5)
	pub50, fol50 := runScenario(t, 50)

	if pub5 != 4 {
		t.Fatalf("publisher ops for N=5 = %d, want 4 (publish, agent, post)", pub5)
	}
	if pub50 != pub5 {
		t.Fatalf("publisher ops grew with followers: N=5 -> %d ops, N=50 -> %d ops", pub5, pub50)
	}
	if fol50 <= fol5 {
		t.Fatalf("follower ops did not scale: N=5 -> %d, N=50 -> %d", fol5, fol50)
	}
	if want := 5 * 5; fol5 != want {
		t.Fatalf("follower ops for N=5 = %d, want %d", fol5, want)
	}
	if want := 5 * 50; fol50 != want {
		t.Fatalf("follower ops for N=50 = %d, want %d", fol50, want)
	}
}
