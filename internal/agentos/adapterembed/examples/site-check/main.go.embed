package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	proofPath = "/.well-known/bashy-site-check.txt"
	usage     = "Usage: site-check {token|verify|passive|scan} SITE; site-check report ID"
)

type checker struct {
	dir      string
	client   *http.Client
	interval time.Duration
}

func main() {
	dir := os.Getenv("BASHY_SITE_CHECK_DIR")
	if dir == "" {
		base := os.Getenv("BASHY_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				fmt.Fprintln(os.Stderr, "site-check: set BASHY_SITE_CHECK_DIR to a private writable directory")
				os.Exit(1)
			}
			base = filepath.Join(home, ".bashy")
		}
		dir = filepath.Join(base, "site-check")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	c := checker{dir, &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, time.Second}
	if err := c.run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "site-check:", err)
		os.Exit(1)
	}
}

func origin(site string) (string, error) {
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" ||
		u.ForceQuery || strings.Contains(site, "#") || (u.Path != "" && u.Path != "/") {
		return "", errors.New("provide a site origin such as https://example.org")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return "", errors.New("use an HTTPS origin or a loopback IP for local HTTP checks")
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" && u.Port() == "443" {
		host = strings.TrimSuffix(host, ":443")
	}
	return u.Scheme + "://" + host, nil
}

func randomID() string {
	var id [32]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func (c checker) save(path, content string) error {
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return fmt.Errorf("set BASHY_SITE_CHECK_DIR to a private writable directory: %w", err)
	}
	tmp, err := os.CreateTemp(c.dir, ".site-check-*")
	if err == nil {
		defer os.Remove(tmp.Name())
		_, writeErr := io.WriteString(tmp, content)
		err = errors.Join(writeErr, tmp.Close())
		if err == nil {
			err = os.Rename(tmp.Name(), path)
		}
	}
	if err != nil {
		return fmt.Errorf("check write access to BASHY_SITE_CHECK_DIR: %w", err)
	}
	return nil
}

func (c checker) verify(site, path string) error {
	token, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("ownership unverified, run site-check token %s and publish its token: %w", site, err)
	}
	resp, err := c.client.Get(site + proofPath)
	if err == nil {
		defer resp.Body.Close()
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1025))
		if readErr == nil && resp.StatusCode == http.StatusOK && len(body) <= 1024 &&
			len(token) == 64 && subtle.ConstantTimeCompare([]byte(strings.TrimSpace(string(body))), token) == 1 {
			return nil
		}
		err = fmt.Errorf("ownership endpoint returned HTTP %d without matching proof", resp.StatusCode)
	}
	return fmt.Errorf("publish the exact token at %s%s with HTTP 200 and rerun site-check verify: %w", site, proofPath, err)
}

func (c checker) run(args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	if len(args) != 2 {
		return errors.New(usage)
	}
	switch args[0] {
	case "report":
		id, err := hex.DecodeString(args[1])
		if err != nil || len(id) != 32 || hex.EncodeToString(id) != args[1] {
			return errors.New("provide the report ID printed by site-check passive")
		}
		report, err := os.Open(filepath.Join(c.dir, args[1]+".md"))
		if err != nil {
			return fmt.Errorf("use a report ID from this BASHY_SITE_CHECK_DIR or run site-check passive: %w", err)
		}
		defer report.Close()
		_, err = io.Copy(out, report)
		return err
	case "token", "verify", "scan", "passive":
	default:
		return errors.New(usage)
	}
	site, err := origin(args[1])
	if err != nil {
		return err
	}
	key := sha256.Sum256([]byte(site))
	path := filepath.Join(c.dir, fmt.Sprintf("ownership-%x", key))
	switch args[0] {
	case "token":
		token := randomID()
		if err := c.save(path, token); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Serve this token at %s%s as text/plain:\n%s\n", site, proofPath, token)
	case "verify", "scan":
		if err := c.verify(site, path); err != nil {
			return err
		}
		if args[0] == "scan" {
			return fmt.Errorf("ownership verified for %s. Active scanners are unavailable. Run site-check passive %s for the configuration report", site, site)
		}
		_, err = fmt.Fprintf(out, "Ownership verified for %s\n", site)
	case "passive":
		id := randomID()
		if err := c.save(filepath.Join(c.dir, id+".md"), c.passive(site)); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, id)
	}
	return err
}
