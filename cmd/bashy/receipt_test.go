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
	const line = "bashy: checks passed ("
	for _, c := range []struct {
		name, script string
		args, env    []string
		want         string
		code         int
	}{
		{name: "passed", script: "@ensure(\"test -f a\")\nf() { : > a; }\nf\n", want: line + "test -f a); no limit refused a step"},
		{name: "in a substitution", script: "ok() { true; }\n@ensure(\"ok\")\nf() { echo x; }\nx=$(f)\n", want: line + "ok)"},
		{name: "above a command", script: "@ensure(\"test -s a\")\necho x | sort > a\n", want: line + "test -s a)"},
		{name: "above a command, failed", script: "@ensure(\"test ! -e a\")\necho x > a\necho y > b\n", code: 3},
		{name: "the value at the time of the check", script: "v=1\n@ensure(\"test \\\"$v\\\" = 2\")\nv=2\n", want: line + `test "$v" = 2)`},
		{name: "a check over exec", script: "@ensure(\"false\")\nexec /bin/echo x\n", code: 3},
		{name: "a check still open", script: "@ensure(\"true\")\ntrue\n@ensure(\"false\")\nsleep 2 &\n", want: "a background job with a check still runs", code: 3},
		{name: "a precondition still open", script: "@ensure(\"true\")\ntrue\n@require(\"sleep 1; false\")\ntrue &\n", want: "a background job with a check still runs", code: 3},
		{name: "a checked function in the background", script: "@ensure(\"false\")\nf() { :; }\n{ sleep 1; f; } &\n", want: "a background job with a check still runs", code: 3},
		{name: "a function that calls it in the background", script: "@ensure(\"false\")\nf() { :; }\ng() { sleep 1; f; }\ng &\n", want: "a background job with a check still runs", code: 3},
		{name: "a checked coprocess", script: "@ensure(\"false\")\nf() { sleep 1; }\ncoproc f\n", want: "a background job with a check still runs", code: 3},
		{name: "a precondition made before the job ends", script: "@require(\"true\")\nsleep 1 &\nsleep 0.3\n", want: line + "true); a background job still runs"},
		{name: "a check made before the job ends", script: "{\n@ensure(\"true\")\ntrue\nsleep 1; } &\nsleep 0.3\n", want: line + "true)"},
		{name: "a check above a job", script: "@ensure(\"true\")\n@require(\"test -d .\")\nsleep 0 &\nwait\n", want: line + "test -d .; true); no limit"},
		{name: "only a precondition", script: "@require(test -d .)\necho x\n", want: line + "test -d .); no limit"},
		{name: "a job without a check", script: "@ensure(\"true\")\ntrue\nsleep 1 &\n", want: line + "true)"},
		{name: "a check in the background, awaited", script: "@ensure(\"true\")\nsleep 0.1 &\nwait\n", want: line + "true)"},
		{name: "a broken decorator outside", script: "@ensure(\"true\")\ntrue\n@missing()\n@ensure(\"false\")\necho x || :\n", want: "checks NOT made (false, line 4)", code: 1},
		{name: "a function that is named but not called", script: "@ensure(\"true\")\ntrue\n@ensure(\"false\")\nf() { :; }\ntrue || f\n", want: line + "true); checks NOT made (false, line 3)"},
		{name: "a function that only shares its name", script: "@ensure(\"false\")\nf() { :; }\nf=hi\necho x > f\n", want: "f has an @ensure and is not called anywhere", code: 2},
		{name: "a command that fails under !", script: "set -e\n@ensure(\"true\")\n! true\n:\n", want: "checks NOT made (true, line 2)"},
		{name: "a broken decorator inside", script: "@ensure(\"true\")\ntrue\n@ensure(\"true\")\n@missing()\necho x || :\n", want: line + "true); checks NOT made (true, line 3)", code: 1},
		{name: "under set -e", script: "set -e\n@require(\"false\")\necho x > b\n", code: 3},
		{name: "a check above a whole line", script: "@ensure(\"true\")\ntrue\n@ensure(\"echo\")\nfalse || :\n", want: line + "true; echo)"},
		{name: "every check that was not made", script: "@ensure(\"echo 1\")\nf() { :; }\n@ensure(\"echo 2\")\ng() { :; }\nfalse && { f; g; }\n:\n", want: "checks NOT made (echo 1, line 1; echo 2, line 3)"},
		{name: "a panic that somebody recovers", script: "@ensure(\"false\")\nfunc f() { panic(\"boom\"); }\nfunc g() {\n defer func() { v := recover(); echo \"caught $v\"; }()\n f()\n}\ng()\necho done\n", want: "checks NOT made (false, line 1)"},
		{name: "a job that calls back", script: "@ensure(\"true\")\ntrue\n@require(\"false\")\nf() { :; }\n{ sleep 1; mapfile -C f -c 1 <<<x; } &\n", want: line + "true); checks NOT made (false, line 3); a background job still runs, and whether it holds is not known"},
		{name: "a job that calls back by builtin", script: "@ensure(\"true\")\ntrue\n@require(\"false\")\nf() { :; }\n{ sleep 1; builtin eval f; } &\n", want: line + "true); checks NOT made (false, line 3); a background job still runs, and whether it holds is not known"},
		{name: "a job beside a quoted alias", script: "@ensure(\"true\")\nf() { :; }\nf\nalias 'll=ls -l'\nsleep 1 &\n", want: line + "true)"},
		{name: "the same place in an eval", script: "if false; then\n@ensure(\"false\")\ntrue\nfi\neval $'\\n@ensure(\"true\")\\ntrue'\n", want: "checks NOT made (false, line 2)"},
		{name: "a job that the shell calls back", script: "@ensure(\"true\")\ntrue\n@require(\"false\")\ncommand_not_found_handle() { :; }\n{ sleep 1; no_such_command; } &\n", want: line + "true); checks NOT made (false, line 3); a background job still runs, and whether it holds is not known"},
		{name: "a job in a function called command", script: "@ensure(\"true\")\ntrue\n@require(\"false\")\nf() { :; }\ncommand() { f; }\n{ sleep 1; command echo hi; } &\n", want: "a background job with a check still runs", code: 3},
		{name: "a job that passes a checked function by", script: "@require(\"true\")\nsleep() { echo function; }\nsleep\ncommand sleep 1 &\n", want: line + "true); a background job still runs"},
		{name: "a precondition at the same place in an eval", script: "if false; then\n@ensure(\"test -d .\")\ntrue\nfi\neval $'\\n@require(\"test -d .\")\\ntrue'\n", want: "checks NOT made (test -d ., line 2)"},
		{name: "the same check at the same place in an eval", script: "if false; then\n@ensure(\"true\")\ntrue\nfi\neval $'\\n@ensure(\"true\")\\ntrue'\n", want: line + "true); checks NOT made (true, line 2)"},
		{name: "the same check at the same place in a check", script: "if false; then\n@ensure(\"test -d .\")\ntrue\nfi\n@ensure('\n@ensure(\"test -d .\")\ntrue')\ntrue\n", want: "checks NOT made (test -d ., line 2)"},
		{name: "a function that the shell calls", script: "@ensure(\"true\")\ncommand_not_found_handle() { echo handled; }\nmissing_xyz\n", want: line + "true)"},
		{name: "a job beside an alias", script: "@ensure(\"true\")\nf() { :; }\nf\nalias ll=\"ls -l\"\nsleep 1 &\n", want: line + "true)"},
		{name: "inside a line", script: "if false; then @ensure(\"false\"); echo no; fi\nif true; then @ensure(\"true\"); echo yes; fi\n", want: line + "true); checks NOT made (false, line 1)"},
		{name: "called by an alias", script: "@ensure(\"true\")\nf() { :; }\nshopt -s expand_aliases\nalias run=f\nrun\n", want: line + "true)"},
		{name: "a function that shares the name of a variable", script: "@ensure(\"true\")\nfoo() { :; }\nfoo=bar\necho \"$foo\"\n", want: "foo has an @ensure and is not called anywhere", code: 2},
		{name: "exit in a precondition", script: "@ensure(\"false\")\n@require(\"exit 0\")\necho body\n", want: "postcondition failed: false", code: 3},
		{name: "a job that calls what a variable names", script: "@ensure(\"true\")\ntrue\n@require(\"false\")\nf() { :; }\nfn=f\n{ sleep 1; \"$fn\"; } &\n", want: line + "true); checks NOT made (false, line 3); a background job still runs, and whether it holds is not known"},
		{name: "a job that only names it", script: "@ensure(\"true\")\nf() { :; }\nf\n{ sleep 1; echo f; } &\n", want: line + "true)"},
		{name: "a check without text", script: "@ensure()\necho x\necho y > b\n", code: 1},
		{name: "a check that is not met before", script: "@ensure(\"true\")\ntrue\n@require(\"false\")\ntrue\necho y > b\n", code: 3},
		{name: "check failed", script: "@ensure(\"false\")\nf() { :; }\nf\n", code: 3},
		{name: "one failed and was ignored", script: "@ensure(\"true\")\nf() { :; }\n@ensure(\"false\")\ng() { :; }\nf\ng || :\nf\n"},
		{name: "limit refused", script: "@ensure(\"true\")\nf() { :; }\n@guard(effects: \"read\")\ng() { : > b; }\nf\ng\n:\n", code: 126},
		{name: "a precondition failed", script: "@ensure(\"true\")\nf() { :; }\n@require(\"false\")\ng() { :; }\nf\ng\n", code: 3},
		{name: "a check names two spaces", script: "@ensure('test \"a  b\" != \"a b\"')\nf() { :; }\nf\n", want: `(test "a  b" != "a b")`},
		{name: "no checks", script: "f() { :; }\nf\n"},
		{name: "not reached", script: "@ensure(\"true\")\nf() { :; }\nfalse && f\n:\n", want: "checks NOT made (true, line 1)"},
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
			if code := cmd.ProcessState.ExitCode(); code != c.code {
				t.Errorf("exit %d, want %d", code, c.code)
			}
			if strings.Contains(out.String(), "checks passed") {
				t.Errorf("the receipt is on standard output: %s", out.String())
			}
			if c.want == "" && strings.Contains(errs.String(), line) || !strings.Contains(errs.String(), c.want) {
				t.Errorf("want %q in:\n%s", c.want, errs.String())
			}
		})
	}
	t.Run("the same line of another file", func(t *testing.T) {
		dir := t.TempDir()
		for name, text := range map[string]string{"lib.bsh": "@ensure(\"true\")\necho sourced\n", "s.bsh": "@ensure(\"true\")\nf() { echo yes; }\n. ./lib.bsh\nfalse && f\n:\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, file := range []string{"s.bsh", "./s.bsh", filepath.Join(dir, "s.bsh")} {
			cmd := exec.Command(bin, file)
			cmd.Dir = dir
			if out, _ := cmd.CombinedOutput(); !strings.Contains(string(out), line+"true); checks NOT made (true, line 1)") {
				t.Errorf("%s:\n%s", file, out)
			}
		}
	})
	cmd := exec.Command(bin, "--bashsharp", "-c", "@ensure(\"true\")\nf() { :; }\nf")
	if out, _ := cmd.CombinedOutput(); strings.Contains(string(out), line) {
		t.Errorf("a command line has a receipt: %s", out)
	}
}
