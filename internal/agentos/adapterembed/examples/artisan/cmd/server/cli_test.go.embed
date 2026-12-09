package main

import (
	"encoding/json"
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
