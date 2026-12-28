package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writesOnlyTestBinary(t *testing.T) string {
	if bin := os.Getenv("BASHY_E2E_BIN"); bin != "" {
		return bin
	}
	return buildPart2Bashy(t)
}

func TestWritesOnlyRGPreStillRefused(t *testing.T) {
	bin := writesOnlyTestBinary(t)
	dir := t.TempDir()
	script := "# Writes only: ready.txt\nrg --pre 'touch escaped' ready .\n"
	if err := os.WriteFile(filepath.Join(dir, "run.bsh"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--bashsharp", "run.bsh")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not run") {
		t.Fatalf("unsafe rg: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped")); !os.IsNotExist(err) {
		t.Fatalf("unsafe command ran: %v", err)
	}
}

func TestWritesOnlyNestedGitAndMkdir(t *testing.T) {
	bin := writesOnlyTestBinary(t)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	check := func(host bool) (state []string) {
		root := t.TempDir()
		run := func(command string, args ...string) string {
			t.Helper()
			cmd := exec.Command(command, args...)
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v: %s", command, err, out)
			}
			return string(out)
		}
		run("/usr/bin/git", "init", "-q", "-b", "main")
		if err := os.WriteFile(filepath.Join(root, "tracked"), []byte("base\n"), 0600); err != nil {
			t.Fatal(err)
		}
		run("/usr/bin/git", "add", "tracked")
		run("/usr/bin/git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "base")
		if host {
			state = append(state, run("/bin/mkdir", "-p", "new/deep/er")+
				run("/usr/bin/git", "init", "-qb", "main", "z/y/x")+
				run("/usr/bin/git", "worktree", "add", "wt/x/y"))
		} else {
			script := "# Writes only: .\nset -e\nmkdir -p new/deep/er\ngit init -q -b main z/y/x\ngit worktree add wt/x/y\n"
			if err := os.WriteFile(filepath.Join(root, "run.bsh"), []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			state = append(state, strings.TrimSuffix(run(bin, "--bashsharp", "run.bsh"), "\nbashy: the limit held: this run could write only .\n"))
		}
		// Git writes progress to stderr and checkout status to stdout.
		state[0] = strings.Join(slices.Sorted(strings.Lines(state[0])), "")
		if info, err := os.Stat(filepath.Join(root, "new/deep/er")); err != nil || !info.IsDir() {
			t.Fatalf("missing nested directory: %v", err)
		}
		for _, p := range []string{"z/y/x/.git/HEAD", "wt/x/y/tracked"} {
			data, err := os.ReadFile(filepath.Join(root, p))
			if err != nil {
				t.Fatal(err)
			}
			state = append(state, string(data))
		}
		for _, args := range [][]string{{"symbolic-ref", "HEAD"}, {"rev-parse", "HEAD"}, {"ls-files", "--stage"}} {
			state = append(state, run("/usr/bin/git", append([]string{"-C", "wt/x/y"}, args...)...))
		}
		return state
	}
	if host, native := check(true), check(false); !slices.Equal(host, native) {
		t.Errorf("host %q; native %q", host, native)
	}
}
