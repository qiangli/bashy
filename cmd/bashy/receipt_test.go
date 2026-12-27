//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScriptReceipt(t *testing.T) {
	bin := builtBashyBin(t)
	const line = "bashy: all checks passed ("
	for _, c := range []struct {
		name, script string
		args, env    []string
		want         string
	}{
		{name: "passed", script: "@ensure(\"test -f a\")\nf() { : > a; }\nf\n", want: line + "test -f a); no limit refused a step"},
		{name: "in a substitution", script: "ok() { true; }\n@ensure(\"ok\")\nf() { echo x; }\nx=$(f)\n", want: line + "ok)"},
		{name: "check failed", script: "@ensure(\"false\")\nf() { :; }\nf\n"},
		{name: "one failed and was ignored", script: "@ensure(\"true\")\nf() { :; }\n@ensure(\"false\")\ng() { :; }\nf\ng || :\nf\n"},
		{name: "limit refused", script: "@ensure(\"true\")\nf() { :; }\n@guard(effects: \"read\")\ng() { : > b; }\nf\ng\n:\n"},
		{name: "no checks", script: "f() { :; }\nf\n"},
		{name: "not reached", script: "@ensure(\"true\")\nf() { :; }\n"},
		{name: "off", script: "@ensure(\"true\")\nf() { :; }\nf\n", env: []string{"BASHY_RECEIPT=off"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "s.bsh")
			if err := os.WriteFile(file, []byte(c.script), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "--bashsharp", file)
			cmd.Dir = dir
			cmd.Env = append(append(os.Environ(), "BASHY_HINTS=off"), c.env...)
			var out, errs strings.Builder
			cmd.Stdout, cmd.Stderr = &out, &errs
			_ = cmd.Run()
			if strings.Contains(out.String(), "checks passed") {
				t.Errorf("the receipt is on standard output: %s", out.String())
			}
			if c.want == "" && strings.Contains(errs.String(), line) || !strings.Contains(errs.String(), c.want) {
				t.Errorf("want %q in:\n%s", c.want, errs.String())
			}
		})
	}
	cmd := exec.Command(bin, "--bashsharp", "-c", "@ensure(\"true\")\nf() { :; }\nf")
	if out, _ := cmd.CombinedOutput(); strings.Contains(string(out), line) {
		t.Errorf("a command line has a receipt: %s", out)
	}
}
