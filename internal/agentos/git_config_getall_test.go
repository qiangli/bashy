package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// todo 8a10e79f: `git config --get-all` is a documented git flag
// (git-config(1)) that bashy git refused. It prints every value of a
// multi-valued key, one per line; --global reads only the global file; an
// unset key prints nothing and exits non-zero.
func TestGitConfigGetAll(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	global := "[credential \"https://github.com\"]\n\thelper =\n\thelper = !gh auth git-credential\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(global), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	run := func(args ...string) (string, error) {
		cmd := gitCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return buf.String(), err
	}
	key := "credential.https://github.com.helper"
	want := "\n!gh auth git-credential\n"
	for _, args := range [][]string{
		{"config", "--global", "--get-all", key},
		{"config", "--get-all", key},
	} {
		if out, err := run(args...); err != nil || out != want {
			t.Errorf("git %v = %q, %v; want %q", args, out, err, want)
		}
	}
	if out, err := run("config", "--get-all", "credential.https://example.com.helper"); err == nil || out != "" {
		t.Errorf("unset key: out=%q err=%v; want silent failure", out, err)
	}
	if _, err := run("config", "--get-all", key, "value"); err == nil {
		t.Error("--get-all with a value accepted")
	}
}
