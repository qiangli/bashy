package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	outgit "github.com/qiangli/yoke/git"
)

func TestGitNativeWriteArguments(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	run := func(args ...string) (string, error) {
		t.Helper()
		cmd := gitCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}
	mustRun := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v (%s)", args, err, out)
		}
		return out
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustRun("init", "-q", "-b", "main")
	for _, name := range []string{"a", "sp ace", "staged"} {
		write(name, "base\n")
	}
	mustRun("add", ".")
	mustRun("commit", "-qm", "base")
	write("staged", "held\n")
	mustRun("add", "staged")
	write("a", "dirty a\n")
	write("sp ace", "dirty b\n")
	if out, err := run("add", "a", "missing"); err == nil {
		t.Fatalf("add accepted a missing path: %q", out)
	} else if failure, ok := err.(*gitExitError); !ok || failure.code != 128 {
		t.Fatalf("add error %v, want exit 128", err)
	}
	mustRun("restore", "-qSWsHEAD", "--", "sp ace")
	write("sp ace", "dirty b\n")
	out := mustRun("commit", "--only", "-m", "both", "a", "--", "sp ace")
	if !strings.HasSuffix(out, " 2 files changed, 2 insertions(+), 2 deletions(-)\n") {
		t.Errorf("partial commit summary %q", out)
	}
	for name, want := range map[string]string{"HEAD:a": "dirty a\n", "HEAD:sp ace": "dirty b\n", "HEAD:staged": "base\n", ":staged": "held\n"} {
		got, err := outgit.Exec(t.Context(), root, []string{"show", name})
		if err != nil || got.ExitCode != 0 || got.Stdout != want {
			t.Errorf("show %s: %+v %v, want %q", name, got, err, want)
		}
	}
	tree := mustRun("write-tree")
	if len(strings.TrimSpace(tree)) != 40 {
		t.Fatalf("write-tree result %q", tree)
	}
	if _, err := os.Stat("/usr/bin/git"); err == nil {
		out, err := exec.Command("/usr/bin/git", "write-tree").Output()
		if err != nil || string(out) != tree {
			t.Errorf("system write-tree result %q, %v, want %q", out, err, tree)
		}
	}
	out = mustRun("commit", "-m", "staged only")
	if !strings.HasSuffix(out, "] staged only\n 1 file changed, 1 insertion(+), 1 deletion(-)\n") {
		t.Errorf("ordinary commit summary %q", out)
	}
	got := mustRun("show", "HEAD:staged")
	if got != "held\n" {
		t.Errorf("ordinary commit recorded %q, want staged data", got)
	}
	out, err := run("commit", "-m", "empty")
	if failure, ok := err.(*gitExitError); !ok || failure.code != 1 ||
		out != "On branch main\nnothing to commit, working tree clean\n" {
		t.Errorf("empty commit: stdout %q, error %v", out, err)
	}
}

func TestGitReflogReadsExistingEntries(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=Test", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-qm", "found"}} {
		if out, err := exec.Command("/usr/bin/git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	cmd := gitCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"reflog"})
	if err := cmd.Execute(); err != nil || !strings.Contains(out.String(), "HEAD@{0}: commit (initial): found") {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestGitCommitAllPreservesFilesInsideLegacyNestedCheckout(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(key, "T")
	}
	for _, key := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(key, "t@t")
	}
	git := func(args ...string) string {
		t.Helper()
		data, err := exec.Command("/usr/bin/git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s %v", args, data, err)
		}
		return string(data)
	}
	git("init", "-q")
	if err := os.WriteFile("a", []byte("base"), 0644); err != nil {
		t.Fatal(err)
	}
	git("add", "a")
	git("commit", "-qm", "base")
	git("clone", "-q", ".", "sub")
	git("update-index", "--add", "--cacheinfo", "100644", strings.TrimSpace(git("rev-parse", "HEAD:a")), "sub/a")
	git("commit", "-qm", "legacy")
	before := git("rev-parse", "HEAD")
	if err := os.WriteFile("a", []byte("edit"), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := gitCmd()
	cmd.SetArgs([]string{"commit", "-am", "edit"})
	err := cmd.Execute()
	if err != nil && git("rev-parse", "HEAD") != before {
		t.Fatal("refusal moved HEAD")
	}
	if got := git("show", "HEAD:sub/a"); got != "base" {
		t.Fatalf("lost nested file: %q", got)
	}
	if got := git("diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("unexpected staged changes: %q", got)
	}
	cmd = gitCmd()
	cmd.SetArgs([]string{"rm", "-r", "--cached", "sub"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := git("ls-files", "sub"); got != "" {
		t.Fatalf("recovery left %q", got)
	}
	if data, err := os.ReadFile("sub/a"); err != nil || string(data) != "base" {
		t.Fatalf("nested file %q: %v", data, err)
	}

}
