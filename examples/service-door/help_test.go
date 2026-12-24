package servicedoor

import (
	"os/exec"
	"strings"
	"testing"
)

// --help anywhere before -- prints the usage and calls no provider; after --
// it is request text.
func TestHelpBeforeTheTextCallsNoProvider(t *testing.T) {
	f, log := googleFixture(t)
	door := func(args ...string) (string, error) {
		cmd := exec.Command(f.bin, append([]string{"--bashsharp", f.door, "email.read", "--provider", "google-email-read"}, args...)...)
		cmd.Env, cmd.Dir = f.env, f.root
		out, err := cmd.Output()
		return string(out), err
	}
	for _, args := range [][]string{{"--help"}, {"-h"}, {"read", "--help"}, {"x", "-h"}, {"--json", "x", "--help", "--", "y"}} {
		out, err := door(args...)
		if err != nil || !strings.Contains(out, "Usage:") {
			t.Errorf("email %q: %v, want usage and exit 0; got:\n%s", args, err, out)
		}
	}
	if got := readLog(log); got != "" {
		t.Fatalf("help called a provider:\n%s", got)
	}
	if out, err := door("--", "about", "--help"); err != nil || strings.Contains(out, "Usage:") {
		t.Errorf("text after --: %v\n%s", err, out)
	}
	if got := readLog(log); !strings.Contains(got, "--help") {
		t.Errorf("--help after -- did not reach the provider as text: %q", got)
	}
}
