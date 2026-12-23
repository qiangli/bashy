package circlechat

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const callLink = "https://meet.google.com/abc-defg-hij"

// The same native fixture executable doubles as the Calendar API boundary
// and the desktop opener. Neither process contacts the network.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case executable("fake-gws"), executable("fake-browser"):
		if err := recordInvocation(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func recordInvocation() error {
	f, err := os.OpenFile(os.Args[0]+".log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if filepath.Base(os.Args[0]) == executable("fake-browser") {
		// Log even a rejected argument so a hostile launch cannot go unseen.
		if _, err = fmt.Fprintln(f, strings.Join(os.Args[1:], "\t")); err != nil {
			return err
		}
		if len(os.Args) != 2 || os.Args[1] != callLink {
			return fmt.Errorf("expected the Meet link as one argument")
		}
		return nil
	}
	if len(os.Args) < 4 || strings.Join(os.Args[1:4], " ") != "calendar events insert" {
		return fmt.Errorf("expected Calendar insert")
	}
	fmt.Fprintln(f, "insert")
	if fileExists(os.Args[0] + ".hostile") {
		fmt.Print(`{"id":"evt2","hangoutLink":"https://meet.google.com.invalid/unsafe"}`)
		return nil
	}
	fmt.Printf(`{"id":"evt1","hangoutLink":%q}`, callLink)
	return nil
}

func (g *gate) googleMeetInvite(t *testing.T) {
	for name, script := range map[string]string{"google": "google.bsh", "meet-invite": "meet-invite/meet-invite.bsh"} {
		g.cli(t, "a", "commands", "add", name, "--set", "exec.0="+filepath.Join(g.bin, executable("bashy")),
			"--set", "exec.1=--bashsharp", "--set", "exec.2="+filepath.Join(g.root, "examples", "google", script))
	}
	api, browser := filepath.Join(g.bin, executable("fake-gws")), filepath.Join(g.bin, executable("fake-browser"))
	for _, path := range []string{api, browser} {
		copyFile(t, g, filepath.Join(g.bin, executable("circle-fixture")), path, 0755)
	}
	cred := filepath.Join(g.scratch, "fake.json")
	if err := os.WriteFile(cred, []byte(`{"type":"authorized_user","client_id":"fixture","client_secret":"fixture","refresh_token":"fixture"}`), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(who string, extra ...string) result {
		env := []string{"BASHY_AGENT=fixture-sender", "GWS_ACCOUNT=sender@example.invalid", "GWS_CREDENTIALS_FILE=" + cred, "GWS_BIN=" + api, "BROWSER=" + browser}
		return capture(g.command(g.ctx, "a", false, append(env, extra...), "meet-invite", who), nil)
	}
	check := func(tool, want string) {
		t.Helper()
		data, err := os.ReadFile(tool + ".log")
		if (err != nil && !(os.IsNotExist(err) && want == "")) || string(data) != want {
			g.fail(t, "expected %s calls %q, got %q (%v)", filepath.Base(tool), want, data, err)
		}
	}
	g.refused(t, "unknown recipient before Meet creation", run(g.owners["outsider"].ID), "recipient-unknown", "bashy contacts add")
	check(api, "")
	who := g.owners["b"].ID
	out := g.must(t, "create and invite", run(who))
	invite := decode[struct {
		OK, Opened bool
		Link       string
	}](t, g, "Google Meet invitation", out)
	if !invite.OK || !invite.Opened || invite.Link != callLink {
		g.fail(t, "unexpected invitation: %s", out)
	}
	check(api, "insert\n")
	check(browser, callLink+"\n")
	read := capture(g.command(g.ctx, "b", false, []string{"BASHY_AGENT=fixture-reader"}, "chat", "read", g.owners["a"].ID), nil)
	g.expectText(t, "second assistant reads the link", g.must(t, "read invitation", read), callLink, 1)

	headless := g.must(t, "invite without desktop", run(who, "GWS_NO_BROWSER=1"))
	if !strings.Contains(headless, callLink) || !strings.Contains(headless, `"opened":false`) {
		g.fail(t, "expected a link without a desktop: %s", headless)
	}
	check(api, "insert\ninsert\n")
	check(browser, callLink+"\n")

	if err := os.WriteFile(api+".hostile", nil, 0600); err != nil {
		t.Fatal(err)
	}
	g.refused(t, "reject hostile Meet link", run(who), "INVALID_MEET_LINK", "calendar-get")
	check(browser, callLink+"\n")
	if err := os.Remove(api + ".hostile"); err != nil {
		t.Fatal(err)
	}

	offline := g.repo + ".offline"
	if err := os.Rename(g.repo, offline); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(offline, g.repo); err != nil {
			t.Fatal(err)
		}
	}()
	g.refused(t, "delivery failure returns link and retry", run(who, "GWS_NO_BROWSER=1"), callLink, `"retry"`)
	check(api, strings.Repeat("insert\n", 4))
	check(browser, callLink+"\n")
}
