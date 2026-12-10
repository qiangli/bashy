package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOwnershipGate(t *testing.T) {
	var token string
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch r.URL.Path {
		case proofPath:
			if token == "" {
				http.Redirect(w, r, "/other", http.StatusFound)
				return
			}
			fmt.Fprintln(w, token)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := checker{dir: t.TempDir(), client: client}
	var out bytes.Buffer
	run := func(verb string) error {
		out.Reset()
		return c.run([]string{verb, server.URL}, &out)
	}
	if err := run("scan"); err == nil || !strings.Contains(err.Error(), "run site-check token") || requests != 0 {
		t.Fatalf("scan without token: %v, %d requests", err, requests)
	}
	if err := run("token"); err != nil {
		t.Fatal(err)
	}
	issued := strings.Fields(out.String())
	if err := run("scan"); err == nil || !strings.Contains(err.Error(), "publish the exact token") || requests != 1 {
		t.Fatalf("scan with redirected proof: %v, %d requests", err, requests)
	}
	token = issued[len(issued)-1]
	if err := run("verify"); err != nil || !strings.Contains(out.String(), "Ownership verified") {
		t.Fatalf("verify: %v, %s", err, &out)
	}
	if err := run("scan"); err == nil || !strings.Contains(err.Error(), "ownership verified") || requests != 3 {
		t.Fatalf("scan with live proof: %v, %d requests", err, requests)
	}
	token = "removed"
	if err := run("scan"); err == nil || !strings.Contains(err.Error(), "publish the exact token") {
		t.Fatalf("scan after proof removal: %v", err)
	}
}

func TestPassive(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
		}
		switch r.URL.Path {
		case "/":
			w.Header().Set("X-Content-Type-Options", "nosniff")
		case "/robots.txt":
			fmt.Fprintln(w, "User-agent: *")
		case "/agents.txt":
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer server.Close()
	c := checker{dir: t.TempDir(), client: server.Client()}
	var out bytes.Buffer
	if err := c.run([]string{"passive", server.URL}, &out); err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(out.String())
	out.Reset()
	if err := c.run([]string{"report", id}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Low", "TLS", "Strict-Transport-Security", "Content-Security-Policy", "/robots.txt", "/agents.txt", "404"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report missing %q", want)
		}
	}
	if strings.Contains(out.String(), "X-Content-Type-Options") {
		t.Errorf("report flagged a correct header")
	}
}
