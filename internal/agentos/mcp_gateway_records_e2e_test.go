//go:build e2e

package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Exercise the actual verb entry points with a disposable home and store.
func TestGatewayRunToolRecordVerbsE2E(t *testing.T) {
	bin := bashyBinary(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_SELF", bin)
	store := filepath.Join(home, "todos")
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"sprint", []string{"board", "--json"}},
		{"todo", []string{"add", "gateway record", "--no-sprint", "--base-dir", store}},
	} {
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{tc.name, tc.name}), "run_tool", map[string]any{"name": tc.name, "args": tc.args, "dir": home})
		out := mcpVerbDecode(t, res)
		if res.IsError || out.ExitCode != 0 || out.Stdout == "" {
			t.Fatalf("%s: %+v", tc.name, out)
		}
	}
	files, err := os.ReadDir(store)
	if err != nil || len(files) == 0 {
		t.Fatalf("todo store: %v %v", files, err)
	}

	// The local server still grants rm through its own effect policy.
	f := filepath.Join(home, "remove")
	if err := os.WriteFile(f, nil, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, bin, "mcp", "serve", "--allow", "destroy")
	cmd.Dir = home
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcpsdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res := mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": "rm", "args": []string{f}})
	if out := mcpVerbDecode(t, res); res.IsError || out.ExitCode != 0 {
		t.Fatalf("stdio rm: %+v", res)
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatalf("stdio rm: %v", err)
	}
}
