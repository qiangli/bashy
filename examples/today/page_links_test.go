package today

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The page links to the console's own pages only while they are served, and
// never outside the personal mount.
func TestPageLinksFollowServedPages(t *testing.T) {
	browser := ""
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			browser = path
			break
		}
	}
	if browser == "" {
		t.Skip("no Chrome or Chromium on this host")
	}
	page, err := os.ReadFile("cmd/server/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := strings.Replace(string(page), "{{.}}", "", 1)
	const chat = `href="../meet/?dm=steward">Chat`
	const sprints = `href="../sprint/">Sprints`
	const agents = `<a href="../sprint/">2 agents live</a>`
	const running = `<a href="../sprint/">1 sprint running</a>`
	for _, tc := range []struct {
		name, mount, apps string
		want, absent      []string
	}{
		{"both served", "/today/", `{"apps":[{"name":"meet","available":true,"status":"ready"},{"name":"sprint","available":true,"status":"ready"}]}`,
			[]string{chat, sprints, agents, running}, nil},
		{"meet stopped", "/today/", `{"apps":[{"name":"meet","available":true,"status":"stopped"},{"name":"sprint","available":true,"status":"ready"}]}`,
			[]string{sprints, agents}, []string{chat}},
		{"sprint not served", "/today/", `{"apps":[{"name":"meet","available":true,"status":"ready"}]}`,
			[]string{chat, "2 agents live · 1 sprint running"}, []string{sprints, agents, running}},
		{"no console", "/today/", "", []string{`aria-label="Pages" hidden`, "2 agents live · 1 sprint running"}, []string{chat, sprints, agents}},
		{"other mount", "/team/", `{"apps":[{"name":"sprint","available":true,"status":"ready"}]}`,
			[]string{`aria-label="Pages" hidden`, "2 agents live · 1 sprint running"}, []string{sprints, agents}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case tc.mount:
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, html)
				case tc.mount + "data.json":
					fmt.Fprint(w, `{"schema":"dhnt.today/v1","stats":"2 agents live · 1 sprint running · cpu 12%","sections":[],"caught_up":"You are caught up."}`)
				case tc.mount + "view.json":
					fmt.Fprint(w, `{}`)
				case "/api/apps":
					if tc.apps != "" {
						fmt.Fprint(w, tc.apps)
						return
					}
					http.NotFound(w, r)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			cmd := exec.Command(browser, "--headless=new", "--disable-gpu", "--no-first-run", "--use-mock-keychain", "--password-store=basic", "--user-data-dir="+t.TempDir(), "--virtual-time-budget=3000", "--dump-dom", server.URL+tc.mount)
			cmd.WaitDelay = time.Second
			timer := time.AfterFunc(40*time.Second, func() { _ = cmd.Process.Kill() })
			defer timer.Stop()
			out, err := cmd.Output()
			dom := string(out)
			if !strings.Contains(dom, "You are caught up.") {
				t.Fatalf("page did not render (%v):\n%s", err, dom)
			}
			for _, want := range tc.want {
				if !strings.Contains(dom, want) {
					t.Errorf("missing %q", want)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(dom, absent) {
					t.Errorf("unexpected %q", absent)
				}
			}
			if t.Failed() {
				t.Log(dom[strings.Index(dom, "<main"):strings.Index(dom, "<script")])
			}
		})
	}
}
