//go:build e2e

package facese2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/bashy/internal/mcpcard"
)

func scriptSandbox(t *testing.T) (string, func(...string) *exec.Cmd, func(...string) string) {
	t.Helper()
	bin := os.Getenv("BASHY_BIN")
	if bin == "" {
		t.Skip(rerun)
	}
	bin, err := filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = home
		cmd.Env = []string{
			"HOME=" + home, "USERPROFILE=" + home, "TMPDIR=" + home, "TEMP=" + home,
			"BASHY_HOME=" + filepath.Join(home, "state"),
			"XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
			"BASHY_COMMANDS_DIR=" + filepath.Join(home, "commands"),
			"BASHY_HINTS=off", "BASHY_ADAPTER_INPROC=1", "BASHY_OFFLINE=1", "BASHY_SPRINT_ANNOUNCE=0",
			"PATH=" + strings.Join([]string{filepath.Dir(bin), "/usr/bin", "/bin"}, string(os.PathListSeparator)),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=file",
		}
		if root := os.Getenv("SYSTEMROOT"); root != "" {
			cmd.Env = append(cmd.Env, "SYSTEMROOT="+root)
		}
		return cmd
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := command(args...).Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Log(string(exit.Stderr))
			}
			t.Fatalf("bashy %q failed: %v. %s", args, err, rerun)
		}
		return string(out)
	}

	return home, command, run
}

func TestScriptFacesE2E(t *testing.T) {
	home, command, run := scriptSandbox(t)
	const title = "Script view sample"
	run("git", "init", "-q")
	run("sprint", "add", title, "--json")
	// The first command emits graph NDJSON. Its cursor must end that
	// section, leaving both pretty-printed JSON objects for the next two.
	const script = "sprint board --json --brief; shape status --all --json; resource system --json"
	wire := run("ui", "-c", script, "--json")
	var view mcpcard.View
	if err := json.Unmarshal([]byte(wire), &view); err != nil || view.Schema != viewSchema || len(view.Blocks) != 3 {
		t.Fatalf("expected three sections: %v, got %d. %s", err, len(view.Blocks), rerun)
	}
	terminal := run("ui", "-c", script)
	path := filepath.Join(home, "page.html")
	receipt := run("ui", "--surface=web", "-c", script, "-o", path)
	if len(receipt) > 512 || !strings.Contains(receipt, path) || strings.Contains(receipt, title) || strings.Contains(receipt, "<") {
		t.Fatalf("unexpected receipt %.512q. %s", receipt, rerun)
	}
	page, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	checkHTML(t, "script", string(page))
	for i, name := range []string{"sprint board", "shape status", "resource system"} {
		if b := view.Blocks[i]; b.Type != mcpcard.BlockSection || b.Title != name || !strings.Contains(receipt, name+" (") {
			t.Fatalf("section %d = %q, receipt %q. %s", i, b.Title, receipt, rerun)
		}
	}
	// Resource figures are live, so compare labels and stable fixture values.
	for surface, text := range map[string]string{"json": view.Text(), "terminal": terminal, "web": string(page)} {
		for _, value := range []string{"sprint board", title, "shape status", "apps", "resource system", "cpu"} {
			if !strings.Contains(text, value) {
				t.Errorf("%s missing %q. %s", surface, value, rerun)
			}
		}
	}
	const mixed = `echo '{"note":1}'; echo plain-note`
	file := filepath.Join(home, "mixed.bsh")
	writeFixture(t, file, mixed)
	stdin := command("ui", "-")
	stdin.Stdin = strings.NewReader(mixed)
	got, err := stdin.Output()
	if want := run("ui", "-c", mixed); err != nil || !strings.Contains(want, "plain-note") || run("ui", file) != want || string(got) != want {
		t.Fatalf("file, -c and stdin should agree, got %q on stdin: %v. %s", got, err, rerun)
	}
	out, err := command("ui", "-c", "echo first; false; echo unreachable").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "false") || !strings.Contains(string(out), "--help") || strings.Contains(string(out), "unreachable") {
		t.Fatalf("expected a failing step and fix, got %q, %v. %s", out, err, rerun)
	}
}
