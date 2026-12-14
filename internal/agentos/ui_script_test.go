package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/mcpcard"
)

func TestUIScriptSourcesAndSurfaces(t *testing.T) {
	const script = "sprint board --json; shape status --all --json; resource system --json"
	file := filepath.Join(t.TempDir(), "view")
	if err := os.WriteFile(file, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args []string) (string, error) {
		if len(args) != 2 || args[0] != "-c" || !strings.HasSuffix(args[1], script) {
			t.Fatalf("runner arguments = %q", args)
		}
		return "{\"stories\":1}\n<plain>\n[1,2]", nil
	}
	input, err := parseUI([]string{"-"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := runUIScript(input.tool, *input.script, strings.NewReader(script), run)
	if err != nil || len(view.Blocks) != 3 {
		t.Fatalf("script view %#v, %v", view, err)
	}
	for i, title := range []string{"sprint board", "shape status", "resource system"} {
		if b := view.Blocks[i]; b.Type != mcpcard.BlockSection || b.Title != title {
			t.Fatalf("section %d = %#v", i, b)
		}
	}
	for _, args := range [][]string{{"--surface=web", "-c", script}, {file, "--json"}, {"-c", script}} {
		req, err := parseUI(args)
		if err != nil {
			t.Fatal(err)
		}
		got, err := renderUI(req, nil, run)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case req.json:
			var wire mcpcard.View
			if err := json.Unmarshal([]byte(got), &wire); err != nil || wire.Text() != view.Text() {
				t.Fatalf("json = %q, %v", got, err)
			}
		case req.surface == "web":
			if got != view.HTML() || strings.Contains(got, "<plain>") {
				t.Fatalf("web = %s", got)
			}
		case got != view.Text():
			t.Fatalf("terminal = %s", got)
		}
	}
}

func TestUIScriptFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	run := func([]string) (string, error) {
		return "prior data", errors.New("step false failed. Run bashy false --help")
	}
	code := dispatchUIRender(context.Background(), []string{"-c", "false"}, nil, run, &stdout, &stderr)
	if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "false --help") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}
