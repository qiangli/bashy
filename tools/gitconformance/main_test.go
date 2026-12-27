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

func TestReportRefusesARunThatProvesNothing(t *testing.T) {
	for name, c := range map[string]struct{ control, log, want string }{
		"control stopped": {"error: unknown test option\n", "### bashy-git call\n", "did not finish"},
		"control fails":   {"not ok 1 - setup\n1..1\n", "### bashy-git call\n", "proves nothing"},
		"other git ran":   {"ok 1 - setup\n1..1\n", "", "never called bashy git"},
	} {
		t.Run(name, func(t *testing.T) {
			err := report(writeRun(t, c.control, "ok 1 - setup\n1..1\n", c.log), &strings.Builder{})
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
