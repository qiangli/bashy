package startergate

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social/issuerfake"
)

type directoryConsentJSON struct {
	Status               string `json:"status"`
	ApprovalID           string `json:"approval_id"`
	Token                string `json:"token"`
	Digest               string `json:"digest"`
	PublicKeyFingerprint string `json:"public_key_fingerprint"`
}

// confirmMemberPublisher starts an independent stand-in directory authority
// separate from the hub, enrolls the lister's local directory signing key
// after proof of possession and lister human consent, and verifies + approves
// the exact signed enrollment digest in the fresh buyer home via the normal
// approve path.
func (g *gate) confirmMemberPublisher(
	t *testing.T,
	fake *cloudboxfake.Fake,
	a, buyer party,
	invoke func(p party, args ...string) result,
	run func(t *testing.T, p party, args ...string) string,
) {
	t.Helper()
	if g.owners[a.Seat] == nil || g.owners[buyer.Seat] == nil {
		t.Fatal("both lister and buyer accounts must be paired before publisher confirmation")
	}
	lifecycleT := t
	if g.t != nil {
		lifecycleT = g.t
	}
	issuer := issuerfake.New(lifecycleT)
	issuerToken := "issuer-" + a.Login
	issuer.AuthorizePublisher(issuerToken, fake.URL(), g.owners[a.Seat].ID)
	issuerKeyB64 := base64.StdEncoding.EncodeToString(issuer.PublicKey())

	run(t, a, "directory", "issuer", "set", "--url", issuer.URL(), "--public-key", issuerKeyB64, "--json")
	run(t, buyer, "directory", "issuer", "set", "--url", issuer.URL(), "--public-key", issuerKeyB64, "--json")

	consent := func(p party, wantStatus string, args ...string) (directoryConsentJSON, directoryConsentJSON) {
		t.Helper()
		r := invoke(p, args...)
		if r.err == nil {
			t.Fatalf("%s ran %v without human consent: %s", p.Login, args, r.detail())
		}
		var pending directoryConsentJSON
		if json.Unmarshal([]byte(r.stdout), &pending) != nil || pending.Status != "consent_required" || pending.ApprovalID == "" || pending.Token == "" || pending.Digest == "" {
			t.Fatalf("expected pending digest consent JSON for %s, got %v %s", p.Login, r.err, r.detail())
		}
		g.cli(t, p.Seat, "approve", "allow", pending.ApprovalID, "--token", pending.Token, "--json")
		raw := run(t, p, args...)
		var done directoryConsentJSON
		if json.Unmarshal([]byte(raw), &done) != nil || done.Status != wantStatus || done.ApprovalID != pending.ApprovalID || done.Digest == "" {
			t.Fatalf("expected %s JSON bound to approval %s for %s, got %s", wantStatus, pending.ApprovalID, p.Login, raw)
		}
		return pending, done
	}

	enrollPending, enrolled := consent(a, "enrolled", "directory", "enroll", "--issuer-token", issuerToken, "--json")
	if enrollPending.PublicKeyFingerprint == "" || enrolled.PublicKeyFingerprint != enrollPending.PublicKeyFingerprint {
		t.Fatalf("enrolled key fingerprint mismatch: pending=%q enrolled=%q", enrollPending.PublicKeyFingerprint, enrolled.PublicKeyFingerprint)
	}
	buyerPending, buyerConfirmed := consent(buyer, "confirmed", "directory", "confirm", "--person", g.owners[a.Seat].ID, "--json")
	if buyerPending.Digest != enrolled.Digest || buyerConfirmed.Digest != buyerPending.Digest {
		t.Fatalf("buyer confirmation digest mismatch: enrolled=%q pending=%q confirmed=%q", enrolled.Digest, buyerPending.Digest, buyerConfirmed.Digest)
	}
	if buyerConfirmed.PublicKeyFingerprint != enrolled.PublicKeyFingerprint {
		t.Fatalf("buyer confirmed key fingerprint %q != publisher enrolled %q", buyerConfirmed.PublicKeyFingerprint, enrolled.PublicKeyFingerprint)
	}
}
