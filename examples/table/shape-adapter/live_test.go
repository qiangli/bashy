package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

type liveServer struct {
	addr string
	log  *bytes.Buffer
	stop func()
}

func livePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

func startLive(t *testing.T, cmd *exec.Cmd, addr string) *liveServer {
	t.Helper()
	log := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &liveServer{addr: addr, log: log}
	s.stop = func() { _ = cmd.Process.Signal(os.Interrupt); _ = cmd.Wait() }
	for i := 0; i < 240; i++ {
		if resp, err := http.Get("http://" + addr + "/status?ready=1"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return s
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	s.stop()
	t.Fatalf("no server at %s:\n%s", addr, log)
	return nil
}

// TestLiveSignIn runs the real Grist behind the adapter. A document made
// before the header sign-in stays its owner's; no one else gets in.
func TestLiveSignIn(t *testing.T) {
	runtime := os.Getenv("TABLE_TEST_RUNTIME")
	if runtime == "" {
		t.Skip("set TABLE_TEST_RUNTIME to a built Table runtime (`table install` leaves it in the table/runtime folder of the bashy home)")
	}
	home := t.TempDir()
	data := filepath.Join(home, "shape", "table", "one", "data")
	if err := os.MkdirAll(filepath.Join(data, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "table"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(runtime, filepath.Join(home, "table", "runtime")); err != nil {
		t.Fatal(err)
	}
	const jsonType = "application/json"
	do := func(c *http.Client, method, addr, path, body string, hdr map[string]string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, "http://"+addr+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", jsonType)
		}
		for k, v := range hdr {
			if k == "Host" {
				req.Host = v
			} else {
				req.Header.Set(k, v)
			}
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	must := func(code int, body string) string {
		t.Helper()
		if code != http.StatusOK {
			t.Fatalf("status %d: %.600s", code, body)
		}
		return body
	}

	// Before: Grist as the adapter started it until now, its own default sign-in.
	port := livePort(t)
	old := exec.Command(findNode(), filepath.Join(runtime, "_build", "stubs", "app", "server", "server.js"))
	old.Dir = runtime
	old.Env = append(os.Environ(), "PORT="+port, "GRIST_HOST=127.0.0.1", "GRIST_EDITION=community", "GRIST_IN_SERVICE=true",
		"GRIST_TELEMETRY_LEVEL=off", "GRIST_ALLOW_AUTOMATIC_VERSION_CHECKING=false", "GRIST_SANDBOX_FLAVOR=unsandboxed",
		"GRIST_SKIP_EXT_AUTOSETUP=1", "TYPEORM_DATABASE="+filepath.Join(data, "landing.db"), "GRIST_DATA_DIR="+filepath.Join(data, "docs"),
		"NODE_PATH="+filepath.Join(runtime, "_build")+":"+filepath.Join(runtime, "_build", "stubs"))
	before := startLive(t, old, "127.0.0.1:"+port)
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	must(do(browser, "GET", before.addr, "/o/docs/login", "", nil))
	var spaces []struct{ ID int }
	if err := json.Unmarshal([]byte(must(do(browser, "GET", before.addr, "/o/docs/api/orgs/current/workspaces", "", nil))), &spaces); err != nil || len(spaces) == 0 {
		t.Fatalf("workspaces: %v", err)
	}
	doc := strings.Trim(must(do(browser, "POST", before.addr, fmt.Sprintf("/o/docs/api/workspaces/%d/docs", spaces[0].ID), `{"name":"old document"}`, nil)), `"`)
	must(do(browser, "POST", before.addr, "/o/docs/api/docs/"+doc+"/tables", `{"tables":[{"id":"Fake","columns":[{"id":"Name","fields":{"type":"Text"}}]}]}`, nil))
	rows := "/o/docs/api/docs/" + doc + "/tables/Fake/records"
	must(do(browser, "POST", before.addr, rows, `{"records":[{"fields":{"Name":"old row"}}]}`, nil))
	apiKey := must(do(browser, "POST", before.addr, "/o/docs/api/profile/apikey", `{}`, nil))
	oldURL, _ := url.Parse("http://" + before.addr)
	var cookies []string
	for _, c := range jar.Cookies(oldURL) {
		cookies = append(cookies, c.String())
	}
	before.stop()

	// After: the same data behind the adapter.
	bin := filepath.Join(home, "adapter")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	addr := "127.0.0.1:" + livePort(t)
	after := startLive(t, exec.Command(bin, addr, data), addr)
	defer after.stop()
	plain := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	console := map[string]string{"X-Bashy-Principal": "device:one", "Host": "app.example"}
	if body := must(do(plain, "GET", addr, "/o/docs/api/docs/"+doc, "", console)); !strings.Contains(body, `"old document"`) || !strings.Contains(body, `"access":"owners"`) {
		t.Fatalf("the old document or its owner is lost: %.400s", body)
	}
	if body := must(do(plain, "GET", addr, rows, "", console)); !strings.Contains(body, "old row") {
		t.Fatalf("the old row is lost: %s", body)
	}
	own := map[string]string{"X-Bashy-Principal": "device:one", "Host": "app.example", "Origin": "http://app.example"}
	must(do(plain, "POST", addr, rows, `{"records":[{"fields":{"Name":"own page"}}]}`, own))
	if code, _ := do(plain, "GET", addr, "/o/docs/", "", console); code != http.StatusOK {
		t.Fatalf("the page itself: %d", code)
	}
	must(do(plain, "GET", addr, rows, "", map[string]string{"X-Bashy-Principal": "device:one", "Authorization": "Bearer " + apiKey}))
	if first := socket(t, addr, "app.example", "http://app.example", "X-Bashy-Principal: device:one\r\n", doc); !strings.Contains(first, `"Fake"`) {
		t.Fatalf("own socket cannot open the document: %.500s", first)
	}

	m := regexp.MustCompile(`(?:listening at|available at|http://127\.0\.0\.1:)\D*(?:127\.0\.0\.1:)?(\d{4,5})`)
	second := ""
	for _, f := range m.FindAllStringSubmatch(after.log.String(), -1) {
		if "127.0.0.1:"+f[1] != addr {
			second = "127.0.0.1:" + f[1]
		}
	}
	if second == "" {
		t.Fatalf("cannot find Grist's own port:\n%.3000s", after.log)
	}
	cookie := strings.Join(cookies, "; ")
	other := "other.example" + second[strings.LastIndex(second, ":"):]
	for name, hdr := range map[string]map[string]string{
		"nobody":                  {},
		"another name":            {"Host": other, "Origin": "http://" + other},
		"old cookie":              {"Cookie": cookie},
		"another port, cookie":    {"Cookie": cookie, "Origin": "http://127.0.0.1:1"},
		"another site, cookie":    {"Cookie": cookie, "Origin": "https://other.example"},
		"guessed headers, cookie": {"Cookie": cookie, "X-Forwarded-User": tableUser, "X-Remote-User": tableUser, "X-Table": tableUser, "X-Bashy-Principal": "device:one"},
	} {
		for _, call := range [][3]string{
			{"GET", rows, ""}, {"POST", rows, `{"records":[{"fields":{"Name":"foreign"}}]}`},
			{"GET", "/o/docs/api/orgs/current/workspaces", ""},
			{"POST", fmt.Sprintf("/o/docs/api/workspaces/%d/docs", spaces[0].ID), `{"name":"foreign"}`},
			{"POST", "/o/docs/api/docs", `{}`},
		} {
			if code, body := do(plain, call[0], second, call[1], call[2], hdr); code < 400 && strings.TrimSpace(body) != "[]" {
				t.Errorf("%s: %s %s answered %d %.200s", name, call[0], call[1], code, body)
			}
		}
		// It cannot sign itself in either.
		for _, path := range []string{"/o/docs/login", "/auth/login", "/o/docs/auth/login"} {
			_, _ = do(plain, "GET", second, path, "", hdr)
		}
		if _, body := do(plain, "GET", second, "/o/docs/api/session/access/active", "", hdr); strings.Contains(body, tableUser) {
			t.Errorf("%s: signed in: %.200s", name, body)
		}
	}
	for name, h := range map[string][3]string{
		"another name": {other, "http://" + other, cookie}, "another port": {second, "http://127.0.0.1:1", cookie},
		"own address": {second, "http://" + second, cookie}, "no cookie": {second, "http://" + second, ""},
	} {
		if got := socket(t, second, h[0], h[1], "Cookie: "+h[2]+"\r\n", doc); strings.Contains(got, `"Fake"`) || strings.Contains(got, tableUser) {
			t.Errorf("socket, %s: opened the document: %.300s", name, got)
		}
	}
	// The adapter's own port vouches for no one the console did not name.
	if code, body := do(plain, "GET", addr, rows, "", nil); code < 400 {
		t.Errorf("adapter without a console caller: %d %.200s", code, body)
	}
	if body := must(do(plain, "GET", addr, rows, "", console)); strings.Contains(body, "foreign") || !strings.Contains(body, "own page") {
		t.Fatalf("rows at the end: %s", body)
	}
}

// socket opens Grist's live connection, asks for doc and returns what comes back.
func socket(t *testing.T, addr, host, origin, extra, doc string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(8 * time.Second))
	fmt.Fprintf(c, "GET /o/docs/dw/self/v/unknown/?clientId=0&counter=0&newClient=1&browserSettings=%%7B%%7D HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\n%sConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", host, origin, extra)
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		return resp.Status
	}
	got, buf := "", make([]byte, 64<<10)
	until := func(want string) bool {
		for !strings.Contains(got, want) {
			n, err := r.Read(buf)
			got += string(buf[:n])
			if err != nil {
				return false
			}
		}
		return true
	}
	if !until(`"clientConnect"`) {
		return got
	}
	msg := []byte(`{"reqId":1,"method":"openDoc","args":["` + doc + `"]}`)
	frame := []byte{0x81, 0x80 | byte(len(msg)), 0, 0, 0, 0} // a mask of zeros leaves the text as it is
	if _, err := c.Write(append(frame, msg...)); err != nil {
		t.Fatal(err)
	}
	if until(`"reqId":1`) {
		until(`"tableData"`) // the rest of a long answer; a refusal ends at the deadline
	}
	return got
}
