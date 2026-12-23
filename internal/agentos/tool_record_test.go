// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/binmgr"
	corefleet "github.com/qiangli/yoke/pkg/core/fleet"
	"github.com/qiangli/yoke/pkg/fleet"
)

// vendorRecordHome installs a fake managed vendor CLI and two records that
// carry tool: into scratch stores, set in this process and so inherited by
// every child. A same-named decoy sits on PATH.
func vendorRecordHome(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake vendor is a POSIX shell script")
	}
	ringDir(t)
	root := t.TempDir()
	for _, k := range []string{"FLEET_DIR", "TOOLS_DIR", "MODELS_DIR", "AGENTS_DIR", "SKILLS_DIR", "HOME", "BIN_CACHE"} {
		t.Setenv("BASHY_"+k, filepath.Join(root, strings.ToLower(k)))
	}
	t.Setenv("BASHY_HINTS", "off")
	tool := fleet.Tool{Name: "fakevendor", Kind: fleet.ToolKindCLI}
	tool.CLI.Binary = "fakevendor"
	tool.CLI.Launch.Exec = "fakevendor -p {prompt}"
	tool.CLI.Managed = &fleet.ToolManaged{Version: "1.0.0", License: "MIT",
		Assets: map[string]corefleet.ToolManagedAsset{runtime.GOOS + "/" + runtime.GOARCH: {
			URL: "https://vendor.invalid/{version}/fakevendor", SHA256: strings.Repeat("a", 64)}}}
	if err := registeredCatalog().SaveTool(tool); err != nil {
		t.Fatal(err)
	}
	bt, err := fleet.BinmgrTool(tool)
	if err != nil {
		t.Fatal(err)
	}
	managed, err := binmgr.InstallPath(bt)
	if err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(root, "decoy", "fakevendor")
	for path, body := range map[string]string{
		managed: "#!/bin/sh\necho \"MANAGED [$2]\"\n",
		decoy:   "#!/bin/sh\necho DECOY\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Dir(decoy)+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, rec := range []fleet.Command{
		{Name: "fake-ask", Provides: []string{"fakeask"}, Effects: []string{"read", "net"}},
		{Name: "fake-send", Provides: []string{"fakesend"}, Effects: []string{"net", "send", "spend"}},
	} {
		rec.Tool, rec.Route, rec.Synopsis = "fakevendor", "vendor", "A fake vendor feature"
		rec.Exec = []string{"fakevendor", "-p", "{args}"}
		writeRecord(t, rec)
	}
}

func toolRecordBashy(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("BASHY_E2E_BIN"); p != "" {
		return p
	}
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	bin := filepath.Join(t.TempDir(), "bashy")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", bin, "./cmd/bashy")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/bashy: %v\n%s", err, out)
	}
	return bin
}

// No door skips the confirmation, and each reaches the managed binary.
func TestToolRecordDoors(t *testing.T) {
	bin := toolRecordBashy(t)
	vendorRecordHome(t)
	t.Setenv("BASHY_SVC_BASHY_BIN", bin)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	run := func(env []string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	door, err := filepath.Abs("../../examples/service-door/service-door.bsh")
	if err != nil {
		t.Fatal(err)
	}
	const hello = "MANAGED [hello there]"
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		want string // what the output holds
		runs bool   // whether the vendor may run
	}{
		{"shell", nil, []string{"-c", "fake-ask hello there"}, hello, true},
		{"front door", nil, []string{"fake-ask", "hello", "there"}, hello, true},
		{"service door", nil, []string{"--bashsharp", door, "fakeask", "hello", "there"}, hello, true},
		{"shell send", nil, []string{"-c", "fake-send hello there"}, "--yes", false},
		{"front door send", nil, []string{"fake-send", "hello", "there"}, "--yes", false},
		{"yes in the text", nil, []string{"fake-send", "hello", "--yes"}, "--yes", false},
		{"yes in the environment", []string{"BASHY_SVC_YES=1"}, []string{"fake-send", "hello", "there"}, "--yes", false},
		{"service door send", nil, []string{"--bashsharp", door, "fakesend", "hello", "there"}, "--yes", false},
		{"providers send", nil, []string{"providers", "select", "fakesend", "--json"}, "--yes", false},
		{"shell send confirmed", nil, []string{"-c", "fake-send --yes hello there"}, hello, true},
		{"front door send confirmed", nil, []string{"fake-send", "--yes", "hello", "there"}, hello, true},
		{"service door send confirmed", nil, []string{"--bashsharp", door, "fakesend", "--yes", "hello", "there"}, hello, true},
		{"help", nil, []string{"fake-send", "--help"}, "A fake vendor feature", false},
		{"gateway cap", []string{EnvGatewayCap + "=read,net"}, []string{"fake-ask", "hello", "there"}, hello, true},
		{"gateway cap send", []string{EnvGatewayCap + "=read,net"}, []string{"fake-send", "--yes", "hello"}, "send", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := run(tc.env, tc.args...)
			if strings.Contains(out, "DECOY") || strings.Contains(out, "MANAGED") != tc.runs {
				t.Fatalf("vendor ran = %v, want %v (%v):\n%s", !tc.runs, tc.runs, err, out)
			}
			if !strings.Contains(out, tc.want) {
				t.Fatalf("output lacks %q (%v):\n%s", tc.want, err, out)
			}
			if tc.runs && err != nil || !tc.runs && err == nil && tc.name != "help" {
				t.Fatalf("exit = %v, vendor may run = %v:\n%s", err, tc.runs, out)
			}
		})
	}

	t.Run("mcp serve", func(t *testing.T) {
		cmd := exec.CommandContext(ctx, bin, "mcp", "serve", "--transport", "stdio", "--tools", "fake-ask,fake-send", "--allow", "spend")
		client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "fixture", Version: "1"}, nil)
		session, err := client.Connect(ctx, &mcpsdk.CommandTransport{Command: cmd}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		call := func(name string, args ...string) string {
			res, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: map[string]any{"args": args}})
			if err != nil {
				t.Fatal(err)
			}
			out := mcpVerbDecode(t, res)
			return out.Stdout + out.Stderr
		}
		if out := call("fake-ask", "hello there"); !strings.Contains(out, hello) {
			t.Fatalf("fake-ask over MCP:\n%s", out)
		}
		if out := call("fake-send", "hello there"); strings.Contains(out, "MANAGED") || !strings.Contains(out, "--yes") {
			t.Fatalf("a send ran over MCP without --yes:\n%s", out)
		}
		if out := call("fake-send", "--yes", "hello there"); !strings.Contains(out, hello) {
			t.Fatalf("a confirmed send over MCP:\n%s", out)
		}
	})
}

// The runner a record's argv names carries the record's own effects under a
// gateway cap; any other `tool` call keeps the verb's.
func TestToolRecordRunnerEffects(t *testing.T) {
	vendorRecordHome(t)
	rec, ok := registeredLookup("fake-ask")
	if !ok {
		t.Fatal("no record")
	}
	argv, err := registeredRuntime().Argv(context.Background(), rec, []string{"--json", "hello", "rm"})
	if err != nil {
		t.Fatal(err)
	}
	argv[0] = "bashy"
	if got := GatewayCommandEffects(argv); !slices.Equal(got, []string{"net", "read"}) {
		t.Fatalf("effects of %q = %q", argv, got)
	}
	verb := GatewayCommandEffects([]string{"bashy", "tool", "cmd", "run", "claude:pdf", "x"})
	stale := slices.Clone(argv)
	stale[slices.Index(stale, "--record-digest")+1] = "0000"
	for _, other := range [][]string{stale, {"bashy", "tool", "cmd", "run", "fake-ask", "--", "x"}} {
		if got := GatewayCommandEffects(other); !slices.Equal(got, verb) {
			t.Errorf("effects of %q = %q, want the tool verb's %q", other, got, verb)
		}
	}
}

// commands add knows bashy's reserved names; so does the check at run time.
func TestToolRecordRunChecksReservedNames(t *testing.T) {
	vendorRecordHome(t)
	dir := registeredCatalog().CommandDirs()[0]
	raw, err := os.ReadFile(filepath.Join(dir, "fake-ask.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ls.yaml"), []byte(strings.ReplaceAll(string(raw), "fake-ask", "ls")), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(toolRecordBashy(t), "tool", "cmd", "run", "ls", "--", "x").CombinedOutput()
	if err == nil || strings.Contains(string(out), "MANAGED") {
		t.Fatalf("a record holding a reserved name ran: %v\n%s", err, out)
	}
}
