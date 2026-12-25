package main

import (
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Steward item opens through a one-time link (sprint 975): the tray reads
// the server's secret file and presents the secret in the header. No error
// repeats the secret.
func TestStewardOpenLink(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	const secret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	var shown string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shown = r.Header.Get(stewardTokenHeader)
		if r.Method != http.MethodPost || r.URL.Path != stewardLinkPath {
			http.NotFound(w, r)
			return
		}
		if shown != secret {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"url":"http://`+r.Host+`/steward/open?k=one"}`)
	}))
	t.Cleanup(srv.Close)
	page := "http://" + srv.Listener.Addr().String() + "/?app=steward"
	path := filepath.Join(home, "meet", "steward-window-"+portOf(srv)+".secret")

	// No secret file yet: the error says what starts the server, and no link.
	if _, link, err := stewardOpenLink(page); err == nil || link != "" || !strings.Contains(err.Error(), "bashy service enable meet") {
		t.Fatalf("no secret file: link %q, err %v", link, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, link, err := stewardOpenLink(page)
	if want := sha256.Sum256([]byte(secret)); err != nil || sum != want {
		t.Fatalf("digest of the secret: %x, %v", sum, err)
	}
	if want := "http://" + srv.Listener.Addr().String() + "/steward/open?k=one"; link != want {
		t.Fatalf("link = %q, want %q", link, want)
	}
	// The server refuses a secret that is not its own, and the tray says so
	// without repeating what it read.
	other := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	if err := os.WriteFile(path, []byte(other+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, link, err = stewardOpenLink(page)
	if err == nil || link != "" || strings.Contains(err.Error(), other) {
		t.Fatalf("a wrong secret: link %q, err %v", link, err)
	}
	// An address without a port names no file.
	if _, link, err := stewardOpenLink("http://meet.example/?app=steward"); err == nil || link != "" {
		t.Fatalf("no port: link %q, err %v", link, err)
	}
}

// The secret file is named after the server's port, under the bashy home.
func TestStewardSecretFileIsPerPort(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", "")
	if got, err := stewardSecretFile("8637"); err != nil || got != filepath.Join(home, ".bashy", "meet", "steward-window-8637.secret") {
		t.Fatalf("default home: %q, %v", got, err)
	}
	t.Setenv("BASHY_HOME", filepath.Join(home, "elsewhere"))
	if got, err := stewardSecretFile("9000"); err != nil || got != filepath.Join(home, "elsewhere", "meet", "steward-window-9000.secret") {
		t.Fatalf("BASHY_HOME: %q, %v", got, err)
	}
}

// The window does what the tray sends it: focus, or show one http(s) address
// without credentials. Anything else is ignored.
func TestWindowCommand(t *testing.T) {
	focused, navigated := 0, ""
	focus := func() { focused++ }
	navigate := func(target string) { navigated = target }
	for _, line := range []string{"", "open", "open file:///etc/passwd", "open javascript:alert(1)", "open http://user:pw@127.0.0.1:8637/", "open /relative", "focus all"} {
		windowCommand(line, focus, navigate)
	}
	if focused != 0 || navigated != "" {
		t.Fatalf("a line that names nothing ran: focused %d, navigated %q", focused, navigated)
	}
	windowCommand("focus", focus, navigate)
	windowCommand("open http://127.0.0.1:8637/steward/open?k=one", focus, navigate)
	if focused != 1 || navigated != "http://127.0.0.1:8637/steward/open?k=one" {
		t.Fatalf("focused %d, navigated %q", focused, navigated)
	}
}

func portOf(srv *httptest.Server) string {
	_, port, _ := strings.Cut(srv.Listener.Addr().String(), ":")
	return port
}
