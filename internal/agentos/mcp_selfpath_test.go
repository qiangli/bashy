package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeBashyExe places this test binary in a directory of its own under the
// name bashy and returns that path. Launched with non-test arguments the test
// binary echoes them and exits 0 (foreignReExec, main_test.go), which is all a
// child needs to prove it RESOLVED the name rather than failing with 127.
func fakeBashyExe(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil || self == "" {
		t.Skipf("no path to this test binary: %v", err)
	}
	name := filepath.Join(t.TempDir(), "bashy")
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	// A hard link avoids copying the binary; fall back to a symlink when the
	// temp dir is on another filesystem.
	if err := os.Link(self, name); err != nil {
		if err := os.Symlink(self, name); err != nil {
			t.Skipf("cannot place a bashy beside %s: %v", filepath.Dir(name), err)
		}
	}
	return name
}

// useFakeBashySelf makes the serve-path self lookup answer with a bashy that
// exists on disk, the way the installed binary does.
func useFakeBashySelf(t *testing.T) string {
	t.Helper()
	exe := fakeBashyExe(t)
	prev := mcpSelfExecutable
	mcpSelfExecutable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { mcpSelfExecutable = prev })
	return exe
}

// Agents register `bashy mcp serve` by absolute path, so the server may run
// with a PATH that cannot resolve the name bashy. The serve path prepends its
// own install dir then, and leaves a working PATH untouched.
func TestMCPEnsureSelfOnPath(t *testing.T) {
	exe := useFakeBashySelf(t)
	t.Setenv("PATH", t.TempDir())
	if found, err := exec.LookPath("bashy"); err == nil {
		t.Fatalf("precondition: bashy already resolves to %q", found)
	}

	mcpEnsureSelfOnPath()

	found, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatalf("bashy still unresolvable after mcpEnsureSelfOnPath: %v (PATH=%q)", err, os.Getenv("PATH"))
	}
	if filepath.Dir(found) != filepath.Dir(exe) {
		t.Errorf("bashy resolved to %q, want one in %q", found, filepath.Dir(exe))
	}
	// A PATH that already resolves bashy keeps its exact search order.
	want := os.Getenv("PATH")
	mcpEnsureSelfOnPath()
	if got := os.Getenv("PATH"); got != want {
		t.Errorf("PATH changed again: %q, want %q", got, want)
	}
}

// An embedder that linked this package into another program has no bashy
// beside it: nothing unrelated is prepended to PATH.
func TestMCPEnsureSelfOnPathWithoutBashyBeside(t *testing.T) {
	prev := mcpSelfExecutable
	mcpSelfExecutable = func() (string, error) { return filepath.Join(t.TempDir(), "other-host"), nil }
	t.Cleanup(func() { mcpSelfExecutable = prev })
	empty := t.TempDir()
	t.Setenv("PATH", empty)

	mcpEnsureSelfOnPath()

	if got := os.Getenv("PATH"); got != empty {
		t.Errorf("PATH = %q, want it unchanged (%q)", got, empty)
	}
}

// The serve path is what performs the fix: a serve invocation that gets as
// far as binding its transport has already put the install dir on PATH.
func TestMCPServeWiresSelfOntoPath(t *testing.T) {
	useFakeBashySelf(t)
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if code := dispatchMCP([]string{"serve", "--transport", "http", "--listen", "127.0.0.1:99999"}); code != 2 {
		t.Fatalf("serve with an unusable listen address = %d, want 2", code)
	}
	if _, err := exec.LookPath("bashy"); err != nil {
		t.Errorf("serve left bashy unresolvable: %v (PATH=%q, want %q prefixed)", err, os.Getenv("PATH"), empty)
	}
}

// The reported failure, end to end over the server's own exec surface: a
// script run through shell_exec invokes bashy by name. Before the serve path
// puts the install dir on PATH the child exits 127 (bashy: command not found);
// after it, the name resolves.
func TestMCPShellChildResolvesBashyWithPathLackingIt(t *testing.T) {
	useFakeBashySelf(t)
	t.Setenv("PATH", t.TempDir())
	ctx, cs, _, _ := mcpSessionClient(t, defaultMCPMaxOutput)

	before := mcpSessionExec(t, ctx, cs, mcpSessionOpen(t, ctx, cs, shellOpenInput{Dir: t.TempDir()}), "bashy --version")
	if before.ExitCode != 127 {
		t.Fatalf("precondition: want exit 127 with bashy off PATH, got %+v", before)
	}

	mcpEnsureSelfOnPath()

	after := mcpSessionExec(t, ctx, cs, mcpSessionOpen(t, ctx, cs, shellOpenInput{Dir: t.TempDir()}), "bashy --version")
	if after.ExitCode != 0 {
		t.Fatalf("bashy --version in a shell_exec child: %+v, want exit 0", after)
	}
	if out, _ := after.Stdout.(string); !strings.Contains(out, "--version") {
		t.Errorf("child stdout = %q, want the resolved binary's echo of --version", out)
	}
}
