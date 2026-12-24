package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitDiffRevisionForms(t *testing.T) {
	hostBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("host git not installed")
	}
	repo := t.TempDir()
	t.Chdir(repo)

	host := func(args ...string) string {
		t.Helper()
		c := exec.Command(hostBin, args...)
		c.Dir = repo
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("host git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (string, error) {
		t.Helper()
		cmd := gitCmd()
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetErr(&buf)
		cmd.SetArgs(args)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		err := cmd.Execute()
		return buf.String(), err
	}

	host("init", "-q", "-b", "main")
	host("config", "user.name", "Fixture")
	host("config", "user.email", "test@example.invalid")
	write("a.txt", "base-a\n")
	write("b.txt", "base-b\n")
	host("add", ".")
	host("commit", "-q", "-m", "base")

	// Forms that must NOT return a wrong empty/truncated diff:
	// either match host git or fail loudly (never silently empty with nil err).
	checkRefusedOrHost := func(name string, args ...string) {
		t.Helper()
		want := host(args...)
		got, err := run(args...)
		if err != nil {
			if !strings.Contains(err.Error(), "not served") && !strings.Contains(err.Error(), "--external") {
				t.Errorf("%s: unexpected error wording: %v", name, err)
			}
			return // loud refusal is safe
		}
		if got != want {
			t.Errorf("%s: silent wrong output!\n got:\n%q\nwant:\n%q", name, got, want)
		}
	}

	// Clean tree: diff HEAD either matches host git (empty) or refuses loudly.
	checkRefusedOrHost("clean diff HEAD", "diff", "HEAD")

	// Build diverged branches main and side for A..B and A...B.
	host("checkout", "-q", "-b", "side")
	write("a.txt", "side-a\n")
	host("add", "a.txt")
	host("commit", "-q", "-m", "side change")

	host("checkout", "-q", "main")
	write("b.txt", "main-b\n")
	host("add", "b.txt")
	host("commit", "-q", "-m", "main change")

	// A..B: served natively, unchanged behavior (check hunks match host git).
	gotAB, err := run("diff", "main..side")
	if err != nil {
		t.Fatalf("diff main..side failed: %v", err)
	}
	for _, want := range []string{"diff --git a/a.txt b/a.txt", "-base-a", "+side-a", "diff --git a/b.txt b/b.txt", "-main-b", "+base-b"} {
		if !strings.Contains(gotAB, want) {
			t.Errorf("diff main..side missing %q in:\n%s", want, gotAB)
		}
	}

	// A...B diverged.
	checkRefusedOrHost("A...B diverged", "diff", "main...side")

	// Switch to side with dirty tracked change.
	host("checkout", "-q", "side")
	write("a.txt", "unstaged-a\n")

	// HEAD unstaged.
	checkRefusedOrHost("HEAD unstaged", "diff", "HEAD")

	// HEAD + path.
	checkRefusedOrHost("HEAD + path", "diff", "HEAD", "a.txt")

	// Other branch + dirty tree.
	checkRefusedOrHost("other branch + dirty tree", "diff", "main")

	// HEAD staged.
	host("add", "a.txt")
	checkRefusedOrHost("HEAD staged", "diff", "HEAD")
}
