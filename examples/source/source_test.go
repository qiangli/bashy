package source

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_WATCH_DIR", "")
	t.Setenv("BASHY_COMMANDS_DIR", filepath.Join(home, "commands"))
	dir := filepath.Join(home, "watch", "presets")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("source.bsh")
	if err != nil {
		t.Fatal(err)
	}
	bin := os.Getenv("SOURCE_TEST_BASHY")
	args := []string{"source", "ls", "--json"}
	if bin == "" {
		bin = "bashy"
		args = []string{"--bashsharp", script, "ls", "--json"}
	}
	run := func() ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), bin, args...)
		cmd.Dir = home
		out, err := cmd.Output()
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.Stderr, err
		}
		return out, err
	}
	if out, err := run(); err != nil || strings.TrimSpace(string(out)) != "[]" {
		t.Fatalf("empty: %v %s", err, out)
	}
	file := filepath.Join(dir, "feed.json")
	if err := os.WriteFile(file, []byte(`{"name":"ideas","sources":[{"type":"poll"}],"sinks":[{"type":"intake","kind":"idea","source":"inbox","signature":"{{.id}}","text":"{{.body}}"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{"sources":[{"type":"mb"}],"sinks":[{"type":"hook","script":"other"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := run()
	var rows []map[string]string
	if err != nil || json.Unmarshal(out, &rows) != nil || len(rows) != 1 {
		t.Fatalf("%v %s", err, out)
	}
	for key, want := range map[string]string{"name": "ideas", "source_type": "poll", "kind": "idea", "source": "inbox", "path": file} {
		if rows[0][key] != want {
			t.Errorf("%s: got %q want %q", key, rows[0][key], want)
		}
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.Symlink(filepath.Join(home, "gone"), bad); err != nil {
		t.Fatal(err)
	}
	if out, err := run(); err == nil || !strings.Contains(string(out), bad) || !strings.Contains(string(out), "retry bashy source ls") {
		t.Fatalf("unreadable: %v %s", err, out)
	}
}
