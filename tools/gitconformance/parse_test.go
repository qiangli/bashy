package gitconformance

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseTAPByName(t *testing.T) {
	input := `### SCRIPT t7102-reset.sh
ok 1 - reset --hard preserves ignored file
not ok 2 - reset --merge keeps local edits
ok 3 - reset with tty # skip missing prereq TTY
not ok 4 - reset --patch # refused unserved option
`
	got := ParseTAP(strings.NewReader(input))
	want := []Result{
		{Script: "t7102-reset.sh", Name: "reset --hard preserves ignored file", Status: StatusPass},
		{Script: "t7102-reset.sh", Name: "reset --merge keeps local edits", Status: StatusFail},
		{Script: "t7102-reset.sh", Name: "reset with tty", Status: StatusSkip},
		{Script: "t7102-reset.sh", Name: "reset --patch", Status: StatusRefused},
	}
	if len(got) != len(want) {
		t.Fatalf("len=%d, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %+v, want %+v", i, got[i], want[i])
		}
	}
	formatted := Format(got)
	if !strings.Contains(formatted, "t7102-reset.sh | reset --hard preserves ignored file | PASS") {
		t.Fatalf("unexpected format:\n%s", formatted)
	}
}

func TestRunShRefusesOnDarwin(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Darwin refusal guard test")
	}
	fake := filepath.Join(t.TempDir(), "fake.tar.gz")
	cmd := exec.Command("bash", "run.sh",
		"--suite-archive", fake,
		"--bashy-bin", "/bin/true",
		"--out", t.TempDir(),
		"--phase", "safety")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected run.sh to refuse on macOS, got output: %s", out)
	}
	if !strings.Contains(string(out), "Linux gate lane only") {
		t.Fatalf("unexpected refusal output: %s", out)
	}
}
