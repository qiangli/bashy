package agentos

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRegisteredPathsReadAsWindows(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_COMMANDS_DIR", dir)
	record := "name: zz-path\nexec: [/c/tools/bashy, --bashsharp, /c/apps/zz.bsh, /c/operand]\ncwd: /c/apps\n"
	file := filepath.Join(dir, "zz-path.yaml")
	if err := os.WriteFile(file, []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
	was := registeredWindows
	registeredWindows = true
	resetRegisteredIndex()
	t.Cleanup(func() { registeredWindows = was; resetRegisteredIndex() })

	rec, ok := registeredLookup("zz-path")
	if !ok {
		t.Fatal("record not found")
	}
	// An operand belongs to the script, which reads the shell's spelling.
	want := []string{"C:/tools/bashy", "--bashsharp", "C:/apps/zz.bsh", "/c/operand"}
	if !slices.Equal(rec.Exec, want) || rec.Cwd != "C:/apps" {
		t.Errorf("exec = %q cwd = %q", rec.Exec, rec.Cwd)
	}
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), "/c/apps/zz.bsh") {
		t.Errorf("record was rewritten:\n%s", got)
	}
}
