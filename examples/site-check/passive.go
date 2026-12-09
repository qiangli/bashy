package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (c checker) passive(site string) string {
	var report strings.Builder
	fmt.Fprintf(&report, "# Passive site check\n\nOrigin: `%s`\n\n", site)
	var medium, low, info []string
	resp, err := c.client.Get(site + "/")
	if err != nil {
		medium = append(medium, "The origin request failed. Check connectivity and confirm the HTTPS certificate is trusted and matches the origin.")
	} else {
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			low = append(low, fmt.Sprintf("The origin returned HTTP %d. Review the origin response and run the check against the intended HTTPS origin.", resp.StatusCode))
		}
		if resp.TLS == nil {
			medium = append(medium, "The origin used plain HTTP. Serve the site over HTTPS.")
		} else {
			cert := resp.TLS.PeerCertificates[0]
			info = append(info, fmt.Sprintf("The negotiated TLS version was %s. The certificate expires %s. Keep certificate renewal enabled.", tlsVersion(resp), cert.NotAfter.UTC().Format(time.DateOnly)))
			if time.Until(cert.NotAfter) < 14*24*time.Hour {
				medium = append(medium, "The certificate expires within 14 days. Renew it and verify the deployed certificate chain.")
			}
			if resp.Header.Get("Strict-Transport-Security") == "" {
				low = append(low, "Strict-Transport-Security is absent. Configure HSTS after confirming the origin is ready for HTTPS-only access.")
			}
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			low = append(low, "Content-Security-Policy is absent. Define a policy for the sources the site needs and validate it before enforcing it.")
		}
		if !strings.EqualFold(strings.TrimSpace(resp.Header.Get("X-Content-Type-Options")), "nosniff") {
			low = append(low, "X-Content-Type-Options is missing or incorrect. Serve the header with the value `nosniff`.")
		}
	}
	for _, path := range []string{"/robots.txt", "/agents.txt"} {
		time.Sleep(c.interval)
		resp, err := c.client.Get(site + path)
		if err != nil {
			info = append(info, fmt.Sprintf("`%s` could not be checked. Confirm connectivity and serve the file if needed.", path))
			continue
		}
		_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || readErr != nil {
			info = append(info, fmt.Sprintf("`%s` was unavailable (HTTP %d). Serve a plain-text file at this URL if the site uses it.", path, resp.StatusCode))
			continue
		}
		info = append(info, fmt.Sprintf("`%s` responded with HTTP 200. Review its published guidance when site routes change.", path))
	}
	for _, group := range []struct {
		severity string
		findings []string
	}{{"Medium", medium}, {"Low", low}, {"Informational", info}} {
		if len(group.findings) > 0 {
			fmt.Fprintf(&report, "## %s\n\n", group.severity)
			for _, finding := range group.findings {
				fmt.Fprintf(&report, "- %s\n", finding)
			}
			fmt.Fprintln(&report)
		}
	}
	return report.String()
}

func tlsVersion(resp *http.Response) string {
	switch resp.TLS.Version {
	case 0x0303:
		return "TLS 1.2"
	case 0x0304:
		return "TLS 1.3"
	default:
		return fmt.Sprintf("0x%04x", resp.TLS.Version)
	}
}
