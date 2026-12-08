package blogger

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the actual Bash# entry points. Only the composed verbs are faked.
func TestBlogger(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "verb")
	const fakeVerb = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$TRACE"
cd "$SANDBOX"
case "$1 $2" in
    'profile set') printf '%s' "$3" > card ;;
    'profile visibility') test "$3" = public && test -f card && touch public ;;
    'profile card') test "$3" = agent && test "$4" = add && test -f public && printf '%s' "$5" > agent ;;
    'feed post') test -f public && printf '%s' "$3" >> posts ;;
    'contacts add') printf '%s' "$3" > followed ;;
    'feed follow') test -f followed && test "$3" = "$(cat followed)" && touch sink ;;
    'feed fetch') test -f sink && touch fetched ;;
    'feed read') test -f fetched && touch read ;;
    'contacts reach') test -f followed && echo "route: $3 via agent" ;;
    *) exit 2 ;;
esac
`
	if err := os.WriteFile(fake, []byte(fakeVerb), 0700); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(dir, "trace")
	run := func(script string, args ...string) string {
		t.Helper()
		cmd := exec.Command("bashy", append([]string{"--bashsharp", script}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "BLOGGER_BASHY_BIN=" + fake, "SANDBOX=" + dir, "TRACE=" + trace}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		return string(out)
	}
	const script = "blogger.bsh"
	post := filepath.Join(dir, "hello.md")
	if err := os.WriteFile(post, []byte("# Hello\nFirst post.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run(script, "publish", "niwota", "Niwota")
	run(script, "agent", "niwota", "helper", "--mcp", "https://satellite.invalid/mcp")
	run(script, "post", "niwota", post, "--headline", "Hello")
	run(script, "follow", "https://satellite.invalid/feed/niwota")
	out := run(script, "read")
	_ = out
	reach := run(script, "reach", "niwota")
	if !strings.Contains(reach, "route: niwota via agent") {
		t.Fatalf("reach output: %q", reach)
	}
	got, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"profile set display-name=Niwota",
		"profile visibility public",
		"profile card agent add helper --public --mcp https://satellite.invalid/mcp",
		"feed post " + post + " --headline Hello",
		"contacts add https://satellite.invalid/feed/niwota",
		"feed follow https://satellite.invalid/feed/niwota",
		"feed fetch",
		"feed read --all",
		"contacts reach niwota",
	}, "\n") + "\n"
	if string(got) != want {
		t.Fatalf("verb trace:\n%s\nwant:\n%s", got, want)
	}
}
