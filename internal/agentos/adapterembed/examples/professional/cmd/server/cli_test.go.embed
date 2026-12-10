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
	"time"
)

// cli runs ../../professional.bsh, the bashy professional command, against url.
func cli(t *testing.T, url, stdin string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run professional.bsh")
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../professional.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "PRO_URL="+url, "PRO_PASSCODE=", "BASHY_HINTS=off")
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
	p, err := openPractice(assets, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	p.now = func() time.Time { return monday }
	srv := httptest.NewServer(p.handler())
	defer srv.Close()

	if out, _, err := cli(t, srv.URL, "", "profile"); err != nil || !strings.Contains(out, "dhnt.professional/v1") {
		t.Fatalf("profile: %v %s", err, out)
	}
	if out, _, err := cli(t, srv.URL, "", "slots"); err != nil || !strings.Contains(out, "2030-01-07 09:00\n") {
		t.Fatalf("slots: %v %s", err, out)
	}
	book := []string{"book", "--service", "review", "--date", "2030-01-08", "--time", "10:00", "--max-cents", "25000", "--name", "Agent & Co", "--contact", "a@example.test", "--brief", "Our nightly job, 6 hours"}
	out, stderr, err := cli(t, srv.URL, "", book...)
	var rec receipt
	if err != nil || json.Unmarshal([]byte(out), &rec) != nil || rec.Slot != "2030-01-08 10:00" || rec.Total != 25000 {
		t.Fatalf("book: %v %s %s", err, out, stderr)
	}
	kept(t, rec.ID, "open")
	if again, _, err := cli(t, srv.URL, "", append(book, "--id", rec.ID)...); err != nil || again != out {
		t.Fatalf("retry: %v %s", err, again)
	}
	if _, stderr, err := cli(t, srv.URL, "", "book", "--service", "review", "--date", "2030-01-08", "--time", "10:00", "--max-cents", "25000", "--name", "B", "--contact", "b"); err == nil || !strings.Contains(stderr, "taken") {
		t.Fatalf("double booking: %v %s", err, stderr)
	}
	if out, _, err := cli(t, srv.URL, "", "slots", "--json"); err != nil || strings.Contains(out, "2030-01-08 10:00") {
		t.Fatalf("taken slot still listed: %v", err)
	}
	out, stderr, err = cli(t, srv.URL, "", "inquire", "--service", "project", "--brief", "Streaming by March", "--name", "Sam", "--contact", "s@example.test")
	var inq receipt
	if err != nil || json.Unmarshal([]byte(out), &inq) != nil || inq.Kind != "inquiry" {
		t.Fatalf("inquire: %v %s %s", err, out, stderr)
	}
	kept(t, inq.ID, "open")

	if _, stderr, err := cli(t, srv.URL, "", "requests"); err == nil || !strings.Contains(stderr, "--passcode-stdin") {
		t.Fatalf("requests without passcode: %v %s", err, stderr)
	}
	out, _, err = cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "requests")
	for _, want := range []string{rec.ID, inq.ID, "2030-01-08 10:00", "Pipeline review", "Streaming by March"} {
		if err != nil || !strings.Contains(out, want) {
			t.Fatalf("requests missing %q: %v %s", want, err, out)
		}
	}
	if _, stderr, err := cli(t, srv.URL, "wrong\n", "--passcode-stdin", "confirm", rec.ID); err == nil || !strings.Contains(stderr, "passcode") {
		t.Fatalf("confirm with a wrong passcode: %v %s", err, stderr)
	}
	for verb, want := range map[string]string{"confirm": "confirmed", "done": "done"} {
		if _, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", verb, rec.ID); err != nil || p.records.Requests[0].Receipt.Status != want {
			t.Fatalf("%s: %v %+v", verb, err, p.records.Requests[0].Receipt)
		}
	}
	if _, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "decline", inq.ID); err != nil || p.records.Requests[1].Receipt.Status != "declined" {
		t.Fatalf("decline: %v %+v", err, p.records.Requests[1].Receipt)
	}
	if _, stderr, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "requests", "--json"); err != nil {
		t.Fatalf("requests --json: %v %s", err, stderr)
	}
}

// cliEnv runs professional.bsh with extra environment and no PRO_URL default.
func cliEnv(t *testing.T, env []string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run professional.bsh")
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../professional.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), append([]string{"BASHY_HOME=" + cliHome, "PRO_URL=", "PRO_PASSCODE=", "PRO_APP=", "BASHY_HINTS=off"}, env...)...)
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
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/professional")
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
// visitor is refused with the reason, a dormant contractor is told the wish
// that activates it, and list, today and visitor options work.
func TestCLIFacets(t *testing.T) {
	cliHome = t.TempDir()
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	p, err := openPractice(assets, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	p.now = func() time.Time { return monday }
	who, groups := "visitor", ""
	srv := httptest.NewServer(consoleStandIn(p.handler(), func() (string, string) { return who, groups }))
	defer srv.Close()
	at := []string{"--url", srv.URL + "/professional"}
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
			t.Fatalf("%s %v: %v %s", who, args, err, stderr)
		}
	}

	var rec receipt
	out := run("book", "--service", "review", "--date", "2030-01-08", "--time", "10:00", "--max-cents", "25000", "--name", "Taylor", "--contact", "t@example.test")
	if json.Unmarshal([]byte(out), &rec) != nil || rec.Status != "open" {
		t.Fatalf("visitor book: %s", out)
	}
	if out := run("today"); out != "69 open slots in the next 14 days\tbashy professional slots\n" {
		t.Fatalf("visitor today: %q", out)
	}
	refused("As visitor you cannot read bookings", "list", "bookings")
	refused("As visitor you cannot update bookings", "confirm", rec.ID)
	if out := run("options"); !strings.Contains(out, "bookable\tOnly services you can book") {
		t.Fatalf("options: %s", out)
	}
	run("options", "set", "bookable")
	if out := run("profile"); strings.Contains(out, "Fixed-scope project") || !strings.Contains(out, "Pipeline review") {
		t.Fatalf("profile with the bookable option: %s", out)
	}
	if out := run("options"); !strings.Contains(out, "bookable\tOnly services you can book\t(chosen)") {
		t.Fatalf("chosen option: %s", out)
	}
	run("options", "clear")
	if out := run("profile"); !strings.Contains(out, "Fixed-scope project") {
		t.Fatalf("profile after clearing options: %s", out)
	}

	who, groups = "member", "contractor"
	refused("bashy shape wish professional", "list", "bookings")

	who, groups = "owner", ""
	if out := run("today", "--json"); !strings.Contains(out, `"facet":"owner"`) || !strings.Contains(out, `"1 open request"`) {
		t.Fatalf("owner today: %s", out)
	}
	if out := run("list", "bookings"); !strings.Contains(out, rec.ID+"\topen\t2030-01-08 10:00\tPipeline review\tTaylor") {
		t.Fatalf("owner list bookings: %q", out)
	}
	if out := run("list", "inquiries", "--json"); strings.TrimSpace(out) != "[]" {
		t.Fatalf("owner list inquiries: %s", out)
	}
	run("confirm", rec.ID)
	if out := run("requests"); !strings.Contains(out, rec.ID+"\tbooking\tconfirmed") {
		t.Fatalf("owner requests: %s", out)
	}

	// With the professional registered, the command finds the console's copy
	// by itself. An installed bashy older than the facet console cannot
	// register this starter (shaped.json server.data); then only this part
	// is skipped.
	src := t.TempDir()
	if out, err := exec.Command("cp", "-R", "../../.", src).CombinedOutput(); err != nil {
		t.Fatalf("copy starter: %v %s", err, out)
	}
	reg := exec.Command("bashy", "app", "add", "professional", "--type", "shaped", "--source", src)
	reg.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "BASHY_HINTS=off")
	if out, err := reg.CombinedOutput(); err != nil {
		t.Logf("default console URL not checked: bashy app add refused the starter (%v): %s", err, out)
		return
	}
	out, stderr, err := cliEnv(t, []string{"BASHY_CONSOLE_URL=" + srv.URL}, "done", rec.ID)
	if err != nil || !strings.Contains(out, "is done") || p.records.Requests[0].Receipt.Status != "done" {
		t.Fatalf("default console URL: %v %s %s", err, out, stderr)
	}
}
