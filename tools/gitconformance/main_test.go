package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeRun(t *testing.T, control, bashy, log string) string {
	t.Helper()
	dir := t.TempDir()
	for path, text := range map[string]string{
		"scripts.txt":                        "t7102-reset.sh\n",
		"control/tap/t7102-reset.sh":         control,
		"bashy/tap/t7102-reset.sh":           bashy,
		"bashy/test-results/t7102-reset.out": log,
	} {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReportNamesEveryTest(t *testing.T) {
	control := `ok 1 - setup
ok 2 - reset --hard
not ok 3 - broken here
ok 4 - needs a terminal # skip missing TTY
ok 5 - reset --patch
ok 6 - uses the patch
ok 7 - at the end
1..7
`
	bashy := `ok 1 - setup
not ok 2 - reset --hard
not ok 3 - broken here
ok 4 - needs a terminal # skip missing TTY
not ok 5 - reset --patch
not ok 6 - uses the patch
`
	log := `### bashy-git call
expecting success of 7102.2 'reset --hard': 
### bashy-git call
expecting success of 7102.5 'reset --patch': 
### bashy-git call
### bashy-git refused: bashy git: nothing ran.
expecting success of 7102.6 'uses the patch': 
`
	dir := writeRun(t, control, bashy, log)
	var out strings.Builder
	if err := report(dir, &out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "results.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := `PASS | t7102-reset.sh | 1 | setup | 
FAIL | t7102-reset.sh | 2 | reset --hard | 
SKIP | t7102-reset.sh | 3 | broken here | no pass with real git here
SKIP | t7102-reset.sh | 4 | needs a terminal | no pass with real git here
REFUSED | t7102-reset.sh | 5 | reset --patch | bashy git: nothing ran.
AFTER | t7102-reset.sh | 6 | uses the patch | bashy git: nothing ran.
NO-RESULT | t7102-reset.sh | 7 | at the end | bashy git: nothing ran.
`
	if string(got) != want {
		t.Errorf("got:\n%swant:\n%s", got, want)
	}
}

// A check that fails after bashy git said "done" is the dangerous kind. It must
// not share a name with a call that ended in an error, nor hide behind an
// earlier refusal. A pass that only exists because a call was refused is no proof.
func TestReportSeparatesSilentResults(t *testing.T) {
	control := "ok 1 - a\nok 2 - b\nok 3 - c\nok 4 - d\nok 5 - e\nok 6 - f\n1..6\n"
	bashy := "not ok 1 - a\nnot ok 2 - b\nnot ok 3 - c\nok 4 - d\nnot ok 5 - e\nnot ok 6 - f\n1..6\n"
	log := `expecting success of 7102.1 'a': 
+ git reset --hard
### bashy-git call: reset --hard
### bashy-git exit: 0
+ test_path_is_missing new
error: last command exited with $?=1
expecting success of 7102.2 'b': 
+ git reset HEAD
### bashy-git call: reset HEAD
### bashy-git exit: 1
error: last command exited with $?=1
expecting success of 7102.3 'c': 
+ test_must_fail git reset --hard nope
### bashy-git call: reset --hard nope
### bashy-git exit: 0
test_must_fail: command succeeded: git reset --hard nope
error: last command exited with $?=1
expecting success of 7102.4 'd': 
+ test_must_fail git reset --bad
### bashy-git call: reset --bad
### bashy-git refused: nothing ran
### bashy-git exit: 2
expecting success of 7102.5 'e': 
+ git reset -p
### bashy-git call: reset -p
### bashy-git refused: nothing ran
### bashy-git refused but changed: ./file
### bashy-git exit: 2
error: last command exited with $?=2
expecting success of 7102.6 'f': 
+ git reset --soft HEAD^
### bashy-git call: reset --soft HEAD^
### bashy-git exit: 0
+ test_cmp expect actual
error: last command exited with $?=1
`
	dir := writeRun(t, control, bashy, log)
	if err := report(dir, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "results.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := `SILENT | t7102-reset.sh | 1 | a | git reset --hard => 0; then: test_path_is_missing new
ERROR | t7102-reset.sh | 2 | b | git reset HEAD => 1; then: git reset HEAD
SILENT | t7102-reset.sh | 3 | c | git reset --hard nope => 0; then: test_must_fail git reset --hard nope
PASS-REFUSED | t7102-reset.sh | 4 | d | nothing ran
REFUSED-CHANGED | t7102-reset.sh | 5 | e | ./file; nothing ran
AFTER-SILENT | t7102-reset.sh | 6 | f | git reset --soft HEAD^ => 0; then: test_cmp expect actual; earlier: nothing ran
`
	if string(got) != want {
		t.Errorf("got:\n%swant:\n%s", got, want)
	}
}

func TestReportRefusesAnotherGit(t *testing.T) {
	log := "### bashy-git call: init\n### bashy-git exit: 0\n### other git reached: $HOME/x/git status\n"
	err := report(writeRun(t, "ok 1 - setup\n1..1\n", "ok 1 - setup\n1..1\n", log), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "reached another git") {
		t.Fatalf("got %v, want a refusal of the run", err)
	}
}

func TestReportRefusesARunThatProvesNothing(t *testing.T) {
	for name, c := range map[string]struct{ control, bashy, log, want string }{
		"control stopped": {"error: unknown test option\n", "ok 1 - setup\n1..1\n", "### bashy-git call\n", "did not finish"},
		"control fails":   {"not ok 1 - setup\n1..1\n", "ok 1 - setup\n1..1\n", "### bashy-git call\n", "proves nothing"},
		"other git ran":   {"ok 1 - setup\n1..1\n", "ok 1 - setup\n1..1\n", "", "never called bashy git"},
		"empty bashy tap": {"ok 1 - setup\n1..1\n", "", "### bashy-git call: init\n### bashy-git exit: 1\n", "produced no TAP result"},
	} {
		t.Run(name, func(t *testing.T) {
			err := report(writeRun(t, c.control, c.bashy, c.log), &strings.Builder{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestRunRefusesOutsideLinux(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the guard is for a developer's Mac")
	}
	out, err := exec.Command("bash", "run.sh", "--out", t.TempDir()).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "Linux test lane only") {
		t.Fatalf("got %v: %s", err, out)
	}
}

// Each of these once spoiled a run without an error: bashy's own files landed
// in the tested repository, and writing a trap over one hard link of git
// replaced the control git too.
func TestRunKeepsItsOwnFilesApart(t *testing.T) {
	b, err := os.ReadFile("run.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"BASHY_HOME=", "XDG_CACHE_HOME=", "BASHY_OTEL_SPOOL=", "! -path './.bashy/*'", "rm -f \"$f\"\n  cp \"$WORK/trap\" \"$f\"", "without another git on PATH"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("run.sh no longer has %q", want)
		}
	}
}
