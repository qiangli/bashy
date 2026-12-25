package agentos

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/meet"
)

// standaloneMeet listens the server `bashy meet serve` runs, on a private
// bashy home, and names the port for the opener.
func standaloneMeet(t *testing.T) *httptest.Server {
	t.Helper()
	t.Setenv("BASHY_HOME", t.TempDir())
	hermeticStewardEnv(t)
	door, handler, err := meet.NewStandaloneServer(t.Context(), meet.MountOptions{})
	if err != nil {
		t.Fatalf("standalone meet: %v", err)
	}
	ts := httptest.NewServer(handler)
	t.Cleanup(func() { ts.Close(); door.Close() })
	if err := door.Announce(ts.Listener.Addr().(*net.TCPAddr).Port); err != nil {
		t.Fatalf("announce: %v", err)
	}
	t.Setenv("BASHY_MEET_ADDR", ts.Listener.Addr().String())
	return ts
}

// A plain terminal, not an agent session: the vendor tool markers of the
// shell the tests run in do not reach the verb.
func plainTerminal(t *testing.T) {
	t.Helper()
	t.Setenv("BASHY_AGENTIC", "")
	old := weavecli.DetectTool
	weavecli.DetectTool = func() (string, bool) { return "", false }
	t.Cleanup(func() { weavecli.DetectTool = old })
}

// The opener (Sprint 975): `bashy steward window open` reads the secret file,
// presents it, and prints one link that opens the window. The secret itself
// is printed by no path.
func TestStewardWindowOpenPrintsLink(t *testing.T) {
	plainTerminal(t)
	ts := standaloneMeet(t)
	port := ts.Listener.Addr().(*net.TCPAddr).Port
	path, err := meet.StewardSecretFile(port)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the server wrote no secret file: %v", err)
	}

	var out bytes.Buffer
	cmd := newStewardWindowCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"open"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("steward window open: %v %s", err, out.String())
	}
	link := strings.TrimSpace(out.String())
	if strings.Contains(out.String(), strings.TrimSpace(string(secret))) {
		t.Fatalf("steward window open printed the secret: %s", out.String())
	}
	u, err := url.Parse(link)
	if err != nil || u.Path != meet.StewardOpenPath || u.Host != ts.Listener.Addr().String() || u.RawQuery == "" {
		t.Fatalf("steward window open printed %q, want one link to this server (%v)", link, err)
	}

	// The link opens the window: the cookie is set and the door answers.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/?app=steward" {
		t.Fatalf("the printed link: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	var window *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == meet.StewardCookie {
			window = c
		}
	}
	if window == nil {
		t.Fatalf("the printed link set no %s cookie", meet.StewardCookie)
	}
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/rooms", nil)
	req.AddCookie(&http.Cookie{Name: meet.StewardCookie, Value: window.Value})
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("behind the printed link: %d", resp.StatusCode)
	}
}

// The window is the person's: an agent session opens it by no verb.
func TestStewardWindowOpenRefusesAgentSession(t *testing.T) {
	standaloneMeet(t)
	t.Setenv("BASHY_AGENTIC", "1")
	var out bytes.Buffer
	cmd := newStewardWindowCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"open"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "agent session") {
		t.Fatalf("agent session: err = %v, want a refusal", err)
	}
	if strings.Contains(out.String(), meet.StewardOpenPath) {
		t.Errorf("the refusal printed a link: %s", out.String())
	}
}

// With no server writing the secret, the verb says what to do and prints no
// link.
func TestStewardWindowOpenNamesTheMissingServer(t *testing.T) {
	plainTerminal(t)
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_MEET_ADDR", "127.0.0.1:1")
	var out bytes.Buffer
	cmd := newStewardWindowCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"open"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "bashy service enable meet") {
		t.Fatalf("no server: err = %v, want one that names the fix", err)
	}
	if strings.Contains(out.String(), meet.StewardOpenPath) {
		t.Errorf("no server, and still a link: %s", out.String())
	}
}
