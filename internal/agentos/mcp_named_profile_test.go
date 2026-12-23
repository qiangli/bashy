package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNamedProfileConfig(t *testing.T) {
	h := t.TempDir()
	t.Setenv("BASHY_HOME", h)
	dir := filepath.Join(h, "profiles")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"", "null", "{}", `["ls","ls"]`, `["shell_exec"]`, `["unknown"]`, `["*"]`, `["ls","cd","pwd"]`, `[]`} {
		if err := os.WriteFile(filepath.Join(dir, "nav.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := loadNamedProfile("nav")
		if (err == nil) != (data == `["ls","cd","pwd"]` || data == "[]") {
			t.Fatalf("%q: %v", data, err)
		}
	}
	for _, name := range []string{"", "../nav", "bad/name", "missing", "*"} {
		if _, err := loadNamedProfile(name); err == nil {
			t.Fatal(name)
		}
	}
	for _, args := range [][]string{{"--root", h}, {"--profile", "--root", h}, {"--profile", "nav"}, {"--profile=nav", "--tools", "all"}, {"--profile=nav", "--root", "."}, {"--profile=nav", "--profile=nav", "--root", h}} {
		if err := runNamedProfile("serve", args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestNamedProfileSession(t *testing.T) {
	ctx := t.Context()
	t.Setenv("BASHY_HOME", t.TempDir())
	d := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	session := func(names ...string) *sdk.ClientSession {
		t.Helper()
		st, ct := sdk.NewInMemoryTransports()
		s, err := namedServer(testSessionGrant(t, root, names)).Connect(ctx, st, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		c, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		list, err := c.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, tool := range list.Tools {
			got = append(got, tool.Name)
		}
		slices.Sort(names)
		slices.Sort(got)
		if !slices.Equal(got, names) {
			t.Fatalf("exposed %v want %v", got, names)
		}
		return c
	}
	call := func(c *sdk.ClientSession, name string, in map[string]any, want string) {
		t.Helper()
		r, err := c.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: in})
		if want == "DENIED" {
			if err == nil && !r.IsError {
				t.Fatalf("unexpected permission %s %v", name, in)
			}
			return
		}
		if err != nil || r.IsError || len(r.Content) != 1 || r.Content[0].(*sdk.TextContent).Text != want {
			t.Fatalf("%s %v: %v %#v want %s", name, in, err, r, want)
		}
	}
	empty := map[string]any{}
	path := func(v string) map[string]any { return map[string]any{"path": v} }
	nav := session("ls", "cd", "pwd")
	// Compare both interfaces on a fresh navigation session.
	var requests, replies bytes.Buffer
	enc := json.NewEncoder(&requests)
	steps := [][]string{{"pwd"}, {"ls"}, {"cd", "sub"}, {"pwd"}, {"cd", "../.."}, {"pwd"}, {"cat", "x"}, {"shell_exec"}, {"run_tool"}}
	for _, words := range steps {
		if err := enc.Encode(words); err != nil {
			t.Fatal(err)
		}
	}
	parityRoot, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer parityRoot.Close()
	if err := runProfileShell(testSessionGrant(t, parityRoot, []string{"ls", "cd", "pwd"}), &requests, &replies); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&replies)
	peer := session("ls", "cd", "pwd")
	for _, words := range steps {
		var response map[string]string
		if err := dec.Decode(&response); err != nil {
			t.Fatal(err)
		}
		want, ok := response["output"]
		if !ok {
			if response["error"] == "" {
				t.Fatal(response)
			}
			want = "DENIED"
		}
		in := empty
		if len(words) > 1 {
			in = path(words[1])
		}
		call(peer, words[0], in, want)
	}
	call(nav, "ls", empty, `["sub"]`)
	call(nav, "cd", path("sub"), "sub")
	call(nav, "pwd", empty, "sub")
	call(session("pwd"), "pwd", empty, ".")
	call(nav, "cd", path(".."), ".")
	for _, v := range []string{"..", "/", "../other", "C:/", "dir; echo bad"} {
		call(nav, "cd", path(v), "DENIED")
	}
	if os.Symlink(t.TempDir(), filepath.Join(d, "link")) == nil {
		call(nav, "ls", path("link"), "DENIED")
		call(nav, "cd", path("link"), "DENIED")
	}
	for _, op := range []string{"cat", "shell_open", "shell_exec", "run_tool", "bashy", "write_file"} {
		call(nav, op, empty, "DENIED")
	}
	put := session("write_file")
	data := map[string]any{"path": "sub/report", "text": "ok"}
	call(put, "write_file", data, "created")
	call(put, "write_file", data, "DENIED")
	call(put, "cat", path("sub/report"), "DENIED")
	read := session("cat")
	call(read, "cat", path("sub/report"), "ok")
	call(read, "cat", path("../other"), "DENIED")
	call(read, "write_file", data, "DENIED")
	call(session(), "pwd", empty, "DENIED")
}
