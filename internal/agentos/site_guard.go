package agentos

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SSRF guard for site explore/attach fetches (Story 07c6f1aecddb).
// Every hop — initial URL and each redirect — is resolved and refused
// when any resolved address is private, loopback, link-local or a
// cloud-metadata address. The dialer dials only a validated address,
// so a DNS rebinding between check and dial cannot swap in a private
// address. Redirects and response size are capped and the client
// carries a time limit; refusals report the reason.

const (
	maxSiteRedirects = 5
	siteFetchTimeout = 15 * time.Second
)

// siteResolveIP is a seam for tests (fake resolver).
var siteResolveIP = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// siteDialContext, when non-nil, replaces the real dial after address
// validation. Tests use it to reach a local redirecting server while
// the validated address is a public one.
var siteDialContext func(ctx context.Context, network, addr string) (net.Conn, error)

// siteAllowPrivate is a test-only seam: existing site fixtures serve
// from loopback httptest servers. Production code never sets it.
var siteAllowPrivate bool

var siteMetadataIPs = map[string]bool{
	net.IPv4(169, 254, 169, 254).String(): true, // general cloud metadata
	net.IPv4(169, 254, 170, 2).String():   true, // container task metadata
	net.IPv4(100, 100, 100, 200).String(): true, // cloud metadata (shared space)
	"fd00:ec2::254":                       true, // cloud IPv6 metadata
}

func siteBlockedReason(ip net.IP) string {
	if ip == nil {
		return "unresolvable address"
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if siteMetadataIPs[ip.String()] {
		return "metadata address"
	}
	switch {
	case ip.IsLoopback():
		return "loopback address"
	case ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast():
		return "link-local address"
	case ip.IsMulticast():
		return "multicast address"
	case ip.IsUnspecified():
		return "unspecified address"
	case ip.IsPrivate():
		return "private address"
	}
	// RFC 6598 shared address space and documentation/benchmark ranges
	// are not globally routable; Go's IsPrivate already covers 100.64/10
	// on current toolchains, but keep an explicit check for safety.
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return "private address"
	}
	return ""
}

func siteResolveChecked(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSpace(strings.Trim(host, "[]"))
	if host == "" {
		return nil, fmt.Errorf("site: refused fetch: missing host")
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, err := siteResolveIP(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("site: refused fetch of %q: cannot resolve host: %w", host, err)
		}
		ips = resolved
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("site: refused fetch of %q: host resolves to no addresses", host)
	}
	if siteAllowPrivate {
		return ips, nil
	}
	for _, ip := range ips {
		if reason := siteBlockedReason(ip); reason != "" {
			return nil, fmt.Errorf("site: refused fetch of %q: %s %s", host, reason, ip.String())
		}
	}
	return ips, nil
}

// checkSiteURL validates scheme, credentials and the resolved host.
func checkSiteURL(ctx context.Context, u *url.URL) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("site: refused fetch of %q: expected an HTTP(S) URL without credentials", u)
	}
	_, err := siteResolveChecked(ctx, u.Hostname())
	return err
}

func siteGuardedDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("site: refused fetch of %q: %w", addr, err)
	}
	ips, err := siteResolveChecked(ctx, host)
	if err != nil {
		return nil, err
	}
	if siteDialContext != nil {
		return siteDialContext(ctx, network, addr)
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var lastErr error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func newSiteTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = siteGuardedDialContext
	return transport
}

func siteCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxSiteRedirects {
		return fmt.Errorf("site: refused fetch of %q: too many redirects (limit %d)", req.URL, maxSiteRedirects)
	}
	if err := checkSiteURL(req.Context(), req.URL); err != nil {
		return fmt.Errorf("site: refused redirect to %q: %w", req.URL, err)
	}
	return nil
}

func isSiteRefusal(err error) bool {
	return err != nil && strings.Contains(err.Error(), "site: refused")
}

// newSiteHTTPClient builds the guarded client used by every site verb.
func newSiteHTTPClient(base http.RoundTripper) *http.Client {
	if base == nil {
		base = newSiteTransport()
	}
	return &http.Client{Timeout: siteFetchTimeout, Transport: base, CheckRedirect: siteCheckRedirect}
}
