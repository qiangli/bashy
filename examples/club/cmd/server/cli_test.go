package main

import (
	"encoding/json"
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
