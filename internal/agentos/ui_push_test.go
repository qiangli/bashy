package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/lens/stream"
)

func uiPushTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, "state"))
	config := filepath.Join(home, "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	return config
}

func pairUITestHub(t *testing.T, config, hub string) {
	t.Helper()
	dir := filepath.Join(config, "outpost")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	pairing := fmt.Sprintf(`{"cloudbox":{"portal_url":%q,"token":"test-token"}}`, hub+"/")
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), []byte(pairing), 0o600); err != nil {
		t.Fatal(err)
	}
}

func uiPushTestLookup(string) (fleet.Command, bool) { return fleet.Command{}, false }
func uiPushTestRun([]string) (string, error)        { return `{"count":2}`, nil }

func runUIPushTest(args []string, run func([]string) (string, error)) (string, string, int) {
	var stdout, stderr bytes.Buffer
	code := dispatchUIPush(context.Background(), args, uiPushTestLookup, run, &stdout, &stderr)
	return stdout.String(), stderr.String(), code
}

func TestUIPushWireAndTerminalLink(t *testing.T) {
	config := uiPushTestHome(t)
	var mu sync.Mutex
	var paths []string
	req := uiRequest{tool: "sprint", surface: "web", args: []string{"board"}}
	page, err := renderUI(req, uiPushTestLookup, uiPushTestRun)
	if err != nil {
		t.Fatal(err)
	}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		paths = append(paths, r.URL.Path)
		if r.Method != http.MethodPut || r.Header.Get("Authorization") != "Bearer test-token" ||
			r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request: %s %s, headers %v", r.Method, r.URL.Path, r.Header)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body) != 3 || body["content_type"] != "text/html" || body["digest"] != fmt.Sprintf("%x", sha256.Sum256([]byte(body["body"]))) {
			t.Errorf("invalid push payload: %v", body)
		}
		if r.URL.Path == "/api/v1/content/view/sprint-board" && body["body"] != page {
			t.Error("pushed body differs from the web surface")
		}
	}))
	defer hub.Close()
	pairUITestHub(t, config, hub.URL)

	terminal := func(args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := dispatchUIRender(context.Background(), args, uiPushTestLookup, uiPushTestRun, &out, &stderr); code != 0 {
			t.Fatalf("render failed (%d): %s", code, &stderr)
		}
		return out.String()
	}
	if got := terminal("sprint", "board"); strings.Contains(got, "view: ") {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		args []string
		key  string
	}{
		{[]string{"sprint", "board"}, "sprint-board"},
		{[]string{"meet", "list", "--key", "rooms"}, "rooms"},
		{[]string{"shape", "status", "--all"}, "shape"},
		{[]string{"example", "Show/_@ VALUE"}, "example-show-value"},
		{[]string{"sprint", "board"}, "sprint-board"},
	} {
		out, stderr, code := runUIPushTest(tc.args, uiPushTestRun)
		if want := hub.URL + "/view/" + tc.key + "\n"; code != 0 || stderr != "" || out != want {
			t.Fatalf("push %v: got (%d) %q %q, want %q", tc.args, code, out, stderr, want)
		}
	}
	if got := terminal("sprint", "board"); !strings.HasSuffix(got, "view: "+hub.URL+"/view/sprint-board\n") {
		t.Fatal(got)
	}
	if got := terminal("sprint", "board", "--json"); !json.Valid([]byte(got)) || strings.Contains(got, "view: ") {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(config, "outpost", "agent.json")); err != nil {
		t.Fatal(err)
	}
	if got := terminal("sprint", "board"); strings.Contains(got, "view: ") {
		t.Fatal(got)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"/api/v1/content/view/sprint-board", "/api/v1/content/view/rooms", "/api/v1/content/view/shape", "/api/v1/content/view/example-show-value"}; !slices.Equal(paths, want) {
		t.Fatalf("paths = %q, want %q", paths, want)
	}
}

func TestUIPushDefaultContinuesAndRetries(t *testing.T) {
	config := uiPushTestHome(t)
	var mu sync.Mutex
	var paths, invocations []string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/content/view/sprint":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"code":"insufficient_scope","required_scope":"content","granted_scopes":["host"]}`)
		case "/api/v1/content/view/meet":
			if len(paths) == 3 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
			}
		}
	}))
	defer hub.Close()
	pairUITestHub(t, config, hub.URL)
	out, stderr, code := runUIPushTest([]string{"--default", "--json"}, func(args []string) (string, error) {
		invocations = append(invocations, strings.Join(args, " "))
		return uiPushTestRun(args)
	})
	if code == 0 || !strings.Contains(stderr, "insufficient_scope") || !strings.Contains(stderr, "outpost pair") {
		t.Fatalf("got (%d) %q %q", code, out, stderr)
	}
	var env struct {
		Status string
		Result []uiPushResult
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.Status != "error" || len(env.Result) != 4 ||
		env.Result[0].Key != "sprint-done" || env.Result[1].Key != "sprint" || env.Result[2].Key != "meet" || env.Result[3].Key != "shape" ||
		env.Result[0].Status != "pushed" || env.Result[1].Status != "error" || env.Result[2].Status != "pushed" || env.Result[3].Status != "pushed" {
		t.Fatalf("got envelope %q (%v)", out, err)
	}
	if want := []string{"sprint board --brief --column done --json", "sprint board --brief --column doing,backlog --json", "meet list --status open --json", "shape status --all --json"}; !slices.Equal(invocations, want) {
		t.Fatalf("invocations = %q, want %q", invocations, want)
	}
	if got := appendUIViewLink(uiRequest{tool: "meet", surface: "terminal"}, "Meetings"); got != "Meetings\nview: "+hub.URL+"/view/meet\n" {
		t.Fatal(got)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"/api/v1/content/view/sprint-done", "/api/v1/content/view/sprint", "/api/v1/content/view/meet", "/api/v1/content/view/meet", "/api/v1/content/view/shape"}; !slices.Equal(paths, want) {
		t.Fatalf("paths = %q, want %q", paths, want)
	}
}

func TestUIPushDryRunAndOversize(t *testing.T) {
	config := uiPushTestHome(t)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected hub request: %s", r.URL.Path)
	}))
	defer hub.Close()
	pairUITestHub(t, config, hub.URL)
	out, stderr, code := runUIPushTest([]string{"meet", "list", "--dry-run"}, uiPushTestRun)
	for _, want := range []string{"/api/v1/content/view/meet-list", "key=meet-list", "size=", "digest="} {
		if code != 0 || stderr != "" || !strings.Contains(out, want) {
			t.Fatalf("dry run: (%d) %q %q, missing %s", code, out, stderr, want)
		}
	}
	out, stderr, code = runUIPushTest([]string{"meet", "list"}, func([]string) (string, error) {
		return fmt.Sprintf(`{"value":%q}`, strings.Repeat("x", uiMaxBody)), nil
	})
	if code == 0 || out != "" || !strings.Contains(stderr, "bytes (limit 262144 bytes)") || !strings.Contains(stderr, "Narrow the tool's arguments") {
		t.Fatalf("oversize: (%d) %q %q", code, out, stderr)
	}
	if _, err := os.Stat(os.Getenv("BASHY_HOME")); !os.IsNotExist(err) {
		t.Fatalf("dry run or refused push wrote state: %v", err)
	}
}

func TestUIDefaultViewShape(t *testing.T) {
	uiPushTestHome(t)
	args := []string{"sprint", "board", "--brief", "--column", "doing,backlog"}
	render := func(surface string) string {
		t.Helper()
		req, err := parseUI(append(slices.Clone(args), "--surface="+surface))
		if err != nil {
			t.Fatal(err)
		}
		page, err := renderUI(req, uiPushTestLookup, func([]string) (string, error) {
			return `{"stories":[{"id":1,"uuid":"test-card-uuid","title":"Open work"}]}`, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	shape := func(flags ...string) {
		t.Helper()
		var out bytes.Buffer
		if code := dispatchUIShape(append(slices.Clone(args), flags...), uiPushTestLookup, io.Discard, &out); code != 0 {
			t.Fatal(out.String())
		}
	}
	for _, surface := range []string{"terminal", "web"} {
		builtIn := render(surface)
		if !strings.Contains(builtIn, "Sprints") || strings.Contains(builtIn, "test-card-uuid") {
			t.Fatal(builtIn)
		}
		for _, restore := range []string{"--reset", "--undo"} {
			shape("--set", "title=My board")
			if got := render(surface); !strings.Contains(got, "My board") || !strings.Contains(got, "test-card-uuid") {
				t.Fatal(got)
			}
			shape(restore)
			if got := render(surface); got != builtIn {
				t.Fatalf("%s did not restore the built-in view: %s", restore, got)
			}
		}
	}
}

func TestUIPushSprintLinkAndWireFormats(t *testing.T) {
	config := uiPushTestHome(t)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == uiContentRoute+"sprint-done" {
			w.WriteHeader(http.StatusOK)
			return
		}
		t.Errorf("unexpected PUT %s", r.URL.Path)
	}))
	defer hub.Close()
	pairUITestHub(t, config, hub.URL)
	const raw = `{"schema_version":"loom-v2","command":"sprint board","status":"ok","result":{"stories":[{"id":1,"uuid":"uid","title":"Open work","owner":"manager","primary_goal":"Ship","todos":[{"title":"First story"}]}]}}`
	g, err := projectSprintBoard([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var graph bytes.Buffer
	if err := stream.Encode(&graph, g, "sprint", ""); err != nil {
		t.Fatal(err)
	}
	args := []string{"sprint", "board", "--brief", "--column", "doing,backlog"}
	req, err := parseUI(append(slices.Clone(args), "--surface=web"))
	if err != nil {
		t.Fatal(err)
	}
	render := func(wire string) string {
		t.Helper()
		page, err := renderUI(req, uiPushTestLookup, func([]string) (string, error) { return wire, nil })
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	link := "Done sprints: " + hub.URL + "/view/sprint-done"
	if page := render(raw); strings.Contains(page, link) || page != render(graph.String()) {
		t.Fatalf("unexpected link or differently rendered wire formats: %s", page)
	}
	done := []string{"sprint", "board", "--brief", "--column", "done"}
	if _, stderr, code := runUIPushTest(done, uiPushTestRun); code != 0 {
		t.Fatal(stderr)
	}
	page := render(raw)
	for _, want := range []string{"Open work", "First story", "manager", "Ship", "<pre>" + link + "</pre>"} {
		if !strings.Contains(page, want) {
			t.Fatalf("missing %q in %s", want, page)
		}
	}
	if strings.Count(page, link) != 1 || page != render(graph.String()) {
		t.Fatalf("duplicate link or differently rendered wire formats: %s", page)
	}
}

func TestUIPushDefaultRefusesOversizeAndContinues(t *testing.T) {
	uiPushTestHome(t)
	var invocations []string
	out, stderr, code := runUIPushTest([]string{"--default", "--dry-run", "--json"}, func(args []string) (string, error) {
		invocations = append(invocations, strings.Join(args, " "))
		if slices.Contains(args, "doing,backlog") {
			return fmt.Sprintf(`{"value":%q}`, strings.Repeat("x", uiMaxBody)), nil
		}
		return uiPushTestRun(args)
	})
	if code == 0 || !strings.Contains(stderr, "Narrow the tool's arguments") || !strings.Contains(out, `"key":"sprint","path":"/api/v1/content/view/sprint","size":`) ||
		strings.Count(out, `"status":"dry-run"`) != 3 || len(invocations) != 4 {
		t.Fatalf("oversized default: (%d) %q %q, invocations %q", code, out, stderr, invocations)
	}
}

func TestUIPushScheduledSkipsWhenWaiterFresh(t *testing.T) {
	config := uiPushTestHome(t)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer hub.Close()
	pairUITestHub(t, config, hub.URL)
	// Alive fresh.
	alive := filepath.Join(config, "outpost", "requestwait.alive")
	if err := os.WriteFile(alive, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Last views push fresh: marker written by a prior successful push.
	if err := os.MkdirAll(filepath.Dir(uiViewsLastPushPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uiViewsLastPushPath(), []byte("now\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	run := func([]string) (string, error) { called = true; return `{"count":2}`, nil }
	if out, stderr, code := runUIPushTest([]string{"--default", "--scheduled"}, run); code != 0 || called {
		t.Fatalf("scheduled skip: code=%d called=%v out=%q stderr=%q", code, called, out, stderr)
	}
	// Stale alive: must run the view commands.
	stale := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(alive, stale, stale); err != nil {
		t.Fatal(err)
	}
	called = false
	if _, _, code := runUIPushTest([]string{"--default", "--scheduled"}, run); code != 0 || !called {
		t.Fatalf("stale alive should push: code=%d called=%v", code, called)
	}
	// Fresh alive but old last push: must run.
	if err := os.Chtimes(alive, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-16 * time.Minute)
	if err := os.Chtimes(uiViewsLastPushPath(), old, old); err != nil {
		t.Fatal(err)
	}
	// Also age digest files if any from the push above.
	matches, _ := filepath.Glob(filepath.Join(os.Getenv("BASHY_HOME"), "ui", "views", "*", "*.digest"))
	for _, m := range matches {
		_ = os.Chtimes(m, old, old)
	}
	called = false
	if _, _, code := runUIPushTest([]string{"--default", "--scheduled"}, run); code != 0 || !called {
		t.Fatalf("old last push should push: code=%d called=%v", code, called)
	}
}

func TestUIPushUnpaired(t *testing.T) {
	uiPushTestHome(t)
	run := func([]string) (string, error) {
		t.Fatal("unpaired push invoked the tool")
		return "", nil
	}
	if out, stderr, code := runUIPushTest([]string{"--default", "--scheduled"}, run); code != 0 || out != "" || stderr != "" {
		t.Fatalf("scheduled push: (%d) %q %q", code, out, stderr)
	}
	if _, stderr, code := runUIPushTest([]string{"meet", "list"}, run); code == 0 || !strings.Contains(stderr, "Run outpost pair") {
		t.Fatalf("manual push: (%d) %q", code, stderr)
	}
	if out, stderr, code := runUIPushTest([]string{"meet", "list", "--dry-run"}, uiPushTestRun); code != 0 || out == "" || stderr != "" {
		t.Fatalf("dry run without pairing: (%d) %q %q", code, out, stderr)
	}
}

func TestUIPushScriptCapAndLiteralSource(t *testing.T) {
	uiPushTestHome(t)
	_, stderr, code := runUIPushTest([]string{"-c", "--json", "--dry-run"}, func(argv []string) (string, error) {
		if len(argv) != 2 || !strings.HasSuffix(argv[1], "--json") {
			t.Fatalf("script argv = %q", argv)
		}
		return strings.Repeat("x", uiMaxBody), nil
	})
	if code == 0 || !strings.Contains(stderr, "262144") || !strings.Contains(stderr, "Filter the script") {
		t.Fatalf("%d: %s", code, stderr)
	}
}
