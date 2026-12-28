package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritesOnlyInheritedGitConfig(t *testing.T) {
	bin := writesOnlyTestBinary(t)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Count name")
	t.Setenv("GIT_CONFIG_KEY_1", "user.email")
	t.Setenv("GIT_CONFIG_VALUE_1", "test@example.invalid")

	for _, params := range []string{"", "'user.name'='Hook name'"} {
		t.Setenv("GIT_CONFIG_PARAMETERS", params)
		parent := t.TempDir()
		run := func(dir, program string, args ...string) string {
			t.Helper()
			cmd := exec.Command(program, args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v: %s", args[0], err, out)
			}
			return string(out)
		}
		host, native := filepath.Join(parent, "host"), filepath.Join(parent, "native")
		for _, dir := range []string{host, native} {
			run(parent, "/usr/bin/git", "init", "-qb", "main", dir)
		}
		want := run(host, "/usr/bin/git", "config", "--get", "user.name")
		want += run(host, "/usr/bin/git", "commit", "--allow-empty", "-qm", "base")
		script := "# Writes only: .\nset -e\ngit config --get user.name\ngit commit --allow-empty -qm base\n"
		if err := os.WriteFile(filepath.Join(native, "run.bsh"), []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		if got := run(native, bin, "--bashsharp", "run.bsh"); strings.TrimSuffix(got, "\nbashy: the limit held: this run could write only .\n") != want {
			t.Errorf("output %q, want %q", got, want)
		}
		for _, args := range [][]string{{"rev-parse", "HEAD"}, {"reflog", "-1", "--format=%H %gs"}, {"ls-files", "--stage"}} {
			if got, want := run(native, "/usr/bin/git", args...), run(host, "/usr/bin/git", args...); got != want {
				t.Errorf("%v: got %q, want %q", args, got, want)
			}
		}
	}
}

func TestWritesOnlyConfigFromGitHook(t *testing.T) {
	bin := writesOnlyTestBinary(t)
	t.Setenv("TEST_BASHY_BINARY", bin)
	for _, useNative := range []string{"0", "1"} {
		t.Setenv("TEST_BASHY_HOOK", useNative)
		dir := t.TempDir()
		run := func(args ...string) string {
			t.Helper()
			cmd := exec.Command("/usr/bin/git", args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v: %s", args[0], err, out)
			}
			return string(out)
		}
		run("init", "-qb", "main")
		hook := "#!/bin/sh\nif [ \"$TEST_BASHY_HOOK\" = 1 ]; then\n" +
			"  exec \"$TEST_BASHY_BINARY\" --bashsharp read.bsh\nfi\n" +
			"exec /usr/bin/git config --get user.name\n"
		if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", "pre-commit"), []byte(hook), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "read.bsh"), []byte("# Writes only: nothing\ngit config --get user.name\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if out := run("-c", "user.name=Hook's name", "-c", "user.email=test@example.invalid",
			"commit", "--allow-empty", "-qm", "base"); strings.TrimSuffix(out, "\nbashy: the limit held: this run could write nothing\n") != "Hook's name\n" {
			t.Errorf("hook output %q", out)
		}
	}
}
