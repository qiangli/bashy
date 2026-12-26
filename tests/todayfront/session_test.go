//go:build !windows

package todayfront

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/hostauth"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/webconsole"
	"github.com/qiangli/yoke/pkg/websession"
)

// The real pool relaunches os.Executable for chat. Forward only that
// invocation to the freshly built command, preserving the child's env.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "chat" {
		bin, err := exec.LookPath("bashy")
		if err != nil {
			panic(err)
		}
		panic(syscall.Exec(bin, append([]string{bin}, os.Args[1:]...), os.Environ()))
	}
	os.Exit(m.Run())
}

func TestTodaySessionAdapters(t *testing.T) {
	root, cache := front(t)
	home := os.Getenv("HOME")
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	t.Setenv("TMPDIR", filepath.Join(home, "tmp"))
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	project := filepath.Join(home, "src", "demo")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"tmp", "src/demo/.git", "src/demo/docs/sprint", ".bashy/fleet/pool"} {
		check(os.MkdirAll(filepath.Join(home, dir), 0700))
	}
	t.Chdir(project)
	const standin = `#!/bin/sh
if [ "$#" -gt 1 ]; then echo PROBE_OK; exit; fi
echo '>'
echo "$BASHY_ADAPTERS_ROOT" > paths
echo "$BASHY_ADAPTER_CACHE" >> paths
bashy sprint transfer --help > result 2>&1 && touch ready
while read -r line; do echo "$line"; done
`
	check(os.WriteFile(filepath.Join(home, "poolfake"), []byte(standin), 0700))
	cat := fleet.New()
	check(cat.SaveTool(fleet.Tool{Name: "poolfake", Kind: fleet.ToolKindCLI, CLI: fleet.ToolCLI{Launch: fleet.ToolLaunch{Exec: "poolfake {model} {prompt}", SteerExec: "poolfake {model}"}}}))
	check(cat.SaveModel(fleet.Model{Name: "fakemodel", Kind: fleet.ModelKindLocal, Provider: "fake", Band: 4}))
	check(cat.SaveAgent(fleet.Agent{Name: "fixture", Tool: "poolfake", Model: "fakemodel"}))
	check(os.WriteFile(filepath.Join(home, ".bashy/fleet/pool/settings.json"), []byte(`{"bindings":["fixture"],"vendors":{"poolfake":{"min":0,"max":1}}}`), 0600))
	pool, err := resources.OpenAgentPool(t.Context())
	check(err)
	user, err := hostauth.CurrentUser()
	check(err)
	sessions := websession.NewStore(time.Hour, nil)
	tok, err := sessions.Mint(user)
	check(err)
	h, closeServer, err := webconsole.Handler(webconsole.Options{Ctx: t.Context(), Sessions: sessions})
	check(err)
	defer closeServer()
	req := func(method, path, body string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost/api/today/chat/"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "bashy_console", Value: tok})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var projects []struct{ ID, Name string }
	check(json.Unmarshal(req("GET", "projects", "", 200), &projects))
	var id string
	for _, p := range projects {
		if p.Name == "demo" {
			id = p.ID
		}
	}
	if id == "" {
		t.Fatal("missing demo")
	}
	req("POST", "session", `{"project":"`+id+`","name":"fixture","task":"take supervision"}`, 201)
	defer func() { _, err := pool.StopMember(t.Context(), "fixture"); check(err) }()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat("ready"); err == nil {
			break
		}
	}
	paths, err := os.ReadFile("paths")
	check(err)
	if string(paths) != root+"\n"+cache+"\n" {
		t.Fatalf("unexpected adapters %s", paths)
	}
	out, err := os.ReadFile("result")
	check(err)
	if _, err := os.Stat("ready"); err != nil || !strings.Contains(string(out), "--confirm") {
		t.Fatalf("transfer: %.500s", out)
	}
	for _, name := range []string{"sprint", "chat"} {
		yokeVersion(t, filepath.Join(cache, "yoke", name))
	}
}
