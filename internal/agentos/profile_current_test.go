package agentos

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func writeGrantFixture(t *testing.T, home, name string, tools []string) string {
	t.Helper()
	dir := filepath.Join(home, "profiles")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir profiles: %v", err)
	}
	data, err := json.Marshal(tools)
	if err != nil {
		t.Fatalf("marshal profile %q: %v", name, err)
	}
	path := filepath.Join(dir, name+".json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write profile %q: %v", name, err)
	}
	return path
}

func TestProfileGrantCheckCurrent(t *testing.T) {
	t.Run("nil grant", func(t *testing.T) {
		var g *profileGrant
		if err := g.checkCurrent(); err == nil {
			t.Fatal("expected error for nil grant, got nil")
		}
	})

	t.Run("unchanged chain", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "root", []string{"pwd", "ls", "cat"})
		writeGrantFixture(t, home, "child", []string{"pwd", "ls"})

		root := &profileGrant{name: "root", tools: []string{"pwd", "ls", "cat"}}
		child := &profileGrant{name: "child", tools: []string{"pwd", "ls"}, parent: root}

		if err := child.checkCurrent(); err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
	})

	t.Run("empty profile", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "parent", []string{"ls"})
		writeGrantFixture(t, home, "empty", []string{})

		parent := &profileGrant{name: "parent", tools: []string{"ls"}}
		child := &profileGrant{name: "empty", tools: []string{}, parent: parent}

		if err := child.checkCurrent(); err != nil {
			t.Fatalf("expected nil error for empty child profile, got %v", err)
		}
	})

	t.Run("deleted ancestor", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		ancestorPath := writeGrantFixture(t, home, "ancestor", []string{"pwd", "ls"})
		writeGrantFixture(t, home, "child", []string{"pwd"})

		ancestor := &profileGrant{name: "ancestor", tools: []string{"pwd", "ls"}}
		child := &profileGrant{name: "child", tools: []string{"pwd"}, parent: ancestor}

		if err := os.Remove(ancestorPath); err != nil {
			t.Fatalf("remove ancestor profile: %v", err)
		}
		if err := child.checkCurrent(); err == nil {
			t.Fatal("expected error for deleted ancestor, got nil")
		}
	})

	t.Run("changed ancestor", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "ancestor", []string{"pwd", "ls"})
		writeGrantFixture(t, home, "child", []string{"pwd"})

		ancestor := &profileGrant{name: "ancestor", tools: []string{"pwd", "ls"}}
		child := &profileGrant{name: "child", tools: []string{"pwd"}, parent: ancestor}

		writeGrantFixture(t, home, "ancestor", []string{"ls", "pwd"})
		if err := child.checkCurrent(); err == nil {
			t.Fatal("expected error for reordered/changed ancestor, got nil")
		}
	})

	t.Run("child expansion", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "parent", []string{"ls"})
		writeGrantFixture(t, home, "child", []string{"ls", "write_file"})

		parent := &profileGrant{name: "parent", tools: []string{"ls"}}
		child := &profileGrant{name: "child", tools: []string{"ls", "write_file"}, parent: parent}

		if err := child.checkCurrent(); err == nil {
			t.Fatal("expected error for child expansion, got nil")
		}
	})

	t.Run("self cycle", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "loop", []string{"ls"})

		g := &profileGrant{name: "loop", tools: []string{"ls"}}
		g.parent = g

		if err := g.checkCurrent(); err == nil {
			t.Fatal("expected error for self cycle, got nil")
		}
	})

	t.Run("multi-node cycle", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		writeGrantFixture(t, home, "a", []string{"ls"})
		writeGrantFixture(t, home, "b", []string{"ls"})

		a := &profileGrant{name: "a", tools: []string{"ls"}}
		b := &profileGrant{name: "b", tools: []string{"ls"}, parent: a}
		a.parent = b

		if err := b.checkCurrent(); err == nil {
			t.Fatal("expected error for multi-node cycle, got nil")
		}
	})
}

func TestLiveSessionAncestorRevocationLatch(t *testing.T) {
	t.Run("mcp child session stays denied after ancestor revoked and restored", func(t *testing.T) {
		ctx := t.Context()
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)
		ws := t.TempDir()
		if err := os.Mkdir(filepath.Join(ws, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(ws)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = root.Close() })

		ancestorPath := writeGrantFixture(t, home, "navigation", []string{"ls", "cd", "pwd"})
		writeGrantFixture(t, home, "locate", []string{"pwd"})

		parent, err := bindProfile("navigation", root, nil, "mcp")
		if err != nil {
			t.Fatalf("bind parent: %v", err)
		}
		child, err := bindProfile("locate", root, parent, "mcp")
		if err != nil {
			t.Fatalf("bind child: %v", err)
		}

		st, ct := sdk.NewInMemoryTransports()
		srv, err := namedServer(child).Connect(ctx, st, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = srv.Close() })
		cli, err := sdk.NewClient(&sdk.Implementation{Name: "latch-test", Version: "1"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cli.Close() })

		res, err := cli.CallTool(ctx, &sdk.CallToolParams{Name: "pwd", Arguments: map[string]any{}})
		if err != nil || res.IsError || len(res.Content) != 1 || res.Content[0].(*sdk.TextContent).Text != "." {
			t.Fatalf("before revocation pwd failed: err=%v res=%#v", err, res)
		}

		// Revoke ancestor during live child session.
		if err := os.Remove(ancestorPath); err != nil {
			t.Fatal(err)
		}

		res, err = cli.CallTool(ctx, &sdk.CallToolParams{Name: "pwd", Arguments: map[string]any{}})
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("expected denial during ancestor revocation, got %#v", res)
		}

		// Restore ancestor profile to exact original command list.
		writeGrantFixture(t, home, "navigation", []string{"ls", "cd", "pwd"})

		// Same live child session must remain permanently denied.
		res, err = cli.CallTool(ctx, &sdk.CallToolParams{Name: "pwd", Arguments: map[string]any{}})
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("expected latched denial after ancestor restore, got %#v", res)
		}
		// Latched grants must also refusecheckCurrent and new child delegation.
		if err := child.checkCurrent(); err == nil {
			t.Fatal("expected child grant to remain latched after ancestor restore")
		}
		if err := parent.checkCurrent(); err == nil {
			t.Fatal("expected parent grant to remain latched after ancestor restore")
		}
		if g, err := bindProfile("locate", root, parent, "mcp"); err == nil {
			t.Fatalf("expected latched parent grant to refuse new child bind, got %+v", g)
		}
	})

	t.Run("shell child session stays denied after ancestor changed and restored", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)
		ws := t.TempDir()
		root, err := os.OpenRoot(ws)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = root.Close() })

		writeGrantFixture(t, home, "navigation", []string{"ls", "cd", "pwd"})
		writeGrantFixture(t, home, "locate", []string{"pwd"})

		parent, err := bindProfile("navigation", root, nil, "shell")
		if err != nil {
			t.Fatalf("bind parent: %v", err)
		}
		child, err := bindProfile("locate", root, parent, "shell")
		if err != nil {
			t.Fatalf("bind child: %v", err)
		}

		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		done := make(chan error, 1)
		go func() {
			defer outW.Close()
			done <- runProfileShell(child, inR, outW)
		}()
		t.Cleanup(func() {
			_ = inW.Close()
			_ = outR.Close()
			<-done
		})

		reader := bufio.NewReader(outR)
		send := func(line string) string {
			t.Helper()
			if _, err := io.WriteString(inW, line+"\n"); err != nil {
				t.Fatalf("write shell request: %v", err)
			}
			reply, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read shell reply: %v", err)
			}
			return strings.TrimSpace(reply)
		}

		if got := send(`["pwd"]`); got != `{"output":"."}` {
			t.Fatalf("before revocation got %s, want {\"output\":\".\"}", got)
		}

		// Revoke ancestor by emptying its command list during live session.
		writeGrantFixture(t, home, "navigation", []string{})
		if got := send(`["pwd"]`); got != `{"error":"error"}` {
			t.Fatalf("after ancestor empty got %s, want {\"error\":\"error\"}", got)
		}

		// Restore ancestor profile to exact original list; live session must stay denied.
		writeGrantFixture(t, home, "navigation", []string{"ls", "cd", "pwd"})
		if got := send(`["pwd"]`); got != `{"error":"error"}` {
			t.Fatalf("after ancestor restore got %s, want latched {\"error\":\"error\"}", got)
		}
	})
}
