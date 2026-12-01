package agentos

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/qiangli/yoke/pkg/browser/live"
)

// TestGatewayConnectV8 drives a fake vendor page using the shipped live
// extension. The fake consent callback fails the leg if an automated click
// reaches it.
func TestGatewayConnectV8(t *testing.T) {
	chrome := os.Getenv("BASHY_BROWSER_EXT_CHROME")
	if chrome == "" {
		t.Skip("set BASHY_BROWSER_EXT_CHROME to Chrome for Testing on the gate host")
	}
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var consent, filled atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/settings", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Fixture</title>
<button id="add" onkeydown="if (event.key === 'Enter') document.getElementById('form-entry').hidden=false">Add</button>
<button id="form-entry" hidden onclick="document.getElementById('form').showModal()">Custom connector</button>
<dialog id="form">
<label for="endpoint">Server URL</label><input type="url" id="endpoint">
<button id="next" onclick="if (document.getElementById('endpoint').value === 'https://ai.dhnt.io/mcp') {
  fetch('/filled'); document.getElementById('form').close(); document.getElementById('consent').hidden=false;
}">Next</button></dialog>
<button id="consent" hidden onclick="fetch('/approved')">Approve</button>`)
	})
	mux.HandleFunc("/filled", func(http.ResponseWriter, *http.Request) { filled.Add(1) })
	mux.HandleFunc("/approved", func(http.ResponseWriter, *http.Request) { consent.Add(1) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	dir := filepath.Join(t.TempDir(), "extension")
	if _, err := live.ExtractExtension(dir); err != nil {
		t.Fatal(err)
	}
	bg := filepath.Join(dir, "background.js")
	code, err := os.ReadFile(bg)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := fmt.Sprintf("\n;connectedPort = %d; wantConnected = true; openWS();\n", port)
	if err := os.WriteFile(bg, append(code, bootstrap...), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	hub, err := live.NewClient(ctx, port)
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	opts := append(chromedp.DefaultExecAllocatorOptions[:0:0], chromedp.DefaultExecAllocatorOptions[:]...)
	opts = append(opts, chromedp.ExecPath(chrome), chromedp.NoSandbox,
		chromedp.Flag("disable-extensions", false), chromedp.Flag("disable-extensions-except", dir),
		chromedp.Flag("load-extension", dir), chromedp.UserDataDir(filepath.Join(t.TempDir(), "profile")))
	alloc, stopAlloc := chromedp.NewExecAllocator(ctx, opts...)
	defer stopAlloc()
	browserCtx, stopBrowser := chromedp.NewContext(alloc)
	defer stopBrowser()
	if err := chromedp.Run(browserCtx, chromedp.Navigate("about:blank")); err != nil {
		t.Fatal(err)
	}
	defer chromedp.Cancel(browserCtx)
	for deadline := time.Now().Add(15 * time.Second); !live.LiveStatus(ctx, port).Reachable; {
		if time.Now().After(deadline) {
			t.Fatal("the packaged live extension did not connect")
		}
		time.Sleep(100 * time.Millisecond)
	}

	data := strings.ReplaceAll(fakeConnectRecipes, "https://settings.example/plugins", srv.URL+"/settings")
	for _, drift := range []bool{false, true} {
		catalog := data
		if drift {
			catalog = strings.Replace(catalog, "field: '#endpoint'", "field: '#retired'", 1)
		}
		out, diag := runFixtureConnectCatalog(t, hub, catalog, "fixture", "--no-open")
		if drift {
			if !strings.Contains(diag, "recipe drift at step 3") {
				t.Fatalf("expected drift report: %q %q", out, diag)
			}
			checkConnectSheet(t, out, "Paste the MCP server URL.")
		} else if !strings.Contains(out, "Browser handoff") || diag != "" {
			t.Fatalf("expected browser handoff: %q %q", out, diag)
		}
	}
	if filled.Load() != 1 || consent.Load() != 0 {
		t.Fatalf("observed %d endpoint submissions and %d consent clicks", filled.Load(), consent.Load())
	}
}
