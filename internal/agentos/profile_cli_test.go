package agentos

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestNamedProfileManagement(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	check := func(cmd string, ok bool, want string) {
		t.Helper()
		var buf bytes.Buffer
		err := manageProfile(strings.Fields(cmd), &buf)
		if (err == nil) != ok || strings.TrimSpace(buf.String()) != want {
			t.Fatalf("%s: %q %v", cmd, buf.String(), err)
		}
	}
	check("list", true, "[]")
	check("add nav pwd cd ls", true, "")
	check("add nav cat", false, "")
	check("set missing pwd", false, "")
	check("set nav ls ls", false, "")
	check("set nav shell_exec", false, "")
	check("rm ../nav", false, "")
	check("list", true, `["nav"]`)
	check("show nav", true, `["pwd","cd","ls"]`)
	frozen, err := loadNamedProfile("nav")
	if err != nil {
		t.Fatal(err)
	}
	check("add child pwd", true, "")
	check("check-child nav child", true, `["pwd"]`)
	check("check-child child nav", false, "")
	check("check-child nav unknown", false, "")
	check("set nav", true, "")
	check("check-child nav child", false, "")
	check("check-child child nav", true, "[]")
	check("show nav", true, "[]")
	check("rm nav", true, "")
	check("show nav", false, "")
	if strings.Join(frozen, ",") != "pwd,cd,ls" {
		t.Fatal(frozen)
	}
}
func TestNamedProfileShell(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	d := t.TempDir()
	if err := os.Mkdir(d+"/a b", 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var out bytes.Buffer
	input := `["cd","a b"]
["cd","../.."]
["cat","x"]
["pwd","extra"]
["ls",null]
["write_file","x","abc"]
["shell_exec","pwd"]
pwd
["pwd"]
`
	if err := runProfileShell(testSessionGrant(t, root, []string{"ls", "cd", "pwd"}), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	ok := "{\"output\":\"a b\"}\n"
	if out.String() != ok+strings.Repeat("{\"error\":\"error\"}\n", 7)+ok {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := runProfileShell(testSessionGrant(t, root, []string{}), strings.NewReader(`["pwd"]`), &out); err != nil || !strings.Contains(out.String(), `"error"`) {
		t.Fatal(err, out.String())
	}
}

func testSessionGrant(t *testing.T, root *os.Root, names []string) *profileGrant {
	t.Helper()
	name := fmt.Sprintf("grant-%s", strings.Join(names, "-"))
	if names == nil {
		names = []string{}
	}
	writeGrantFixture(t, os.Getenv("BASHY_HOME"), name, names)
	grant, err := bindProfile(name, root, nil, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	return grant
}
