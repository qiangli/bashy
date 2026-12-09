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
