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

// cli runs ../../club.bsh, the bashy club command, against url. A non-empty
// passcode goes on standard input, as an MCP caller passes it.
func cli(t *testing.T, url, passcode string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run club.bsh")
	}
	if passcode != "" {
		args = append([]string{"--passcode-stdin"}, args...)
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../club.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "CLUB_URL="+url, "CLUB_PASSCODE=", "CLUB_CONTACT=", "BASHY_HINTS=off")
	cmd.Stdin = strings.NewReader(passcode + "\n")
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
	c, err := openClub(assets, t.TempDir(), "test-passcode", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(c.handler())
	defer srv.Close()
	run := func(passcode string, args ...string) string {
		t.Helper()
		out, stderr, err := cli(t, srv.URL, passcode, args...)
		if err != nil {
			t.Fatalf("%v: %v %s %s", args, err, out, stderr)
		}
		return out
	}
	pc := "test-passcode"

	if out := run("", "show"); !strings.Contains(out, "Riverside Morning Runners") || !strings.Contains(out, "20 spots left") {
		t.Fatalf("show: %s", out)
	}
	run(pc, "event", "add", "Stretch & coffee", "--date", "2030-01-09", "--time", "18:00", "--place", "Boathouse", "--capacity", "1", "--note", "Mats provided")
	if out := run(pc, "event", "add", "Stretch & coffee", "--date", "2030-01-09", "--time", "18:00", "--capacity", "1"); !strings.Contains(out, "Already there") || len(c.records.Events) != 2 {
		t.Fatalf("repeated add: %s", out)
	}
	stretch := c.records.Events[1].ID
	if out := run("", "events"); !strings.Contains(out, stretch+"\t2030-01-09\t18:00\tStretch & coffee\tBoathouse\t0\t1") {
		t.Fatalf("events: %q", out)
	}
	if _, stderr, err := cli(t, srv.URL, "", "rsvp", stretch, "--contact", "ana@example.test"); err == nil || !strings.Contains(stderr, "Join first") {
		t.Fatalf("rsvp before joining: %v %s", err, stderr)
	}
	run("", "join", "--name", "Ana", "--contact", "ana@example.test")
	run("", "join", "--name", "Ben", "--contact", "ben@example.test")
	out := run("", "rsvp", stretch, "--contact", "ana@example.test")
	var rec receipt
	if json.Unmarshal([]byte(out), &rec) != nil || rec.Kind != "rsvp" || rec.Status != "going" || rec.Slot != "2030-01-09 18:00" {
		t.Fatalf("rsvp: %s", out)
	}
	kept(t, rec.ID, "going")
	if _, stderr, err := cli(t, srv.URL, "", "rsvp", stretch, "--contact", "ben@example.test"); err == nil || !strings.Contains(stderr, "full") {
		t.Fatalf("full: %v %s", err, stderr)
	}
	run("", "rsvp", stretch, "--cancel", "--contact", "ana@example.test")
	kept(t, rec.ID, "cancelled")
	run("", "rsvp", stretch, "--contact", "ben@example.test")

	if _, stderr, err := cli(t, srv.URL, "", "organizer"); err == nil || !strings.Contains(stderr, "--passcode-stdin") {
		t.Fatalf("organizer without passcode: %v %s", err, stderr)
	}
	if _, stderr, err := cli(t, srv.URL, "wrong", "organizer"); err == nil || !strings.Contains(stderr, "passcode") {
		t.Fatalf("organizer with a wrong passcode: %v %s", err, stderr)
	}
	if out := run(pc, "organizer"); !strings.Contains(out, "1 going: Ben <ben@example.test>") || !strings.Contains(out, "Ana <ana@example.test>") {
		t.Fatalf("organizer: %s", out)
	}
	run(pc, "announcement", "add", "New route along the river")
	if out := run("", "show"); !strings.Contains(out, "New route along the river") {
		t.Fatalf("news: %s", out)
	}
	run(pc, "announcement", "remove", c.records.Announcements[0].ID)
	run(pc, "member", "add", "--name", "Cleo", "--contact", "cleo@example.test")
	var ana string
	for _, m := range c.records.Members {
		if m.Name == "Ana" {
			ana = m.ID
		}
	}
	run(pc, "member", "remove", ana)
	run(pc, "event", "remove", stretch)
	if _, stderr, err := cli(t, srv.URL, pc, "event", "remove", stretch); err == nil || !strings.Contains(stderr, "bashy club organizer") {
		t.Fatalf("remove twice: %v %s", err, stderr)
	}
	if out := run(pc, "organizer", "--json"); !strings.Contains(out, `"dhnt.club.organizer/v1"`) {
		t.Fatalf("organizer json: %s", out)
	}
	if len(c.records.Members) != 2 || len(c.records.Events) != 1 || len(c.records.Announcements) != 0 || len(c.records.RSVPs) != 0 {
		t.Fatalf("final records: %+v", c.records)
	}
}

// cliEnv runs club.bsh with extra environment and no CLUB_URL default.
func cliEnv(t *testing.T, env []string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run club.bsh")
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../club.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), append([]string{"BASHY_HOME=" + cliHome, "CLUB_URL=", "CLUB_PASSCODE=", "CLUB_CONTACT=", "BASHY_HINTS=off"}, env...)...)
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
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/club")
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
// visitor is refused with the reason, a dormant admin is told the wish
// that activates it, and update, list and visitor options work.
func TestCLIFacets(t *testing.T) {
	cliHome = t.TempDir()
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	c, err := openClub(assets, t.TempDir(), "", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	who, groups := "owner", ""
	srv := httptest.NewServer(consoleStandIn(c.handler(), func() (string, string) { return who, groups }))
	defer srv.Close()
	at := []string{"--url", srv.URL + "/club"}
	run := func(args ...string) string {
		t.Helper()
		out, stderr, err := cliEnv(t, nil, append(args, at...)...)
		if err != nil {
			t.Fatalf("%s %v: %v %s %s", who, args, err, out, stderr)
		}
		return out
	}

	run("event", "add", "Picnic", "--date", "2030-01-12", "--capacity", "1", "--id", "picnic")
	run("event", "update", "picnic", "--title", "Park picnic", "--capacity", "2")
	run("announcement", "add", "Bring a blanket", "--id", "blanket")
	run("announcement", "update", "blanket", "Bring a blanket and water")
	if out := run("show"); !strings.Contains(out, "Park picnic") || !strings.Contains(out, "2 spots left") || !strings.Contains(out, "and water") {
		t.Fatalf("owner show: %s", out)
	}
	who = "visitor"
	run("join", "--name", "Ana", "--contact", "ana@example.test")
	if out := run("list", "events"); !strings.Contains(out, "Park picnic") {
		t.Fatalf("visitor list events: %s", out)
	}
	if _, stderr, err := cliEnv(t, nil, append([]string{"list", "members"}, at...)...); err == nil || !strings.Contains(stderr, "As visitor you cannot read members") {
		t.Fatalf("visitor list members: %v %s", err, stderr)
	}
	if _, stderr, err := cliEnv(t, nil, append([]string{"event", "remove", "picnic"}, at...)...); err == nil || !strings.Contains(stderr, "As visitor you cannot delete events") {
		t.Fatalf("visitor remove event: %v %s", err, stderr)
	}
	who, groups = "member", "admin"
	if _, stderr, err := cliEnv(t, nil, append([]string{"event", "add", "Bake sale", "--date", "2030-01-13"}, at...)...); err == nil || !strings.Contains(stderr, "bashy shape wish club") {
		t.Fatalf("dormant admin add event: %v %s", err, stderr)
	}
	who, groups = "visitor", ""
	if out := run("options"); !strings.Contains(out, "open\tOnly events with spots left") {
		t.Fatalf("options: %s", out)
	}
	run("options", "set", "week")
	who = "owner"
	run("event", "add", "Far away", "--date", "2030-03-01", "--id", "far")
	who = "visitor"
	if out := run("events"); strings.Contains(out, "Far away") || !strings.Contains(out, "Park picnic") {
		t.Fatalf("events with the week option: %s", out)
	}
	run("options", "clear")
	if out := run("events"); !strings.Contains(out, "Far away") {
		t.Fatalf("events after clearing options: %s", out)
	}

	// With the club registered, the command finds the console's copy by
	// itself. An installed bashy older than the facet console cannot
	// register this starter (shaped.json server.data); then only this part
	// is skipped.
	src := t.TempDir()
	if out, err := exec.Command("cp", "-R", "../../.", src).CombinedOutput(); err != nil {
		t.Fatalf("copy starter: %v %s", err, out)
	}
	reg := exec.Command("bashy", "app", "add", "club", "--type", "shaped", "--source", src)
	reg.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "BASHY_HINTS=off")
	if out, err := reg.CombinedOutput(); err != nil {
		t.Logf("default console URL not checked: bashy app add refused the starter (%v): %s", err, out)
		return
	}
	who = "owner"
	out, stderr, err := cliEnv(t, []string{"BASHY_CONSOLE_URL=" + srv.URL}, "announcement", "add", "Found by default")
	if err != nil || !strings.Contains(out, "Announced") {
		t.Fatalf("default console URL: %v %s %s", err, out, stderr)
	}
}

// TestCLIUnknownOption: an option the owner does not offer is refused with
// the server's reason, and nothing is kept.
func TestCLIUnknownOption(t *testing.T) {
	cliHome = t.TempDir()
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	c, err := openClub(assets, t.TempDir(), "", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(consoleStandIn(c.handler(), func() (string, string) { return "visitor", "" }))
	defer srv.Close()
	_, stderr, err := cliEnv(t, nil, "options", "set", "cheap", "--url", srv.URL+"/club")
	if err == nil || !strings.Contains(stderr, "open, week") {
		t.Fatalf("unknown option: %v %s", err, stderr)
	}
	if _, err := os.Stat(filepath.Join(cliHome, "apps", "prefs", "club.json")); !os.IsNotExist(err) {
		t.Fatalf("unknown option was kept: %v", err)
	}
}
