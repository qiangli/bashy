package agentos

import (
	"os/exec"
	"strings"
	"testing"
)

// The desk launchers hand Go a proxy URL built from a shell path. The system
// name is an input, so the Windows spellings are checked on any system.
func TestDeskProxyURL(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	for _, c := range []struct{ path, system, want string }{
		{`C:\Users\x\.bashy/gomod-proxy`, "Windows_NT", "file:///C:/Users/x/.bashy/gomod-proxy"},
		{"/c/Users/x/.bashy/gomod-proxy", "Windows_NT", "file:///c:/Users/x/.bashy/gomod-proxy"},
		{"C:/proxy", "msys", "file:///C:/proxy"},
		{"/home/x/.bashy/gomod-proxy", "linux-gnu", "file:///home/x/.bashy/gomod-proxy"},
		{`/c/a\b`, "darwin25", `file:///c/a\b`},
	} {
		// Sourced with --proxy-url the script answers and publishes nothing.
		out, err := exec.Command(bash, "-c", `. "$1" --proxy-url "$2" "$3"`, "bash",
			"../../bundled/desk/register-modules.sh", c.path, c.system).CombinedOutput()
		if got := strings.TrimSpace(string(out)); err != nil || got != c.want {
			t.Errorf("proxy URL of %q on %s = %q (%v), want %q", c.path, c.system, got, err, c.want)
		}
	}
}
