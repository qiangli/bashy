package agentos

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social/card"
	"github.com/qiangli/yoke/pkg/social/issuerfake"
)

func directoryErrString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func assertNoDirectoryManualInstructions(t *testing.T, text string) {
	t.Helper()
	lower := strings.ToLower(text)
	for _, banned := range []string{"open this page", "open the following url", "copy and paste", "paste this", "click settings", "open your browser"} {
		if strings.Contains(lower, banned) {
			t.Fatalf("output contains manual instruction %q: %s", banned, text)
		}
	}
}

func setupDirectoryHomeForTest(t *testing.T, portalURL, hostName, email, token string) string {
	t.Helper()
	home := t.TempDir()
	if token != "" {
		dir := filepath.Join(home, "config", "outpost")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		record := fmt.Sprintf(`{"agent_name":%q,"portal_url":%q,"access_token":%q,"cloudbox":{"host":%q,"portal_url":%q,"token":%q,"owner_email":%q}}`,
			hostName, portalURL, token, hostName, portalURL, token, email)
		if err := os.WriteFile(filepath.Join(dir, "agent.json"), []byte(record), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func uploadDirectoryReleaseForTest(t *testing.T, sourceURL, bearer string, key ed25519.PrivateKey, snap fleet.ShapedSnapshot) {
	t.Helper()
	rel, err := (fleet.DirectoryRelease{Source: sourceURL, Snapshot: snap}).Sign(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(rel)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPut, sourceURL+"/release", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		t.Fatalf("upload release status = %d", resp.StatusCode)
	}
}

func runDirectoryCmdInHome(t *testing.T, home, socialToken, issuerToken string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("BASHY_HOME", filepath.Join(home, "bashy"))
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	t.Setenv("BASHY_ASK_DIR", filepath.Join(home, "ask"))
	t.Setenv("BASHY_ROOM_DIR", filepath.Join(home, "room"))
	t.Setenv("BASHY_FLEET_TOKEN", socialToken)
	t.Setenv("BASHY_DIRECTORY_ISSUER_TOKEN", issuerToken)

	cmd := newDirectoryCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	assertNoDirectoryManualInstructions(t, out.String()+"\n"+errBuf.String()+"\n"+directoryErrString(err))
	return out.String(), err
}

func TestDirectoryEnrollmentBuyerDigestApprovalAndKeyRotation(t *testing.T) {
	box := cloudboxfake.New(t)
	issuer := issuerfake.New(t)

	const (
		makerEmail = "maker@example.invalid"
		makerID    = "p-maker"
		makerIss   = "iss-maker-secret"
		buyerEmail = "buyer@example.invalid"
		buyerID    = "p-buyer"
		need       = "Organize events and collect RSVPs"
	)
	makerTok := box.AddOwner(makerEmail)
	box.SeedProfile(makerEmail, card.Profile{
		ID:         makerID,
		Visibility: card.VisibilityPublic,
		Cards: map[string]card.Card{
			"public": {DisplayName: "CS student", Bio: need, Emails: []string{makerEmail}},
		},
	})
	buyerTok := box.AddOwner(buyerEmail)
	box.SeedProfile(buyerEmail, card.Profile{
		ID:         buyerID,
		Visibility: card.VisibilityPublic,
		Cards: map[string]card.Card{
			"public": {DisplayName: "Startup", Emails: []string{buyerEmail}},
		},
	})
	issuer.AuthorizePublisher(makerIss, box.URL(), makerID)

	makerHome := setupDirectoryHomeForTest(t, box.URL(), "host-maker", makerEmail, makerTok)
	visitorHome := setupDirectoryHomeForTest(t, box.URL(), "visitor", "", "")
	buyerHome := setupDirectoryHomeForTest(t, box.URL(), "host-buyer", buyerEmail, buyerTok)
	issuerB64 := base64.StdEncoding.EncodeToString(issuer.PublicKey())

	// Register shaped app in publisher's fleet catalog and publish listing + signed release.
	t.Setenv("HOME", makerHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(makerHome, "config"))
	t.Setenv("BASHY_HOME", filepath.Join(makerHome, "bashy"))
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(makerHome, "fleet"))
	appSrc := filepath.Join(makerHome, "club-src")
	if err := os.MkdirAll(appSrc, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appSrc, "README.md"), []byte("# Club\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fleet.New().SaveApp(fleet.App{Name: "club", Label: "Club", Type: fleet.AppTypeShaped, Source: appSrc}); err != nil {
		t.Fatal(err)
	}
	out, err := runDirectoryCmdInHome(t, makerHome, makerTok, makerIss, "publish", "--public", "--app", "club", "--json")
	if err != nil {
		t.Fatalf("publish listing: %v\n%s", err, out)
	}
	var published card.SignedListing
	if err := json.Unmarshal([]byte(out), &published); err != nil || published.Person != makerID {
		t.Fatalf("unexpected published listing: %v %s", err, out)
	}
	makerPriv, err := directorySigningKey(box.URL(), makerID)
	if err != nil {
		t.Fatal(err)
	}
	snap := fleet.ShapedSnapshot{
		Revision: strings.Repeat("d", 40),
		Files:    []fleet.SnapshotFile{{Path: "public/club.json", Mode: "0100644", Content: []byte(`{"description":"approved"}`)}},
	}
	uploadDirectoryReleaseForTest(t, published.Source, makerTok, makerPriv, snap)

	// Anonymous visitor discovery stays open without account or issuer config, while confirm requires sign-in.
	searchOut, err := runDirectoryCmdInHome(t, visitorHome, "", "", "search", need, "--master", box.URL(), "--json")
	if err != nil || !strings.Contains(searchOut, makerID) || !strings.Contains(searchOut, published.Source) {
		t.Fatalf("anonymous search failed: %v %s", err, searchOut)
	}
	if _, err := runDirectoryCmdInHome(t, visitorHome, "", "", "confirm", "--person", makerID, "--master", box.URL(), "--json"); err == nil || !strings.Contains(err.Error(), "sign up or log in") {
		t.Fatalf("expected anonymous confirm refusal, got %v", err)
	}

	// Publisher configures pretrusted issuer root and enrolls with PoP + human consent.
	if _, err := runDirectoryCmdInHome(t, makerHome, makerTok, makerIss, "issuer", "set", "--url", issuer.URL(), "--public-key", issuerB64, "--json"); err != nil {
		t.Fatalf("maker issuer set: %v", err)
	}
	enrollOut, err := runDirectoryCmdInHome(t, makerHome, makerTok, makerIss, "enroll", "--json")
	var coded interface{ ExitCode() int }
	if err == nil || !errors.As(err, &coded) || coded.ExitCode() != weavecli.ExitInputRequired {
		t.Fatalf("expected ExitInputRequired before publisher consent, got %v", err)
	}
	var enrollPending directoryTrustReply
	if err := json.Unmarshal([]byte(enrollOut), &enrollPending); err != nil || enrollPending.ApprovalID == "" || enrollPending.Token == "" || enrollPending.Digest == "" {
		t.Fatalf("unexpected publisher pending consent: %v %s", err, enrollOut)
	}
	// Automated model review channel (ViaReview) must not count as human consent.
	t.Setenv("BASHY_ASK_DIR", filepath.Join(makerHome, "ask"))
	if _, err := ask.Decide(enrollPending.ApprovalID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Token: enrollPending.Token, Via: ask.ViaReview}); err != nil {
		t.Fatal(err)
	}
	if _, err := runDirectoryCmdInHome(t, makerHome, makerTok, makerIss, "enroll", "--json"); err == nil || !strings.Contains(err.Error(), "not a human consent channel") {
		t.Fatalf("expected non-human ViaReview refusal, got %v", err)
	}
	// Fresh request approved via human channel succeeds.
	enrollOut, err = runDirectoryCmdInHome(t, makerHome, makerTok, makerIss, "enroll", "--json")
	if err == nil || json.Unmarshal([]byte(enrollOut), &enrollPending) != nil {
		t.Fatalf("re-raise publisher consent: %v %s", err, enrollOut)
	}
	t.Setenv("BASHY_ASK_DIR", filepath.Join(makerHome, "ask"))
	if _, err := ask.Decide(enrollPending.ApprovalID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Token: enrollPending.Token, Via: ask.ViaHuman}); err != nil {
		t.Fatal(err)
	}
	enrolledOut, err := runDirectoryCmdInHome(t, makerHome, makerTok, makerIss, "enroll", "--json")
	if err != nil {
		t.Fatalf("publisher enroll after human consent: %v\n%s", err, enrolledOut)
	}
	var enrolledReply directoryTrustReply
	if err := json.Unmarshal([]byte(enrolledOut), &enrolledReply); err != nil || enrolledReply.Status != "enrolled" || enrolledReply.Serial != 1 {
		t.Fatalf("unexpected enrolled reply: %v %s", err, enrolledOut)
	}

	// Fresh buyer home has no preseeded trust file; configure ONLY pretrusted authority root.
	buyerTrustFile := filepath.Join(buyerHome, "config", "bashy", "trusted-directory-contacts.json")
	if _, err := os.Stat(buyerTrustFile); !os.IsNotExist(err) {
		t.Fatalf("buyer trust file must not exist before confirm: %v", err)
	}
	if _, err := runDirectoryCmdInHome(t, buyerHome, buyerTok, "", "issuer", "set", "--url", issuer.URL(), "--public-key", issuerB64, "--json"); err != nil {
		t.Fatalf("buyer issuer set: %v", err)
	}

	// Compromised hub substitutes rogue listing key -> confirm fails closed BEFORE raising consent.
	_, roguePriv, _ := ed25519.GenerateKey(nil)
	rogueProfile := card.Profile{ID: makerID, Cards: map[string]card.Card{"public": {DisplayName: "CS student", Bio: need}}}
	box.ReplaceDirectoryListingForTest(card.NewListing(box.URL(), rogueProfile, "club", "Club").Sign(roguePriv))
	if _, err := runDirectoryCmdInHome(t, buyerHome, buyerTok, "", "confirm", "--person", makerID, "--json"); err == nil || !strings.Contains(err.Error(), "does not match pretrusted issuer") {
		t.Fatalf("expected hub substitution refusal before consent, got %v", err)
	}
	box.ReplaceDirectoryListingForTest(published)

	// Buyer confirm raises normal digest-bound consent and leaves trust file unwritten.
	confirmOut, err := runDirectoryCmdInHome(t, buyerHome, buyerTok, "", "confirm", "--person", makerID, "--json")
	if err == nil || !errors.As(err, &coded) || coded.ExitCode() != weavecli.ExitInputRequired {
		t.Fatalf("expected ExitInputRequired before buyer consent, got %v", err)
	}
	if _, err := os.Stat(buyerTrustFile); !os.IsNotExist(err) {
		t.Fatal("buyer trust file written before consent approval")
	}
	var buyerPending directoryTrustReply
	if err := json.Unmarshal([]byte(confirmOut), &buyerPending); err != nil || buyerPending.ApprovalID == "" || buyerPending.Token == "" || buyerPending.Digest != enrolledReply.Digest {
		t.Fatalf("unexpected buyer pending payload: %v %s", err, confirmOut)
	}

	// Denied buyer consent refuses permanently for that unchanged digest in that home ("A denial ends the attempt") and writes nothing.
	deniedBuyerHome := setupDirectoryHomeForTest(t, box.URL(), "host-buyer-deny", buyerEmail, buyerTok)
	deniedTrustFile := filepath.Join(deniedBuyerHome, "config", "bashy", "trusted-directory-contacts.json")
	if _, err := runDirectoryCmdInHome(t, deniedBuyerHome, buyerTok, "", "issuer", "set", "--url", issuer.URL(), "--public-key", issuerB64, "--json"); err != nil {
		t.Fatalf("deniedBuyer issuer set: %v", err)
	}
	denyPendingOut, err := runDirectoryCmdInHome(t, deniedBuyerHome, buyerTok, "", "confirm", "--person", makerID, "--json")
	var denyPending directoryTrustReply
	if err == nil || json.Unmarshal([]byte(denyPendingOut), &denyPending) != nil || denyPending.ApprovalID == "" {
		t.Fatalf("expected pending consent in deniedBuyerHome: %v %s", err, denyPendingOut)
	}
	t.Setenv("BASHY_ASK_DIR", filepath.Join(deniedBuyerHome, "ask"))
	if _, err := ask.Decide(denyPending.ApprovalID, ask.Decision{Verdict: ask.VerdictDeny}, ask.DecideOpts{Token: denyPending.Token, Via: ask.ViaHuman}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := runDirectoryCmdInHome(t, deniedBuyerHome, buyerTok, "", "confirm", "--person", makerID, "--json"); err == nil || !strings.Contains(err.Error(), "consent denied") {
			t.Fatalf("expected sticky denied consent refusal, got %v", err)
		}
	}
	if _, err := os.Stat(deniedTrustFile); !os.IsNotExist(err) {
		t.Fatal("buyer trust file written after denied consent")
	}

	// Approve buyerPending via human channel in buyerHome and rerun -> persists exact tuple (0600) and unlocks both contact/invite verification and approved install!
	t.Setenv("BASHY_ASK_DIR", filepath.Join(buyerHome, "ask"))
	if _, err := ask.Decide(buyerPending.ApprovalID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Token: buyerPending.Token, Via: ask.ViaHuman}); err != nil {
		t.Fatal(err)
	}
	confirmedOut, err := runDirectoryCmdInHome(t, buyerHome, buyerTok, "", "confirm", "--person", makerID, "--json")
	if err != nil {
		t.Fatalf("buyer confirm after consent: %v\n%s", err, confirmedOut)
	}
	var confirmed directoryTrustReply
	if err := json.Unmarshal([]byte(confirmedOut), &confirmed); err != nil || confirmed.Status != "confirmed" || confirmed.Digest != buyerPending.Digest {
		t.Fatalf("unexpected confirmed payload: %v %s", err, confirmedOut)
	}
	info, err := os.Stat(buyerTrustFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 trust file, got %v %v", info, err)
	}

	// Verify BOTH contact/invite path (VerifyTrustedDirectoryPerson + VerifyDirectoryContact) AND approved install (fleet.New().SaveApp) in buyer home!
	t.Setenv("HOME", buyerHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(buyerHome, "config"))
	t.Setenv("BASHY_HOME", filepath.Join(buyerHome, "bashy"))
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(buyerHome, "fleet"))
	t.Setenv("BASHY_FLEET_TOKEN", buyerTok)
	if got, err := fleet.VerifyTrustedDirectoryPerson(t.Context(), box.URL(), makerID); err != nil || got.Source != published.Source {
		t.Fatalf("VerifyTrustedDirectoryPerson in buyer home: %+v, %v", got, err)
	}
	buyerCatalog := fleet.New()
	if err := buyerCatalog.SaveApp(fleet.App{Name: "club", Type: fleet.AppTypeShaped, Source: published.Source}); err != nil {
		t.Fatalf("SaveApp in buyer home: %v", err)
	}
	installed, ok := buyerCatalog.App("club")
	if !ok || !installed.SignatureVerified || installed.VerifiedRevision != snap.Revision {
		t.Fatalf("unexpected installed receipt: %+v", installed)
	}

	// Key rotation / replacement refuses both contact and install until fresh enrollment + fresh buyer digest approval!
	_, rotatedPriv, _ := ed25519.GenerateKey(nil)
	rotatedListing := card.NewListing(box.URL(), rogueProfile, "club", "Club").Sign(rotatedPriv)
	box.ReplaceDirectoryListingForTest(rotatedListing)
	uploadDirectoryReleaseForTest(t, rotatedListing.Source, makerTok, rotatedPriv, snap)

	if _, err := fleet.VerifyTrustedDirectoryPerson(t.Context(), box.URL(), makerID); err == nil {
		t.Fatal("expected contact refusal after unapproved key replacement")
	}
	if err := buyerCatalog.SaveApp(fleet.App{Name: "club-rotated", Type: fleet.AppTypeShaped, Source: rotatedListing.Source}); err == nil {
		t.Fatal("expected install refusal after unapproved key replacement")
	}

	// Publisher enrolls rotatedPriv at issuer; buyer raises consent for rotatedPriv, then publisher rotates AGAIN before buyer reruns -> old approval cannot redeem the newer key!
	if _, err := card.EnrollDirectoryKey(t.Context(), issuer.URL(), makerIss, box.URL(), makerID, issuer.PublicKey(), rotatedPriv); err != nil {
		t.Fatalf("enroll rotated key: %v", err)
	}
	rotPendingOut, err := runDirectoryCmdInHome(t, buyerHome, buyerTok, "", "confirm", "--person", makerID, "--json")
	if err == nil || json.Unmarshal([]byte(rotPendingOut), &buyerPending) != nil || buyerPending.Digest == confirmed.Digest {
		t.Fatalf("expected distinct digest for rotated key: %v %s", err, rotPendingOut)
	}
	t.Setenv("BASHY_ASK_DIR", filepath.Join(buyerHome, "ask"))
	if _, err := ask.Decide(buyerPending.ApprovalID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Token: buyerPending.Token, Via: ask.ViaHuman}); err != nil {
		t.Fatal(err)
	}
	_, rotatedPriv2, _ := ed25519.GenerateKey(nil)
	rotatedListing2 := card.NewListing(box.URL(), rogueProfile, "club", "Club").Sign(rotatedPriv2)
	box.ReplaceDirectoryListingForTest(rotatedListing2)
	if _, err := card.EnrollDirectoryKey(t.Context(), issuer.URL(), makerIss, box.URL(), makerID, issuer.PublicKey(), rotatedPriv2); err != nil {
		t.Fatalf("enroll second rotated key: %v", err)
	}
	staleApproveOut, err := runDirectoryCmdInHome(t, buyerHome, buyerTok, "", "confirm", "--person", makerID, "--json")
	if err == nil || !errors.As(err, &coded) || coded.ExitCode() != weavecli.ExitInputRequired {
		t.Fatalf("stale approval for earlier key must not redeem newer key: %v %s", err, staleApproveOut)
	}
	var buyerPending2 directoryTrustReply
	if err := json.Unmarshal([]byte(staleApproveOut), &buyerPending2); err != nil || buyerPending2.Digest == buyerPending.Digest {
		t.Fatalf("expected fresh digest for second rotated key: %v %s", err, staleApproveOut)
	}
	t.Setenv("BASHY_ASK_DIR", filepath.Join(buyerHome, "ask"))
	if _, err := ask.Decide(buyerPending2.ApprovalID, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Token: buyerPending2.Token, Via: ask.ViaHuman}); err != nil {
		t.Fatal(err)
	}
	if _, err := runDirectoryCmdInHome(t, buyerHome, buyerTok, "", "confirm", "--person", makerID, "--json"); err != nil {
		t.Fatalf("confirm second rotated key after fresh human approval: %v", err)
	}
	uploadDirectoryReleaseForTest(t, rotatedListing2.Source, makerTok, rotatedPriv2, snap)

	t.Setenv("HOME", buyerHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(buyerHome, "config"))
	t.Setenv("BASHY_HOME", filepath.Join(buyerHome, "bashy"))
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(buyerHome, "fleet"))
	t.Setenv("BASHY_FLEET_TOKEN", buyerTok)
	if _, err := fleet.VerifyTrustedDirectoryPerson(t.Context(), box.URL(), makerID); err != nil {
		t.Fatalf("VerifyTrustedDirectoryPerson after second rotation approval: %v", err)
	}
	if err := buyerCatalog.SaveApp(fleet.App{Name: "club-rotated", Type: fleet.AppTypeShaped, Source: rotatedListing2.Source}); err != nil {
		t.Fatalf("SaveApp after second rotation approval: %v", err)
	}
}
