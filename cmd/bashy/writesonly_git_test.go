//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Bashy's own git runs under a claim that names .git, and changes only what the
// claim covers.
func TestWritesOnlyGit(t *testing.T) {
	bin := builtBashyBin(t)
	const claim = "# Writes only: items, .git\n"
	for name, c := range map[string]struct {
		script, says string
		code         int
	}{
		"it reads":                      {script: "# Writes only: nothing\ngit status --short\ngit log --oneline\ngit rev-parse HEAD\n", says: "the limit held"},
		"it commits":                    {script: claim + "echo 2 > items/a\ngit add items\ngit commit -m two\n", says: "the limit held"},
		"from a folder":                 {script: claim + "cd items\necho 2 > a\ngit add a\ngit -C .. commit -m two\n", says: "the limit held"},
		"in a worktree":                 {script: claim + "w=$(mktemp -d)\ngit worktree add --detach \"$w/w\" HEAD\necho 3 > \"$w/w/items/a\"\ngit -C \"$w/w\" commit -m w -- items\ngit worktree remove --force \"$w/w\"\n", says: "the limit held"},
		"a commit not named":            {script: "# Writes only: items\necho 2 > items/a\ngit commit -m two -- items\n", says: "nothing was run", code: 126},
		"known when it runs":            {script: "# Writes only: items\nv=tag\ngit $v x\n", says: "which the script does not name", code: 126},
		"a file not named":              {script: claim + "git checkout -- other\n", says: "other", code: 126},
		"a branch":                      {script: claim + "git checkout main\n", says: "may change any file", code: 126},
		"another program":               {script: claim + "git --external status\n", says: "cannot tell what this git call writes", code: 126},
		"a setting of the environment":  {script: claim + "export GIT_WORK_TREE=other\ngit tag x\n", says: "cannot tell what this git call writes", code: 126},
		"a file of its output":          {script: claim + "git diff --output=other/b\n", says: "cannot tell what this git call writes", code: 126},
		"the network, or another place": {script: claim + "git push . main:x\n", says: "cannot tell what this git call writes", code: 126},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			run := func(script string) (string, int) {
				file := filepath.Join(dir, "s.sh")
				if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(bin, "s.sh")
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "BASHY_AGENTIC=1", "GIT_CONFIG_GLOBAL=/dev/null",
					"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
				out, _ := cmd.CombinedOutput()
				return string(out), cmd.ProcessState.ExitCode()
			}
			if out, code := run("bashy git init -b main . && mkdir items other && echo 1 > items/a && echo 1 > other/b && bashy git add items other && bashy git commit -m one && echo 5 > other/b\n"); code != 0 {
				t.Fatalf("exit %d\n%s", code, out)
			}
			out, code := run(c.script)
			if code != c.code || !strings.Contains(out, c.says) {
				t.Errorf("exit %d, want %d and %q\n%s", code, c.code, c.says, out)
			}
			if text, _ := os.ReadFile(filepath.Join(dir, "other", "b")); string(text) != "5\n" {
				t.Errorf("other/b was changed to %q", text)
			}
		})
	}
}
