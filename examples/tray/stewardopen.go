package main

// The Steward item opens the Steward app through a one-time link (sprint
// 975). The meet server makes a new secret at each start and keeps it in
// $BASHY_HOME/meet/steward-window-<port>.secret, the file `bashy steward
// window open` reads. This asks the server for one link, presenting the
// secret in a header, as that command does; opening the link sets the
// window's cookie. As for the hub gate, the tray is its own module and reads
// the file itself.

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	stewardTokenHeader = "X-Bashy-Steward-Token"
	stewardLinkPath    = "/api/steward/link"
	stewardOpenPrefix  = "/steward/open?"
)

// stewardClient follows no redirect: a link is spent by opening it, and that
// is the window's doing, never the tray's.
var stewardClient = &http.Client{
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// stewardOpenLink reads the server's secret and asks for one link. It returns
// the secret's digest too, so a later click can tell whether the server
// started again since: the secret is new at each start.
func stewardOpenLink(page string) (sum [32]byte, link string, err error) {
	u, err := url.Parse(page)
	if err != nil || u.Host == "" || u.Port() == "" {
		return sum, "", fmt.Errorf("%q is not the Steward app's address", page)
	}
	path, err := stewardSecretFile(u.Port())
	if err != nil {
		return sum, "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return sum, "", fmt.Errorf("no Steward window secret; the meet service writes it when it starts (bashy service enable meet): %w", err)
	}
	secret := strings.TrimSpace(string(b))
	req, err := http.NewRequest(http.MethodPost, "http://"+u.Host+stewardLinkPath, nil)
	if err != nil {
		return sum, "", err
	}
	req.Header.Set(stewardTokenHeader, secret)
	resp, err := stewardClient.Do(req)
	if err != nil {
		return sum, "", fmt.Errorf("no meet server on %s: %w", u.Host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return sum, "", fmt.Errorf("the meet server on %s gave no Steward window link: %s", u.Host, resp.Status)
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out); err != nil || !strings.HasPrefix(out.URL, "http://"+u.Host+stewardOpenPrefix) {
		return sum, "", fmt.Errorf("the meet server on %s answered no Steward window link", u.Host)
	}
	return sha256.Sum256([]byte(secret)), out.URL, nil
}

// stewardSecretFile is the meet server's secret for its listener on port: one
// file per port, as the server writes them.
func stewardSecretFile(port string) (string, error) {
	home, err := bashyHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "meet", "steward-window-"+port+".secret"), nil
}
