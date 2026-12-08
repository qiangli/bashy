package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
)

func TestProvidersCLIAndMCPDiscovery(t *testing.T) {
	ringDir(t)
	// claude:plan is a vendor route, offered only when the vendor CLI is on
	// PATH. A build host has none, so stand one in; selection never runs it.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, name := range []string{"plan", "image"} {
		writeRecord(t, fleet.Command{Name: name, Script: "true", Effects: []string{"read"}})
	}
	request := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(request, []byte(`{"prompt":"draw a circle"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	if code := runProviders([]string{"select", "plan", "--provider", "claude:plan", "--json", request}, &out, &errout); code != 0 {
		t.Fatalf("select: %d %s", code, errout.String())
	}
	var selected struct {
		Name  string `json:"name"`
		Route string `json:"route"`
	}
	if err := json.Unmarshal(out.Bytes(), &selected); err != nil || selected.Name != "claude:plan" || selected.Route != "vendor" {
		t.Fatalf("selected = %+v, %v", selected, err)
	}
	names := map[string]bool{}
	commands, err := mcpRegisteredCommands()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range commands {
		names[c.Name] = true
	}
	for _, name := range []string{"plan", "image"} {
		if !names[name] {
			t.Fatalf("MCP missing %s", name)
		}
	}
	definitions, err := mcpToolDefinitions(yokemcp.Options{Registered: func() []yokemcp.RegisteredCommand { return commands }})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plan", "image"} {
		found := false
		for _, d := range definitions {
			if d.Name == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("MCP definitions missing %s: %d tools", name, len(definitions))
		}
	}
}

func TestProvidersListStableRoleOrder(t *testing.T) {
	ringDir(t)
	for _, name := range []string{"zeta", "alpha"} {
		writeRecord(t, fleet.Command{Name: name, Script: "true", Provides: []string{name}, Effects: []string{"read"}})
	}
	var first, second, errout bytes.Buffer
	if code := runProviders([]string{"--json"}, &first, &errout); code != 0 {
		t.Fatalf("first list: %d %s", code, errout.String())
	}
	if code := runProviders([]string{"--json"}, &second, &errout); code != 0 {
		t.Fatalf("second list: %d %s", code, errout.String())
	}
	if first.String() != second.String() || strings.Index(first.String(), `"role":"alpha"`) > strings.Index(first.String(), `"role":"zeta"`) {
		t.Fatalf("unstable role order: %s / %s", first.String(), second.String())
	}
}

func TestProvidersReportsCatalogError(t *testing.T) {
	ringDir(t)
	root := t.TempDir()
	t.Setenv("BASHY_FLEET_DIR", root)
	toolsDir := filepath.Join(root, "tools")
	if err := os.MkdirAll(toolsDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(toolsDir, "broken.yaml"), []byte("name: [not valid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	// Reported, not fatal: one broken record never takes every role down.
	if code := runProviders([]string{"plan"}, &out, &errout); code != 0 || !strings.Contains(errout.String(), "broken") || !strings.Contains(out.String(), "claude:plan") {
		t.Fatalf("catalog error: code=%d stdout=%s stderr=%s", code, out.String(), errout.String())
	}
}
