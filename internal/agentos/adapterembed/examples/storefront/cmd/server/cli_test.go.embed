package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cli runs ../../storefront.bsh, the bashy storefront command, against shop.
func cli(t *testing.T, shop, stdin string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run storefront.bsh")
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../storefront.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "STOREFRONT_URL="+shop, "STOREFRONT_STAFF_PASSCODE=", "BASHY_HINTS=off")
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.String(), errOut.String(), err
}

// TestCLIEveryOperation covers the staff verbs and booking. Pickup orders
// from agents go through bashy apps order, which examples/apps tests.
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
	s, err := openShop(assets, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.handler())
	defer srv.Close()

	if out, _, err := cli(t, srv.URL, "", "catalog"); err != nil || !strings.Contains(out, `"booking_url"`) {
		t.Fatalf("catalog: %v %s", err, out)
	}
	monday := time.Now().AddDate(0, 0, 7)
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, 1)
	}
	day := monday.Format(time.DateOnly)
	book := []string{"book", "--date", day, "--name", "Agent & Co", "--contact", "a@example.test"}
	for range 2 {
		if out, stderr, err := cli(t, srv.URL, "", book...); err != nil || !strings.Contains(out, "Visit booked") {
			t.Fatalf("book: %v %s %s", err, out, stderr)
		}
	}
	if len(s.records.Bookings) != 1 || s.records.Bookings[0].Name != "Agent & Co" {
		t.Fatalf("bookings: %+v", s.records.Bookings)
	}
	saved, _ := filepath.Glob(filepath.Join(cliHome, "apps", "orders", "*.json"))
	if len(saved) != 1 {
		t.Fatalf("kept bookings: %v", saved)
	}
	kept(t, strings.TrimSuffix(filepath.Base(saved[0]), ".json"), "open")
	if _, stderr, err := cli(t, srv.URL, "", "book", "--date", "2000-01-03", "--name", "A", "--contact", "b"); err == nil || !strings.Contains(stderr, "upcoming day") {
		t.Fatalf("past booking: %v %s", err, stderr)
	}

	request(srv.Config.Handler, "POST", "/order", url.Values{"name": {"Walk-in"}, "contact": {"w@example.test"}, "qty_planter": {"1"}}, false)
	id := s.records.Orders[0].Receipt.ID
	if _, stderr, err := cli(t, srv.URL, "", "orders"); err == nil || !strings.Contains(stderr, "--passcode-stdin") {
		t.Fatalf("orders without passcode: %v %s", err, stderr)
	}
	if out, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "orders"); err != nil || !strings.Contains(out, id) || !strings.Contains(out, "$18.00") {
		t.Fatalf("orders: %v %s", err, out)
	}
	if out, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "bookings", "--json"); err != nil || !strings.Contains(out, day) {
		t.Fatalf("bookings: %v %s", err, out)
	}
	if _, _, err := cli(t, srv.URL, "test-passcode\n", "--passcode-stdin", "close", id); err != nil || s.records.Orders[0].Receipt.Status != "closed" {
		t.Fatalf("close a browser order: %v %+v", err, s.records.Orders[0].Receipt)
	}
}
