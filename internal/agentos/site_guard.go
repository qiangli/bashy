package agentos

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/policy/audit"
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
// from loopback httptest servers. Production code never sets it; the
// user-facing escape hatch is the per-call --allow-private flag, which
// travels on the request context (see withSiteAllowPrivate).
var siteAllowPrivate bool

type siteAllowPrivateCtxKey struct{}

// siteAllowRecorder collects what --allow-private let through on one
// call so the caller can print one line naming it and audit it.
type siteAllowRecorder struct {
	entries []string
	seen    map[string]bool
}

func (r *siteAllowRecorder) add(host string, ip net.IP, reason string) {
	if r == nil {
		return
	}
	entry := fmt.Sprintf("%s %s for host %q", reason, ip.String(), host)
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	if r.seen[entry] {
		return
	}
	r.seen[entry] = true
	r.entries = append(r.entries, entry)
}

func withSiteAllowPrivate(ctx context.Context) (context.Context, *siteAllowRecorder) {
	rec := &siteAllowRecorder{}
	return context.WithValue(ctx, siteAllowPrivateCtxKey{}, rec), rec
}

func siteAllowRecorderFrom(ctx context.Context) *siteAllowRecorder {
	if ctx == nil {
		return nil
	}
	rec, _ := ctx.Value(siteAllowPrivateCtxKey{}).(*siteAllowRecorder)
	return rec
}

// siteAllowPrivateFor reports whether this one call may use private,
// loopback and link-local addresses. Cloud metadata stays refused
// regardless; the caller checks that separately.
func siteAllowPrivateFor(ctx context.Context) bool {
	return siteAllowPrivate || siteAllowRecorderFrom(ctx) != nil
}

// siteAuditAppend is a seam so tests can observe the audit record
// without depending on the host audit log location.
var siteAuditAppend = audit.Append

// reportSiteAllowPrivate prints the one line naming what was allowed
// and writes the audit record for one --allow-private call.
func reportSiteAllowPrivate(out interface{ Write([]byte) (int, error) }, verb string, target *url.URL, rec *siteAllowRecorder) error {
	if rec == nil || len(rec.entries) == 0 {
		return nil
	}
	allowed := strings.Join(rec.entries, ", ")
	line := fmt.Sprintf("warning: --allow-private allowed %s (site %s %s)\n", allowed, verb, target.String())
	if out != nil {
		if _, err := fmt.Fprint(out, line); err != nil {
			return err
		}
	}
	_, err := siteAuditAppend(audit.Record{
		Action:   "site.allow-private",
		Argv:     []string{"site", verb, "--allow-private", target.String()},
		Binary:   "site",
		Decision: "allow-private",
		Effects:  []string{"net:allow-private", "allowed:" + allowed},
		Host:     auditHost(),
		Actor:    audit.ActorFromEnv(),
		Time:     time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return fmt.Errorf("site: --allow-private: writing audit record: %w", err)
	}
	return nil
}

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
	allow := siteAllowPrivateFor(ctx)
	rec := siteAllowRecorderFrom(ctx)
	for _, ip := range ips {
		reason := siteBlockedReason(ip)
		if reason == "" {
			continue
		}
		// Cloud metadata is never an escape-hatch target, even on the
		// person's own network call.
		if reason == "metadata address" {
			return nil, fmt.Errorf("site: refused fetch of %q: %s %s", host, reason, ip.String())
		}
		if allow && (reason == "private address" || reason == "loopback address" || reason == "link-local address") {
			if rec != nil {
				rec.add(host, ip, reason)
			}
			continue
		}
		return nil, fmt.Errorf("site: refused fetch of %q: %s %s", host, reason, ip.String())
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
