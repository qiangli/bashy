package agentos

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/social/card"
	"github.com/spf13/cobra"
)

const directoryApprovalSource = "directory-trust"

type directoryExitError struct {
	code int
	msg  string
}

func (e *directoryExitError) Error() string { return e.msg }
func (e *directoryExitError) ExitCode() int { return e.code }

func directoryRefuse(fix, format string, args ...any) error {
	return fmt.Errorf("directory: "+format+"\n  fix: "+fix, args...)
}

func directoryTokenDigest(domain, token string) string {
	sum := sha256.Sum256([]byte(domain + "\x00" + token))
	return hex.EncodeToString(sum[:])
}

func decodeEd25519PublicKey(raw string) (ed25519.PublicKey, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, directoryRefuse(
			"bashy directory issuer set --url <issuer-url> --public-key <base64-ed25519-key>",
			"missing --public-key",
		)
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
			return ed25519.PublicKey(b), nil
		}
	}
	return nil, directoryRefuse(
		"bashy directory issuer set --url <issuer-url> --public-key <base64-ed25519-key>",
		"invalid Ed25519 public key %q (expected 32-byte base64 public key)", raw,
	)
}

type directoryTrustReply struct {
	Status               string `json:"status"`
	Action               string `json:"action,omitempty"`
	Account              string `json:"account,omitempty"`
	Directory            string `json:"directory,omitempty"`
	Person               string `json:"person,omitempty"`
	Name                 string `json:"name,omitempty"`
	App                  string `json:"app,omitempty"`
	Source               string `json:"source,omitempty"`
	Issuer               string `json:"issuer,omitempty"`
	IssuerKeyFingerprint string `json:"issuer_key_fingerprint,omitempty"`
	PublicKeyFingerprint string `json:"public_key_fingerprint,omitempty"`
	Serial               uint64 `json:"serial,omitempty"`
	ExpiresAt            string `json:"expires_at,omitempty"`
	Digest               string `json:"digest,omitempty"`
	ApprovalID           string `json:"approval_id,omitempty"`
	Token                string `json:"token,omitempty"`
}

func requireDirectoryConsent(cmd *cobra.Command, asJSON bool, actionLabel string, planArgv []string, prompt string, pending directoryTrustReply) (ask.Decision, error) {
	token := ask.PlanToken(planArgv)
	if d, ok := ask.Resolve(directoryApprovalSource, token, "", planArgv); ok {
		if !d.Allowed() {
			return ask.Decision{}, directoryRefuse(
				"bashy approve show "+d.ApprovalID,
				"consent denied for %s (approval %s)", actionLabel, d.ApprovalID,
			)
		}
		if !humanVias[d.Via] {
			return ask.Decision{}, directoryRefuse(
				"bashy approve allow <id> from the account owner's session",
				"approval %s was decided via %q by %q, not a human consent channel (an agent cannot self-approve)",
				d.ApprovalID, d.Via, d.By,
			)
		}
		return d, nil
	}
	req, err := ask.Raise(ask.ApprovalSpec{
		Source:  directoryApprovalSource,
		Argv:    planArgv,
		Effects: []string{atlas.EffRead, atlas.EffNet, atlas.EffWrite, atlas.EffPriv},
		Prompt:  prompt,
	})
	if err != nil {
		return ask.Decision{}, directoryRefuse("bashy approve list", "raise directory consent: %v", err)
	}
	pending.ApprovalID = req.ID
	pending.Token = req.Approval.Token
	if asJSON {
		_ = json.NewEncoder(cmd.OutOrStdout()).Encode(pending)
	}
	return ask.Decision{}, &directoryExitError{
		code: weavecli.ExitInputRequired,
		msg: fmt.Sprintf("directory: consent required for %s (approval %s)\n  fix: bashy approve allow %s --token %s",
			actionLabel, req.ID, req.ID, req.Approval.Token),
	}
}

func newDirectoryIssuerCmd(asJSON *bool) *cobra.Command {
	issuerRoot := &cobra.Command{
		Use:   "issuer",
		Short: "Configure or inspect the pretrusted independent directory authority",
	}

	var urlFlag, pubFlag string
	setCmd := &cobra.Command{
		Use:   "set --url URL --public-key BASE64",
		Short: "Configure the pretrusted independent directory authority URL and Ed25519 root key",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pub, err := decodeEd25519PublicKey(pubFlag)
			if err != nil {
				return err
			}
			if err := fleet.SaveDirectoryIssuer(urlFlag, pub); err != nil {
				return directoryRefuse("bashy directory issuer set --url https://issuer.example --public-key <base64-ed25519-key>", "%v", err)
			}
			cleanURL, _, err := fleet.LoadDirectoryIssuer()
			if err != nil {
				return err
			}
			fp := card.KeyFingerprint(pub)
			b64 := base64.StdEncoding.EncodeToString(pub)
			if *asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]string{
					"status":      "configured",
					"url":         cleanURL,
					"public_key":  b64,
					"fingerprint": fp,
				})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", cleanURL, fp)
			return err
		},
	}
	setCmd.Flags().StringVar(&urlFlag, "url", "", "HTTPS (or loopback HTTP stand-in) directory authority URL")
	setCmd.Flags().StringVar(&pubFlag, "public-key", "", "base64-encoded 32-byte Ed25519 authority public key")

	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Show the configured pretrusted directory authority",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cleanURL, pub, err := fleet.LoadDirectoryIssuer()
			if err != nil {
				return err
			}
			fp := card.KeyFingerprint(pub)
			b64 := base64.StdEncoding.EncodeToString(pub)
			if *asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]string{
					"url":         cleanURL,
					"public_key":  b64,
					"fingerprint": fp,
				})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", cleanURL, fp)
			return err
		},
	}

	issuerRoot.AddCommand(setCmd, showCmd)
	return issuerRoot
}

func newDirectoryEnrollCmd(asJSON *bool) *cobra.Command {
	var issuerTokenFlag string
	cmd := &cobra.Command{
		Use:   "enroll",
		Short: "Enroll your local directory signing key at the independent authority with proof of possession and consent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			base, socialToken, paired := fleet.ResolveSocialAccount("", "")
			if !paired || socialToken == "" {
				return directoryRefuse("bashy login", "sign up or log in before enrolling a directory signing key")
			}
			cleanBase, ok := card.ValidDirectoryOrigin(base)
			if !ok {
				return directoryRefuse("bashy profile show --json", "invalid paired directory origin %q", base)
			}
			issuerURL, issuerPub, err := fleet.LoadDirectoryIssuer()
			if err != nil {
				return err
			}
			issuerToken := strings.TrimSpace(issuerTokenFlag)
			if issuerToken == "" {
				issuerToken = strings.TrimSpace(os.Getenv("BASHY_DIRECTORY_ISSUER_TOKEN"))
			}
			if issuerToken == "" {
				return directoryRefuse(
					"bashy secret exec directory-issuer/default/token=BASHY_DIRECTORY_ISSUER_TOKEN -- bashy directory enroll",
					"missing independent directory issuer authentication token",
				)
			}
			self, err := (&social.Client{BaseURL: cleanBase, Token: socialToken}).GetSelf(cmd.Context())
			if err != nil {
				return directoryRefuse("bashy profile show --json", "verify paired publisher profile: %v", err)
			}
			if !card.ValidPersonID(self.ID) || self.Cards[card.PublicAudience].DisplayName == "" {
				return directoryRefuse("bashy profile card set --public name=NAME", "set a public card name before enrolling your directory key")
			}
			signingPriv, err := directorySigningKey(cleanBase, self.ID)
			if err != nil {
				return err
			}
			signingPub := signingPriv.Public().(ed25519.PublicKey)
			issuerFP := card.KeyFingerprint(issuerPub)
			pubFP := card.KeyFingerprint(signingPub)
			intentSum := sha256.Sum256([]byte("bashy-directory-enroll-intent-v1\x00" + cleanBase + "\x00" + self.ID + "\x00" + issuerURL + "\x00" + issuerFP + "\x00" + pubFP))
			intentDigest := "sha256:" + hex.EncodeToString(intentSum[:])

			planArgv := []string{
				"directory", "enroll",
				"--directory", cleanBase,
				"--person", self.ID,
				"--issuer", issuerURL,
				"--issuer-key", issuerFP,
				"--public-key", pubFP,
				"--digest", intentDigest,
				"--social-credential", directoryTokenDigest("directory-enroll-social", socialToken),
				"--issuer-credential", directoryTokenDigest("directory-enroll-issuer", issuerToken),
			}
			prompt := fmt.Sprintf("Allow enrolling directory signing key %s for member %s (%s) on %s at authority %s (digest %s)?",
				pubFP, self.ID, self.Cards[card.PublicAudience].DisplayName, cleanBase, issuerURL, intentDigest)
			decision, err := requireDirectoryConsent(cmd, *asJSON, "directory key enrollment for "+self.ID, planArgv, prompt, directoryTrustReply{
				Status:               "consent_required",
				Action:               "enroll",
				Account:              self.ID,
				Directory:            cleanBase,
				Person:               self.ID,
				Name:                 self.Cards[card.PublicAudience].DisplayName,
				Issuer:               issuerURL,
				IssuerKeyFingerprint: issuerFP,
				PublicKeyFingerprint: pubFP,
				Digest:               intentDigest,
			})
			if err != nil {
				return err
			}
			signed, err := card.EnrollDirectoryKey(cmd.Context(), issuerURL, issuerToken, cleanBase, self.ID, issuerPub, signingPriv)
			if err != nil {
				return err
			}
			signedDigest, err := signed.Digest()
			if err != nil {
				return err
			}
			reply := directoryTrustReply{
				Status:               "enrolled",
				Action:               "enroll",
				Account:              self.ID,
				Directory:            cleanBase,
				Person:               self.ID,
				Name:                 self.Cards[card.PublicAudience].DisplayName,
				Issuer:               issuerURL,
				IssuerKeyFingerprint: issuerFP,
				PublicKeyFingerprint: pubFP,
				Serial:               signed.Serial,
				ExpiresAt:            signed.ExpiresAt.UTC().Format(time.RFC3339),
				Digest:               signedDigest,
				ApprovalID:           decision.ApprovalID,
			}
			if *asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(reply)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s serial=%d\n", cleanBase, self.ID, pubFP, signed.Serial)
			return err
		},
	}
	cmd.Flags().StringVar(&issuerTokenFlag, "issuer-token", "", "independent directory issuer bearer token (defaults to BASHY_DIRECTORY_ISSUER_TOKEN)")
	return cmd
}

func newDirectoryConfirmCmd(asJSON *bool) *cobra.Command {
	var personFlag, masterFlag string
	cmd := &cobra.Command{
		Use:   "confirm [--person PROFILE_ID | PROFILE_ID]",
		Short: "Verify a directory publisher against the pretrusted authority and persist the approved key after human digest consent",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			person := strings.TrimSpace(personFlag)
			if person == "" && len(args) == 1 {
				person = strings.TrimSpace(args[0])
			}
			if !card.ValidPersonID(person) {
				return directoryRefuse("bashy directory confirm --person <profile-id>", "a valid publisher --person <profile-id> is required")
			}
			pairedBase, buyerToken, paired := fleet.ResolveSocialAccount("", "")
			if !paired || buyerToken == "" {
				return directoryRefuse("bashy login", "sign up or log in before confirming a directory publisher for contact or installation")
			}
			cleanPairedBase, ok := card.ValidDirectoryOrigin(pairedBase)
			if !ok {
				return directoryRefuse("bashy profile show --json", "invalid paired directory origin %q", pairedBase)
			}
			targetBase := cleanPairedBase
			if strings.TrimSpace(masterFlag) != "" {
				cleanMaster, valid := card.ValidDirectoryOrigin(masterFlag)
				if !valid {
					return directoryRefuse("bashy directory confirm --person "+person, "invalid --master directory origin %q", masterFlag)
				}
				if cleanMaster != cleanPairedBase {
					return directoryRefuse("bashy directory confirm --person "+person, "--master %q does not match your paired directory %q", cleanMaster, cleanPairedBase)
				}
				targetBase = cleanMaster
			}
			buyerSelf, err := (&social.Client{BaseURL: cleanPairedBase, Token: buyerToken}).GetSelf(cmd.Context())
			if err != nil {
				return directoryRefuse("bashy profile show --json", "verify buyer account before confirming publisher: %v", err)
			}
			if !card.ValidPersonID(buyerSelf.ID) {
				return directoryRefuse("bashy profile show --json", "buyer account returned an invalid profile ID")
			}
			issuerURL, issuerPub, err := fleet.LoadDirectoryIssuer()
			if err != nil {
				return err
			}
			listing, enrollment, enrollDigest, err := fleet.VerifyDirectoryPublisherEnrollment(cmd.Context(), targetBase, person)
			if err != nil {
				return err
			}
			issuerFP := card.KeyFingerprint(issuerPub)
			pubFP := card.KeyFingerprint(listing.PublicKey)
			expStr := enrollment.ExpiresAt.UTC().Format(time.RFC3339)

			planArgv := []string{
				"directory", "confirm",
				"--account", buyerSelf.ID,
				"--credential", directoryTokenDigest("directory-confirm-buyer", buyerToken),
				"--directory", targetBase,
				"--person", person,
				"--issuer", issuerURL,
				"--issuer-key", issuerFP,
				"--public-key", pubFP,
				"--serial", strconv.FormatUint(enrollment.Serial, 10),
				"--expires-at", expStr,
				"--digest", enrollDigest,
			}
			prompt := fmt.Sprintf("Trust verified directory publisher %s (%s) at %s with key %s verified by %s (serial %d, digest %s)?",
				listing.Name, person, targetBase, pubFP, issuerURL, enrollment.Serial, enrollDigest)
			decision, err := requireDirectoryConsent(cmd, *asJSON, "trusting directory publisher "+person+" ("+enrollDigest+")", planArgv, prompt, directoryTrustReply{
				Status:               "consent_required",
				Action:               "confirm",
				Account:              buyerSelf.ID,
				Directory:            targetBase,
				Person:               person,
				Name:                 listing.Name,
				App:                  listing.App,
				Source:               listing.Source,
				Issuer:               issuerURL,
				IssuerKeyFingerprint: issuerFP,
				PublicKeyFingerprint: pubFP,
				Serial:               enrollment.Serial,
				ExpiresAt:            expStr,
				Digest:               enrollDigest,
			})
			if err != nil {
				return err
			}
			if err := fleet.SaveTrustedDirectoryContact(targetBase, person, listing.PublicKey); err != nil {
				return err
			}
			reply := directoryTrustReply{
				Status:               "confirmed",
				Action:               "confirm",
				Account:              buyerSelf.ID,
				Directory:            targetBase,
				Person:               person,
				Name:                 listing.Name,
				App:                  listing.App,
				Source:               listing.Source,
				Issuer:               issuerURL,
				IssuerKeyFingerprint: issuerFP,
				PublicKeyFingerprint: pubFP,
				Serial:               enrollment.Serial,
				ExpiresAt:            expStr,
				Digest:               enrollDigest,
				ApprovalID:           decision.ApprovalID,
			}
			if *asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(reply)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s confirmed (%s)\n", targetBase, person, pubFP, enrollDigest)
			return err
		},
	}
	cmd.Flags().StringVar(&personFlag, "person", "", "directory member profile ID to verify and trust")
	cmd.Flags().StringVar(&masterFlag, "master", "", "paired directory origin URL")
	return cmd
}
