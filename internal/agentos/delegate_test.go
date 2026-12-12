package agentos

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

// Re-enter the real front-door dispatch through a PATH shim. Give the shim
// its own independent stop so a regression costs at most one extra child.
func TestDelegationPATHLoop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX executable shim")
	}
	for _, tc := range []struct {
		name   string
		args   string
		status int
	}{
		{"gh", "version", 126},
		{"regloop", "version", 126},
		{"git", "--external version", 128},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			ringDir(t)
			writeRecord(t, fleet.Command{Name: "regloop", Exec: []string{"regloop"}})
			root := t.TempDir()
			t.Setenv(adaptersRootEnv, root)
			dir := filepath.Join(root, "optional", "gh")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "gh.bsh"), []byte("exec gh \"$@\"\n"), 0644); err != nil {
				t.Fatal(err)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("BASHY_SELF", exe)
			t.Setenv("TEST_REENTER", exe)
			log := filepath.Join(bin, "calls")
			t.Setenv("TEST_CALLS", log)
			t.Setenv("TEST_HOPS", "0")
			t.Setenv(delegateDepthEnv, "")
			t.Setenv(delegateChainEnv, "")
			shim := `#!/bin/sh
echo "$BASHY_PATH_DELEGATION_DEPTH" >> "$TEST_CALLS"
export TEST_HOPS=$((TEST_HOPS + 1))
[ "$TEST_HOPS" -le 8 ] || exit 99
if [ "$BASHY_TEST_DELEGATION_DOOR" = git ]; then set -- --external "$@"; fi
exec "$TEST_REENTER" "$BASHY_TEST_DELEGATION_DOOR" "$@"
`
			if err := os.WriteFile(filepath.Join(bin, tc.name), []byte(shim), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("BASHY_TEST_DELEGATION_DOOR", tc.name)
			args := append([]string{tc.name}, strings.Fields(tc.args)...)
			out, err := exec.Command(exe, args...).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != tc.status {
				t.Fatalf("exit = %v; output: %s", err, out)
			}
			wantChain := strings.Repeat(tc.name+" -> ", maxDelegateDepth) + tc.name
			for _, want := range []string{"PATH delegation limit (8)", wantChain, "real tool before the shim"} {
				if !strings.Contains(string(out), want) {
					t.Fatalf("missing %q in %s", want, out)
				}
			}
			calls, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			for i := 1; i <= maxDelegateDepth; i++ {
				want = append(want, strconv.Itoa(i))
			}
			if string(calls) != strings.Join(want, "\n")+"\n" {
				t.Fatalf("shim depths: %q", calls)
			}
		})
	}
}

// BASHY_DELEGATE_DEPTH belongs to `bashy delegate` (yoke pkg/chat), which
// refuses any nested delegation when it is >= 1. A PATH-fallback hop must
// never set it, or every agent delegation under a front-door hop is refused.
func TestPathDelegationLeavesAgentDelegationDepthAlone(t *testing.T) {
	t.Setenv("BASHY_DELEGATE_DEPTH", "")
	d, err := nextDelegation("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range d.env([]string{"PATH=/bin"}) {
		if strings.HasPrefix(kv, "BASHY_DELEGATE_DEPTH=") {
			t.Fatalf("PATH delegation set the agent delegation depth: %s", kv)
		}
	}
	restore := d.enter()
	defer restore()
	if v := os.Getenv("BASHY_DELEGATE_DEPTH"); v != "" {
		t.Fatalf("enter() set BASHY_DELEGATE_DEPTH=%q", v)
	}
}
