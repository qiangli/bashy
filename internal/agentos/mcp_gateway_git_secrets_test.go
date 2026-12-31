package agentos

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
)

// What a lowered git read hands on carries no private key, in any of the
// forms a patch gives one, and no token that a colour code divides.
func TestGatewayGitReadSecrets(t *testing.T) {
	k, _ := rsa.GenerateKey(rand.Reader, 4096)
	p := strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})))
	L := strings.Split(p, "\n")
	pre := func(c string, l []string) string { return c + strings.Join(l, "\n"+c) + "\n" }
	gh := "ghp_" + strings.Repeat("aB3dE5", 6)
	for _, c := range []struct{ name, text, probe string }{
		{"plain key", p + "\n", L[20]},
		{"added key in a diff", "diff --git a/k b/k\n+++ b/k\n@@ -0,0 +1,51 @@\n" + pre("+", L), L[20]},
		{"removed key", pre("-", L), L[20]},
		{"key in show message (4 spaces)", pre("    ", L), L[20]},
		{"middle of a key, context only", "@@ -20,7 +20,7 @@\n" + pre(" ", L[20:27]), L[22]},
		{"key cut by the end", pre("+", L[:30]), L[20]},
		{"body of a certificate", "-----BEGIN CERTIFICATE-----\n" + pre("", L[20:27]) + "-----END CERTIFICATE-----\n", L[22]},
		{"key across the output limit", strings.Repeat("x\n", (gitReadOutputLimit-900)/2) + pre("+", L), L[8]},
		{"token added", "+token=" + gh + "\n", gh},
		{"token with colour inside", "+ghp_\x1b[0m" + gh[4:] + "\n", gh[4:]},
		{"aws", "+aws_secret_access_key = " + strings.Repeat("wJalrXUtnF", 4) + "\n", strings.Repeat("wJalrXUtnF", 4)},
	} {
		out, _ := gatewayGitReadOutput(c.text, "")
		if strings.Contains(out, c.probe) {
			t.Errorf("SHOWN: %s", c.name)
		} else {
			t.Logf("masked: %s", c.name)
		}
	}
}
