package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The program's own exit status is what the next agent sees. A script whose
// limit refused a step must not end in success because something ran after it.
func TestScriptStoppedByLimitDoesNotSucceed(t *testing.T) {
	const f = "@guard(effects: \"read\")\nf() { echo x > n; }\n"
	for _, tc := range []struct {
		name, src string
		code      int
	}{
		{"later command", f + "f; echo done\n", 126},
		{"or true", f + "f || true\n", 126},
		{"explicit exit", f + "f; exit 0\n", 126},
		{"exit trap", "@guard(effects: \"read\")\nf() { trap 'touch n' EXIT; }\nf; echo done\n", 126},
		{"nothing refused", "@guard(effects: \"read\")\nf() { cat s.bsh; }\nf; exit 7\n", 7},
		{"another limit refused", "@limit(pids: 10)\n@guard(\"read\")\nf() { nohup /usr/bin/true; true; }\nf; exit 9\n", 9},
		{"open last line", f + "f; printf tail >&2\n", 126},
		{"no limit", "echo x > n; cat none; echo done\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "s.bsh"), []byte(tc.src), 0o600); err != nil {
				t.Fatal(err)
			}
			_, stderr, code := runBashyEntry(t, dir, []string{"BASHY_HOME=" + filepath.Join(dir, "home")}, "--bashsharp", "s.bsh")
			if code != tc.code {
				t.Errorf("exit %d, want %d; stderr %s", code, tc.code, stderr)
			}
			if got := strings.Contains(stderr, "\nbashy: NOT COMPLETE"); got != (tc.code == 126) {
				t.Errorf("reported stopped = %v; stderr %s", got, stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, "n")); tc.code == 126 && err == nil {
				t.Error("the refused write happened")
			}
		})
	}
}
