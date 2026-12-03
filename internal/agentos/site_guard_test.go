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
