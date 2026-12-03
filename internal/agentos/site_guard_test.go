package agentos

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func ip4(a, b, c, d byte) net.IP { return net.IPv4(a, b, c, d) }

func fakeResolver(t *testing.T, mapping map[string][]net.IP) {
	t.Helper()
	prev := siteResolveIP
	siteResolveIP = func(_ context.Context, host string) ([]net.IP, error) {
		if ips, ok := mapping[host]; ok {
			return ips, nil
		}
		return nil, fmt.Errorf("no such host: %s", host)
	}
	t.Cleanup(func() { siteResolveIP = prev })
	prevAllow := siteAllowPrivate
	siteAllowPrivate = false
	t.Cleanup(func() { siteAllowPrivate = prevAllow })
}

func dialTo(t *testing.T, srv *httptest.Server, counter *atomic.Int32) {
	t.Helper()
	prev := siteDialContext
	siteDialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		if counter != nil {
			counter.Add(1)
		}
		addr := strings.TrimPrefix(srv.URL, "http://")
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	t.Cleanup(func() { siteDialContext = prev })
}

func TestSiteGuardRefusesPrivateClasses(t *testing.T) {
	cases := []struct{ name, host, ip, reason string }{
		{"private10", "a.example", ip4(10, 0, 0, 5).String(), "private address"},
		{"private192", "b.example", ip4(192, 168, 1, 10).String(), "private address"},
		{"private172", "c.example", ip4(172, 16, 0, 9).String(), "private address"},
		{"cgnat", "d.example", ip4(100, 64, 0, 1).String(), "private address"},
		{"loopback4", "e.example", ip4(127, 0, 0, 1).String(), "loopback address"},
		{"loopback6", "f.example", "::1", "loopback address"},
		{"linklocal", "g.example", ip4(169, 254, 10, 20).String(), "link-local address"},
		{"linklocal6", "h.example", "fe80::1", "link-local address"},
		{"metadata", "i.example", ip4(169, 254, 169, 254).String(), "metadata address"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeResolver(t, map[string][]net.IP{tc.host: {net.ParseIP(tc.ip)}})
			var dials atomic.Int32
			prev := siteDialContext
			siteDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				dials.Add(1)
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			}
			t.Cleanup(func() { siteDialContext = prev })
			u, _ := url.Parse("http://" + tc.host + "/guide")
			_, err := discoverSite(context.Background(), newSiteHTTPClient(nil), u)
			if err == nil || !strings.Contains(err.Error(), tc.reason) || !strings.Contains(err.Error(), tc.ip) {
				t.Fatalf("expected %s refusal, got %v", tc.reason, err)
			}
			if dials.Load() != 0 {
				t.Fatalf("dial attempted %d times for refused address", dials.Load())
			}
		})
	}
	// Literal IPs need no resolver.
	t.Run("literal-metadata", func(t *testing.T) {
		fakeResolver(t, map[string][]net.IP{})
		u, _ := url.Parse("http://" + ip4(169, 254, 169, 254).String() + "/latest/meta-data/")
		_, err := discoverSite(context.Background(), newSiteHTTPClient(nil), u)
		if err == nil || !strings.Contains(err.Error(), "metadata address") {
			t.Fatalf("literal metadata: %v", err)
		}
	})
}

func TestSiteGuardRedirectToPrivateRefused(t *testing.T) {
	targets := []struct{ name, location, reason string }{
		{"loopback", "http://" + ip4(127, 0, 0, 1).String() + ":1/private", "loopback address"},
		{"private", "http://" + ip4(10, 1, 2, 3).String() + "/private", "private address"},
		{"linklocal", "http://" + ip4(169, 254, 9, 9).String() + "/private", "link-local address"},
		{"metadata", "http://" + ip4(169, 254, 169, 254).String() + "/latest", "metadata address"},
		{"private-host", "http://evil.example/private", "private address"},
	}
	for _, tc := range targets {
		t.Run(tc.name, func(t *testing.T) {
			var privateHits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// The private target would be this same server if dialed
				// through the override; counting /private proves contact.
				if r.URL.Path == "/private" || r.URL.Path == "/latest" {
					privateHits.Add(1)
				}
				http.Redirect(w, r, tc.location, http.StatusFound)
			}))
			defer srv.Close()
			fakeResolver(t, map[string][]net.IP{
				"public.example": {ip4(93, 184, 216, 34)},
				"evil.example":   {ip4(192, 168, 0, 44)},
			})
			dialTo(t, srv, nil)
			u, _ := url.Parse("http://public.example/start")
			_, err := discoverSite(context.Background(), newSiteHTTPClient(nil), u)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("redirect to %s: expected %s refusal, got %v", tc.location, tc.reason, err)
			}
			if privateHits.Load() != 0 {
				t.Fatalf("private redirect target was contacted %d times", privateHits.Load())
			}
		})
	}
}

func TestSiteGuardAllowPrivateEscapeHatch(t *testing.T) {
	run := func(args ...string) (string, error) {
		root := newSiteCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(io.Discard)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agents.txt" {
			fmt.Fprintf(w, "site: /\n\n%s", fixtureAgentBlock)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	// Allowed with the flag: printed line names what was allowed and an
	// audit record is written.
	for _, tc := range []struct{ name, host, ip, reason string }{
		{"private", "internal.example", ip4(10, 0, 0, 8).String(), "private address"},
		{"loopback", "local.example", ip4(127, 0, 0, 1).String(), "loopback address"},
		{"linklocal", "lan.example", ip4(169, 254, 10, 20).String(), "link-local address"},
	} {
		t.Run("allowed-"+tc.name, func(t *testing.T) {
			auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
			t.Setenv("BASHY_AUDIT", auditPath)
			fakeResolver(t, map[string][]net.IP{tc.host: {net.ParseIP(tc.ip)}})
			dialTo(t, srv, nil)
			out, err := run("explore", "--allow-private", "http://"+tc.host+"/")
			if err != nil || !strings.Contains(out, "Read these site instructions") {
				t.Fatalf("explore --allow-private: out=%q err=%v", out, err)
			}
			want := "--allow-private allowed " + tc.reason + " " + tc.ip
			if !strings.Contains(out, want) {
				t.Fatalf("printed line missing %q in %q", want, out)
			}
			data, err := os.ReadFile(auditPath)
			if err != nil || !strings.Contains(string(data), "site.allow-private") || !strings.Contains(string(data), tc.ip) {
				t.Fatalf("audit record: data=%q err=%v", data, err)
			}
		})
	}

	// Attach with the flag gets past the guard (later skill admission
	// may fail on the fake host, but the allowed line and audit land).
	t.Run("allowed-attach", func(t *testing.T) {
		auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
		t.Setenv("BASHY_AUDIT", auditPath)
		fakeResolver(t, map[string][]net.IP{"internal.example": {ip4(10, 0, 0, 8)}})
		dialTo(t, srv, nil)
		out, _ := run("attach", "--allow-private", "--dry-run", "http://internal.example/guide")
		if !strings.Contains(out, "--allow-private allowed private address 10.0.0.8") {
			t.Fatalf("attach printed line missing in %q", out)
		}
		data, err := os.ReadFile(auditPath)
		if err != nil || !strings.Contains(string(data), "site.allow-private") {
			t.Fatalf("attach audit record: data=%q err=%v", data, err)
		}
	})

	// Metadata stays refused even with the flag, with no allowed line.
	t.Run("metadata-refused-with-flag", func(t *testing.T) {
		auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
		t.Setenv("BASHY_AUDIT", auditPath)
		fakeResolver(t, map[string][]net.IP{"meta.example": {ip4(169, 254, 169, 254)}})
		for _, verb := range []string{"explore", "attach"} {
			out, err := run(verb, "--allow-private", "http://meta.example/latest")
			if err == nil || !strings.Contains(err.Error(), "metadata address") {
				t.Fatalf("%s --allow-private metadata: out=%q err=%v", verb, out, err)
			}
			if strings.Contains(out, "--allow-private allowed") {
				t.Fatalf("%s printed allowed line for metadata: %q", verb, out)
			}
		}
		if data, _ := os.ReadFile(auditPath); strings.Contains(string(data), "site.allow-private") {
			t.Fatalf("audit record written for refused metadata: %q", data)
		}
	})
}

func TestSiteGuardRedirectCap(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "/loop", http.StatusFound)
	}))
	defer srv.Close()
	fakeResolver(t, map[string][]net.IP{"public.example": {ip4(93, 184, 216, 34)}})
	dialTo(t, srv, nil)
	u, _ := url.Parse("http://public.example/loop")
	_, err := siteGet(context.Background(), newSiteHTTPClient(nil), u, "text/plain")
	if err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Fatalf("redirect cap: %v", err)
	}
	if hits.Load() > maxSiteRedirects+2 {
		t.Fatalf("redirect cap allowed %d requests", hits.Load())
	}
}

func TestSiteGuardOversizeAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			time.Sleep(300 * time.Millisecond)
			fmt.Fprint(w, "slow")
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("x", (4<<20)+10))
	}))
	defer srv.Close()
	fakeResolver(t, map[string][]net.IP{"public.example": {ip4(93, 184, 216, 34)}})
	dialTo(t, srv, nil)
	u, _ := url.Parse("http://public.example/big")
	if _, err := siteGet(context.Background(), newSiteHTTPClient(nil), u, "text/plain"); err == nil || !strings.Contains(err.Error(), "response exceeds the size limit") {
		t.Fatalf("oversize: %v", err)
	}
	if got := newSiteHTTPClient(nil).Timeout; got != siteFetchTimeout {
		t.Fatalf("client timeout = %v, want %v", got, siteFetchTimeout)
	}
	slow, _ := url.Parse("http://public.example/slow")
	client := newSiteHTTPClient(nil)
	client.Timeout = 50 * time.Millisecond
	if _, err := siteGet(context.Background(), client, slow, "text/plain"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "timeout") && !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("slow server should time out, got %v", err)
	}
}

func TestSiteGuardExploreAndAttachRefusePrivate(t *testing.T) {
	fakeResolver(t, map[string][]net.IP{"internal.example": {ip4(10, 0, 0, 8)}})
	run := func(args ...string) (string, error) {
		root := newSiteCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(io.Discard)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}
	for _, verb := range []string{"explore", "attach"} {
		out, err := run(verb, "http://internal.example/guide")
		if err == nil || !strings.Contains(err.Error(), "private address") {
			t.Fatalf("%s private host: out=%q err=%v", verb, out, err)
		}
	}
	// Public host still explores through the guard.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agents.txt" {
			fmt.Fprintf(w, "site: /\n\n%s", fixtureAgentBlock)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	fakeResolver(t, map[string][]net.IP{"public.example": {ip4(93, 184, 216, 34)}})
	dialTo(t, srv, nil)
	out, err := run("explore", "http://public.example/")
	if err != nil || !strings.Contains(out, "Read these site instructions") {
		t.Fatalf("public explore: out=%q err=%v", out, err)
	}
}
