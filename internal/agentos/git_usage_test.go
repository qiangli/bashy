package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// -h among other arguments: for grep it means no file names; elsewhere it is a
// wrong call, whose usage text must not look like an answer.
func TestGitDashH(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "a"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Skipf("no git here: %v %s", err, out)
		}
	}
	t.Chdir(dir)
	for _, c := range []struct {
		args []string
		out  string
		fail bool
	}{
		{args: []string{"grep", "-h", "x", "--", "a"}, out: "x\n"},
		{args: []string{"blame", "-h", "a"}, fail: true},
	} {
		cmd := gitCmd()
		var out, errs bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errs)
		cmd.SetArgs(c.args)
		err := cmd.Execute()
		if out.String() != c.out || (err != nil) != c.fail {
			t.Errorf("%v: %q, %v; %s", c.args, out.String(), err, errs.String())
		}
	}
}
