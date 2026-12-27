package today

import (
	"fmt"
	"html/template"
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

// Inside the console the title and the readings are in its top bars: the feed
// page repeats neither. A heading the owner chose stays, and so does the page
// opened on its own.
func TestFramedPageRepeatsNothing(t *testing.T) {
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
	for _, tc := range []struct{ name, frame, view, want string }{
		{"console", "srcdoc", `{}`, "title:false stats:false item:true empty:0 font:15px"},
		{"own heading", "srcdoc", `{"heading":"Garden"}`, "title:true stats:false item:true empty:0 font:15px"},
		{"another page's frame", "src", `{}`, "title:true stats:true item:true empty:0 font:15px"},
		{"alone", "", `{}`, "title:true stats:true item:true empty:0 font:15px"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := `<script>addEventListener('load',()=>setTimeout(()=>{const f=document.querySelector('iframe'),d=f?f.contentDocument:document;const seen=s=>!!d.querySelector(s)?.offsetHeight;
document.body.append('REPORT title:'+seen('h1')+' stats:'+seen('#stats')+' item:'+seen('li')+' empty:'+[...d.querySelectorAll('code')].filter(c=>!c.textContent).length+' font:'+(d.defaultView.getComputedStyle(d.body).fontSize)+'.')},800))</script>`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				switch r.URL.Path {
				case "/":
					source := `src="/today/"`
					if tc.frame == "srcdoc" {
						source = `srcdoc="` + template.HTMLEscapeString(html) + `"`
					}
					fmt.Fprint(w, `<!doctype html><base href="/today/"><iframe `+source+` width=600 height=600></iframe>`+probe)
				case "/today/":
					fmt.Fprint(w, html)
					if tc.frame == "" {
						fmt.Fprint(w, probe)
					}
				case "/today/data.json":
					fmt.Fprint(w, `{"schema":"dhnt.today/v1","stats":"2 agents live","sections":[{"id":"work","title":"Work","items":[{"id":"a","title":"Inbox"},{"id":"b","title":"Todos","next":"bashy todo"}]}],"caught_up":""}`)
				case "/today/view.json":
					fmt.Fprint(w, tc.view)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			address := server.URL + "/"
			if tc.frame == "" {
				address += "today/"
			}
			cmd := exec.Command(browser, "--headless=new", "--disable-gpu", "--no-first-run", "--use-mock-keychain", "--password-store=basic", "--user-data-dir="+t.TempDir(), "--virtual-time-budget=4000", "--dump-dom", address)
			cmd.WaitDelay = time.Second
			timer := time.AfterFunc(40*time.Second, func() { _ = cmd.Process.Kill() })
			defer timer.Stop()
			out, err := cmd.Output()
			_, got, _ := strings.Cut(string(out), "'REPORT title:'")
			_, got, _ = strings.Cut(got, "REPORT ")
			got, _, _ = strings.Cut(got, ".")
			if got != tc.want {
				t.Fatalf("%q, want %q (%v)", got, tc.want, err)
			}
		})
	}
}
