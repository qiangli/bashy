package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/mcpcard"
	"github.com/qiangli/yoke/pkg/fleet"
)

func TestUILookupOrder(t *testing.T) {
	dir := ringDir(t)
	const toolName = "view-fixture"
	const html = "<main>Tool's own page</main>"
	writeRecord(t, fleet.Command{Name: toolName, Script: "true", Effects: []string{"pure"}, UI: "card.html"})
	if err := os.WriteFile(filepath.Join(dir, "card.html"), []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, surface := range []string{"web", "mobile", "desktop"} {
		req := uiRequest{tool: toolName, surface: surface}
		got, err := renderUI(req, registeredLookup, func([]string) (string, error) {
			t.Fatalf("%s should use the command's UI without invoking it", surface)
			return "", nil
		})
		if err != nil || got != html {
			t.Fatalf("%s: got %q, %v", surface, got, err)
		}
	}

	for _, args := range [][]string{{toolName, "list"}, {toolName, "list", "--surface=web", "--json", "--json"}} {
		req, err := parseUI(args)
		if err != nil {
			t.Fatal(err)
		}
		got, err := renderUI(req, registeredLookup, func(argv []string) (string, error) {
			if want := []string{toolName, "list", "--json"}; !slices.Equal(argv, want) {
				t.Fatalf("tool argv = %q, want %q", argv, want)
			}
			return `{"ready":true}`, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		const wantText = "view-fixture list\nready: true\n"
		if req.json {
			var view mcpcard.View
			if err := json.Unmarshal([]byte(got), &view); err != nil || view.Schema != mcpcard.ViewSchema || view.Text() != wantText {
				t.Fatalf("view document = %s, %v", got, err)
			}
		} else if got != wantText {
			t.Fatalf("terminal output = %q, want %q", got, wantText)
		}
	}
}

func TestUITodayUsesOwnOutput(t *testing.T) {
	for _, surface := range []string{"terminal", "web", "mobile", "desktop"} {
		got, err := renderUI(uiRequest{tool: "today", surface: surface}, nil, func(argv []string) (string, error) {
			want := []string{"today"}
			if surface != "terminal" {
				want = append(want, "--html")
			}
			if !slices.Equal(argv, want) {
				t.Fatalf("%s: argv = %v, want %v", surface, argv, want)
			}
			return "Today's output\n", nil
		})
		if err != nil || got != "Today's output\n" {
			t.Fatalf("%s: output = %q, %v", surface, got, err)
		}
	}
}

func TestUIErrorsAndLiteralArgs(t *testing.T) {
	req, err := parseUI([]string{"example", "list", "--", "--surface=web", "--json"})
	if err != nil || req.json || req.surface != "terminal" {
		t.Fatalf("parseUI = %#v, %v", req, err)
	}
	for _, result := range []struct {
		raw, cause string
		err        error
	}{
		{raw: "plain text", cause: "invalid JSON"},
		{err: errors.New("unknown flag --json"), cause: "unknown flag --json"},
	} {
		_, err := renderUI(req, nil, func(argv []string) (string, error) {
			want := []string{"example", "list", "--json", "--", "--surface=web", "--json"}
			if !slices.Equal(argv, want) {
				t.Fatalf("argv = %v, want %v", argv, want)
			}
			return result.raw, result.err
		})
		if err == nil || !strings.Contains(err.Error(), result.cause) || !strings.Contains(err.Error(), "bashy "+shellQuote(req.tool)+" --help") {
			t.Fatalf("error = %v", err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := dispatchUI(context.Background(), []string{"example", "--surface=print"}, &stdout, &stderr); code != 2 ||
		!strings.Contains(stderr.String(), "unknown surface") || !strings.Contains(stderr.String(), "bashy ui --help") {
		t.Fatalf("dispatchUI exit %d, stderr %q", code, &stderr)
	}
}

func TestUIDesktopFileFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	const page = "<main>Page</main>"
	for _, path := range []string{filepath.Join(dir, "chosen.html"), ""} {
		var stdout bytes.Buffer
		req := uiRequest{tool: "example", surface: "desktop", output: path}
		if err := writeUI(context.Background(), req, page, &stdout); err != nil {
			t.Fatal(err)
		}
		got := strings.TrimSpace(stdout.String())
		if path != "" && got != path {
			t.Fatalf("printed path = %q, want %q", got, path)
		}
		raw, err := os.ReadFile(got)
		if err != nil || string(raw) != page {
			t.Fatalf("saved page = %q, %v", raw, err)
		}
	}
}

func TestUIUsesGenericMCPDispatch(t *testing.T) {
	if !gatewayVerb("ui") || !slices.Contains(gatewayVerbNames(), "ui") {
		t.Fatal("ui is missing from the generic command surface")
	}
	for _, command := range mcpVerbCommands() {
		if command.Name == "ui" && command.Run != nil {
			return
		}
	}
	t.Fatal("ui is missing from the generic MCP verb adapters")
}

func TestUIGauge(t *testing.T) {
	ringDir(t)
	req, err := parseUI([]string{"steward", "gauges"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := renderUI(req, nil, func(argv []string) (string, error) {
		if !slices.Equal(argv, []string{"steward", "gauges", "--json"}) {
			t.Fatalf("tool argv = %q", argv)
		}
		return `{"schema":"bashy-gauges-v1","gauges":[{"id":"cpu","cue":"revs","label":"CPU","value":42.5,"unit":"%","level":"ok","text":"Normal","detail":"resources","command":"bashy resources system"}]}`, nil
	})
	if err != nil || got != "steward gauges\nCPU: 42.5% [ok] Normal · bashy resources system\n" {
		t.Fatalf("terminal output = %q, err = %v", got, err)
	}
}
