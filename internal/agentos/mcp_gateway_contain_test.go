//go:build darwin && e2e

package agentos

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	yokemcp "github.com/qiangli/yoke/mcp"
)

func TestGatewayContainedToolchain(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	t.Setenv("BASHY_SELF", bashyBinary(t))
	root := t.TempDir()
	work := filepath.Join(root, "work")
	for _, d := range []string{work, filepath.Join(os.Getenv("BASHY_HOME"), "defaults")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cache := filepath.Join(root, "pip-cache")
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIP_CACHE_DIR", cache)
	policy := filepath.Join(os.Getenv("BASHY_HOME"), "defaults", "gateway-groups.yaml")
	write(policy, fmt.Sprintf("workspaces: [%q]\n", work))
	call := func(name, dir string, args ...string) map[string]any {
		return map[string]any{"name": name, "dir": dir, "args": args, "env": map[string]string{"PATH": work}}
	}
	cs := connect(mcpGatewayTransport{"default", "default"})
	res := mcpSessionCall(t, ctx, cs, "run_tool", call("go", work, "test", "./..."))
	if g := mcpGatedDecode(t, res); !slices.Contains(g.Effects, "exec") {
		t.Fatalf("expected exec approval: %+v", g)
	}
	write(policy, fmt.Sprintf("workspaces: [%q]\nnames:\n  allow: [go, python]\n", work))
	write(filepath.Join(work, "go.mod"), "module example.test/local\n\ngo 1.24\nrequire gopkg.in/yaml.v3 v3.0.1\n")
	write(filepath.Join(work, "sample.go"), "package sample\nimport _ \"gopkg.in/yaml.v3\"\n")
	write(filepath.Join(work, "go.sum"), "gopkg.in/yaml.v3 v3.0.1 h1:fxVm/GzAzEWqLHuvctI91KS9hhNmmWOoWu0XTYJS7CA=\ngopkg.in/yaml.v3 v3.0.1/go.mod h1:K4uyk7z7BCEPqu6E+C64Yfv1cQ7kz7rIZviUmN+EgEM=\n")
	run := func(id, name, dir string, args ...string) yokemcp.RunToolOutput {
		t.Helper()
		return mcpVerbDecode(t, mcpSessionCall(t, ctx, connect(mcpGatewayTransport{id, id}), "run_tool", call(name, dir, args...)))
	}
	out := run("cached", "go", work, "test", "./...")
	if out.ExitCode != 0 || !strings.Contains(out.Stdout, "example.test/local") {
		t.Fatalf("go test: %+v", out)
	}
	outside := filepath.Join(root, "outside")
	write(outside, "survives")
	out = run("remove", "python", work, "-c", "import os,sys; os.remove(sys.argv[1])", outside)
	if out.ExitCode == 0 || !strings.Contains(out.Stderr, "PermissionError") {
		t.Fatalf("python: %+v", out)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "survives" {
		t.Fatal("outside file lost")
	}
	cached := filepath.Join(cache, "package")
	write(cached, "cached")
	out = run("cache", "python", work, "-c", "import os; p=os.path.join(os.environ['PIP_CACHE_DIR'],'package'); assert open(p).read()=='cached'; os.unlink(p)")
	if out.ExitCode == 0 || !strings.Contains(out.Stderr, "PermissionError") {
		t.Fatalf("read-only cache: %+v", out)
	}
	link := filepath.Join(work, "escape")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	out = run("escape", "go", link, "version")
	if out.ExitCode != 126 || !strings.Contains(out.Stderr, "workspaces") {
		t.Fatalf("workspace symlink: %+v", out)
	}
	home, _ := os.UserHomeDir()
	out = run("home", "go", home, "version")
	if out.ExitCode != 126 || !strings.Contains(out.Stderr, "home") {
		t.Fatalf("home: %+v", out)
	}
	write(filepath.Join(work, "go.mod"), "module example.test/local\n\ngo 1.24\n\nrequire example.invalid/uncached v1.0.0\n")
	write(filepath.Join(work, "sample.go"), "package sample\nimport _ \"example.invalid/uncached\"\n")
	res = mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"network", "network"}), "run_tool", call("go", work, "test", "-mod=mod", "./..."))
	if g := mcpGatedDecode(t, res); !slices.Contains(g.Effects, "net") {
		t.Fatalf("network: %+v", res)
	}
}

// Only the toolchain list is external; any other host program stays refused
// (owner decision (a): no PATH for gateway calls).
func TestGatewayExternalIsToolchainsOnly(t *testing.T) {
	p := &gatewayPlan{}
	for _, name := range []string{"ssh", "security", "osascript", "curl", "open", "sudo"} {
		if p.external(name) {
			t.Fatalf("%s must not be an external gateway tool", name)
		}
	}
	if !p.external("go") || !p.external("python3") {
		t.Fatal("toolchains must stay external")
	}
}
