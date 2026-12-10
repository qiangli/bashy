package main

import (
	"encoding/json"
	"net/http"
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

// cliEnv runs storefront.bsh with extra environment and no STOREFRONT_URL.
func cliEnv(t *testing.T, env []string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run storefront.bsh")
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../storefront.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), append([]string{"BASHY_HOME=" + cliHome, "STOREFRONT_URL=", "STOREFRONT_STAFF_PASSCODE=", "BASHY_HINTS=off"}, env...)...)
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
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/storefront")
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
// visitor is refused with the reason, a dormant clerk is told the wish
// that activates it, and list, today and visitor options work.
func TestCLIFacets(t *testing.T) {
	cliHome = t.TempDir()
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	s, err := openShop(assets, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	who, groups := "visitor", ""
	srv := httptest.NewServer(consoleStandIn(s.handler(), func() (string, string) { return who, groups }))
	defer srv.Close()
	at := []string{"--url", srv.URL + "/storefront"}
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

	day := nextMonday()
	run("book", "--date", day, "--name", "Ben", "--contact", "ben@example.test")
	as(s.handler(), "visitor", "", "POST", "/api/orders", lampOrder)
	if out := run("today"); out != "3 items in stock\tbashy storefront catalog\n" {
		t.Fatalf("visitor today: %q", out)
	}
	refused("As visitor you cannot read orders", "list", "orders")
	refused("As visitor you cannot read orders", "orders")
	who, groups = "member", "clerk"
	refused(`bashy shape wish storefront "Activate the storefront's clerk facet`, "list", "orders")

	who, groups = "owner", ""
	if out := run("today", "--json"); !strings.Contains(out, `"facet":"owner"`) || !strings.Contains(out, "1 open order") || !strings.Contains(out, "1 upcoming visit") {
		t.Fatalf("owner today: %s", out)
	}
	if out := run("list", "bookings"); !strings.Contains(out, bookingID("ben@example.test", day)) {
		t.Fatalf("owner list bookings: %s", out)
	}
	id := strings.Repeat("ab", 32)
	if out := run("list", "orders", "--json"); !strings.Contains(out, id) {
		t.Fatalf("owner list orders: %s", out)
	}
	run("close", id)
	if out := run("orders"); !strings.Contains(out, id+"\tclosed") {
		t.Fatalf("owner orders after close: %s", out)
	}

	who = "visitor"
	if out := run("options"); !strings.Contains(out, "in_stock\tOnly items in stock") {
		t.Fatalf("options: %s", out)
	}
	refused("offers in_stock", "options", "set", "cheap")
	run("options", "set", "in_stock")
	as(s.handler(), "visitor", "", "POST", "/api/orders", "id="+strings.Repeat("cd", 32)+"&name=Cy&contact=c%40example.test&qty_lamp=1&max_cents=2400")
	if out := run("catalog"); strings.Contains(out, "Desk lamp") || !strings.Contains(out, "Woven basket") {
		t.Fatalf("catalog with the in_stock option: %s", out)
	}
	run("options", "clear")
	if out := run("catalog"); !strings.Contains(out, "Desk lamp") {
		t.Fatalf("catalog after clearing options: %s", out)
	}

	// With the shop registered, the command finds the console's copy by
	// itself. An installed bashy older than the facet console cannot
	// register this starter (shaped.json server.data); then only this part
	// is skipped.
	src := t.TempDir()
	if out, err := exec.Command("cp", "-R", "../../.", src).CombinedOutput(); err != nil {
		t.Fatalf("copy starter: %v %s", err, out)
	}
	reg := exec.Command("bashy", "app", "add", "storefront", "--type", "shaped", "--source", src)
	reg.Env = append(os.Environ(), "BASHY_HOME="+cliHome, "BASHY_HINTS=off")
	if out, err := reg.CombinedOutput(); err != nil {
		t.Logf("default console URL not checked: bashy app add refused the starter (%v): %s", err, out)
		return
	}
	who = "owner"
	out, stderr, err := cliEnv(t, []string{"BASHY_CONSOLE_URL=" + srv.URL}, "today")
	if err != nil || !strings.Contains(out, "open order") {
		t.Fatalf("default console URL: %v %s %s", err, out, stderr)
	}
}
