package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// cli runs ../../artisan.bsh, the bashy artisan command, against url.
func cli(t *testing.T, url, stdin string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run artisan.bsh")
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../artisan.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "ARTISAN_URL="+url, "ARTISAN_PASSCODE=", "BASHY_HINTS=off")
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.String(), errOut.String(), err
}

// cliHome is the person's bashy home for the CLI under test; kept checks the
// receipt a visitor verb saved there for bashy apps orders and bashy today.
var cliHome string

func kept(t *testing.T, id, status string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cliHome, "apps", "orders", id+".json"))
	var r struct{ Status, Shop string }
	if err != nil || json.Unmarshal(b, &r) != nil || r.Status != status || !strings.HasPrefix(r.Shop, "http://127.0.0.1") {
		t.Fatalf("kept receipt %s: %v %s", id, err, b)
	}
}

func TestCLIEveryOperation(t *testing.T) {
	cliHome = t.TempDir()
	s, err := openStudio(assets, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.handler())
	defer srv.Close()

	if out, _, err := cli(t, srv.URL, "", "profile"); err != nil || !strings.Contains(out, "dhnt.artisan/v1") {
		t.Fatalf("profile: %v %s", err, out)
	}
	args := []string{"request", "--offer", "binding-session", "--offer", "binding-guide=2", "--max-cents", "8400", "--name", "Agent", "--contact", "a@example.test", "--brief", "Evenings, A5 & dot grid"}
	out, stderr, err := cli(t, srv.URL, "", args...)
	var rec receipt
	if err != nil || json.Unmarshal([]byte(out), &rec) != nil || rec.Total != 8400 || len(rec.Lines) != 2 {
		t.Fatalf("request: %v %s %s", err, out, stderr)
	}
	kept(t, rec.ID, "open")
	if again, _, err := cli(t, srv.URL, "", append(args, "--id", rec.ID)...); err != nil || again != out {
		t.Fatalf("retry: %v %s", err, again)
	}
	if _, stderr, err := cli(t, srv.URL, "", "request", "--offer", "binding-session", "--max-cents", "1", "--name", "A", "--contact", "b"); err == nil || !strings.Contains(stderr, "/artisan.json") {
		t.Fatalf("over budget: %v %s", err, stderr)
	}
	if out, _, err := cli(t, srv.URL, "", "follow", "--name", "Robin", "--contact", "r@example.test"); err != nil || !strings.Contains(out, "following") {
		t.Fatalf("follow: %v %s", err, out)
	}
	if _, stderr, err := cli(t, srv.URL, "", "requests"); err == nil || !strings.Contains(stderr, "--passcode-stdin") {
		t.Fatalf("requests without passcode: %v %s", err, stderr)
	}
	if out, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "requests"); err != nil || !strings.Contains(out, rec.ID) || !strings.Contains(out, "$84.00") || !strings.Contains(out, "dot grid") {
		t.Fatalf("requests: %v %s", err, out)
	}
	if out, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "followers", "--json"); err != nil || !strings.Contains(out, "r@example.test") {
		t.Fatalf("followers: %v %s", err, out)
	}
	if _, stderr, err := cli(t, srv.URL, "wrong\n", "--passcode-stdin", "close", rec.ID); err == nil || !strings.Contains(stderr, "passcode") {
		t.Fatalf("close with a wrong passcode: %v %s", err, stderr)
	}
	if _, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "close", rec.ID); err != nil || s.records.Requests[0].Receipt.Status != "closed" {
		t.Fatalf("close: %v %+v", err, s.records.Requests[0].Receipt)
	}
}

// cliEnv runs artisan.bsh with extra environment and no ARTISAN_URL default.
func cliEnv(t *testing.T, env []string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run artisan.bsh")
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../artisan.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), append([]string{"BASHY_HOME=" + cliHome, "ARTISAN_URL=", "ARTISAN_PASSCODE=", "BASHY_HINTS=off"}, env...)...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.String(), errOut.String(), err
}

// consoleStandIn does what the bashy console does for a shaped app's
// server: strips the app's mount and sets the caller's facet headers
// (dropping any the caller sent). facet() picks the caller's facet.
func consoleStandIn(h http.Handler, facet func() (string, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/artisan")
		if r.URL.Path == "" {
			r.URL.Path = "/"
		}
		f, groups := facet()
		r.Header.Set("X-Bashy-Facet", f)
		r.Header.Set("X-Bashy-Principal", f+":cli")
		r.Header.Del("X-Bashy-Groups")
		if groups != "" {
			r.Header.Set("X-Bashy-Groups", groups)
		}
		h.ServeHTTP(w, r)
	})
}

// TestCLIFacets: through the console the owner's verbs need no passcode, a
// visitor is refused with the reason, a dormant assistant is told the wish
// that activates it, and list, today, update and visitor options work.
func TestCLIFacets(t *testing.T) {
	cliHome = t.TempDir()
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	s, err := openStudio(assets, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	who, groups := "visitor", ""
	srv := httptest.NewServer(consoleStandIn(s.handler(), func() (string, string) { return who, groups }))
	defer srv.Close()
	at := []string{"--url", srv.URL + "/artisan"}
	run := func(args ...string) string {
		t.Helper()
		out, stderr, err := cliEnv(t, nil, append(args, at...)...)
		if err != nil {
			t.Fatalf("%s %v: %v %s %s", who, args, err, out, stderr)
		}
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if _, stderr, err := cliEnv(t, nil, append(args, at...)...); err == nil || !strings.Contains(stderr, want) {
			t.Fatalf("%s %v: %v %s, want %q", who, args, err, stderr, want)
		}
	}

	out := run("request", "--offer", "custom-journal=2", "--max-cents", "30000", "--name", "Ana", "--contact", "ana@example.test", "--brief", "A5")
	var rec receipt
	if json.Unmarshal([]byte(out), &rec) != nil || rec.Status != "open" {
		t.Fatalf("visitor request: %s", out)
	}
	run("follow", "--name", "Robin", "--contact", "r@example.test")
	if out := run("today"); !strings.Contains(out, "3 offers available\tbashy artisan profile") {
		t.Fatalf("visitor today: %q", out)
	}
	refused("As visitor you cannot read requests", "list", "requests")
	refused("As visitor you cannot read requests", "requests")
	refused("As visitor you cannot update requests", "close", rec.ID)
	if out := run("options"); !strings.Contains(out, "available\tOnly offers still available") {
		t.Fatalf("options: %s", out)
	}
	run("options", "set", "available")
	if out := run("profile"); strings.Contains(out, "custom-journal") || !strings.Contains(out, "field-notebook") || !strings.Contains(out, `"facet":"visitor"`) {
		t.Fatalf("profile with the available option: %s", out)
	}
	refused("unknown option", "options", "set", "cheap")
	run("options", "clear")
	if out := run("profile"); !strings.Contains(out, "custom-journal") {
		t.Fatalf("profile after clearing options: %s", out)
	}

	who, groups = "member", "assistant"
	refused(`bashy shape wish artisan "Activate the artisan's assistant facet`, "list", "requests")

	who, groups = "owner", ""
	if out := run("today"); !strings.Contains(out, "1 open request\tbashy artisan requests") || !strings.Contains(out, "1 follower\tbashy artisan followers") {
		t.Fatalf("owner today: %q", out)
	}
	if out := run("list", "followers"); !strings.Contains(out, "r@example.test") {
		t.Fatalf("owner list followers: %s", out)
	}
	if out := run("requests"); !strings.Contains(out, rec.ID) || !strings.Contains(out, "A5") {
		t.Fatalf("owner requests: %s", out)
	}
	if out := run("update", rec.ID, "--brief", "A4, lined"); !strings.Contains(out, "Request updated") || s.records.Requests[0].Brief != "A4, lined" {
		t.Fatalf("owner update: %s", out)
	}
	run("close", rec.ID)
	if out := run("list", "requests", "--json"); !strings.Contains(out, `"status":"closed"`) {
		t.Fatalf("owner list requests: %s", out)
	}
	run("update", rec.ID, "--status", "open")
	if s.records.Requests[0].Receipt.Status != "open" {
		t.Fatalf("reopen: %+v", s.records.Requests[0].Receipt)
	}

	// With the artisan registered, the command finds the console's copy by
	// itself. An installed bashy older than the facet console cannot
	// register this starter (shaped.json server.data); then only this part
	// is skipped.
	src := t.TempDir()
	if out, err := exec.Command("cp", "-R", "../../.", src).CombinedOutput(); err != nil {
		t.Fatalf("copy starter: %v %s", err, out)
	}
	reg := exec.Command("bashy", "app", "add", "artisan", "--type", "shaped", "--source", src)
	reg.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "BASHY_HINTS=off")
	if out, err := reg.CombinedOutput(); err != nil {
		t.Logf("default console URL not checked: bashy app add refused the starter (%v): %s", err, out)
		return
	}
	out, stderr, err := cliEnv(t, []string{"BASHY_CONSOLE_URL=" + srv.URL}, "followers")
	if err != nil || !strings.Contains(out, "r@example.test") {
		t.Fatalf("default console URL: %v %s %s", err, out, stderr)
	}
}
