package agentos

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/social/card"
)

// Use the same local owner line as shape approve. Export only tracked files
// from the active commit, never the working directory or the private ledger.
func approvedSource(ctx context.Context, app, id string) (fleet.ShapedSnapshot, error) {
	var empty fleet.ShapedSnapshot
	service, err := shapePromotionService(app)
	if err != nil {
		return empty, err
	}
	user := strings.TrimSpace(os.Getenv("BASHY_PRINCIPAL"))
	if user == "" {
		return empty, errors.New("set BASHY_PRINCIPAL to the approving owner")
	}
	if line := siteHostOwnerLine(); line != "" && shapeLocalOnHostLine(app, user, line) {
		user = line
	}
	service.App.Owner = user
	caller := shape.Caller{Principal: user, RepresentedUser: user, Tier: "owner"}
	c, err := service.Show(ctx, caller, id)
	if err != nil {
		return empty, err
	}
	if c.ID != id || c.Status != shape.Approved || c.Rev == "" {
		return empty, fmt.Errorf("approve the candidate first with bashy shape approve %s %s", app, id)
	}
	snapshot, err := service.PullSource(ctx, caller)
	if err != nil {
		return empty, err
	}
	if snapshot.Revision != c.Rev {
		return empty, fmt.Errorf("candidate is no longer active; check bashy shape status %s", app)
	}
	return fleet.ShapedSnapshot{Revision: c.Rev, Files: snapshot.Files}, nil
}

func publishApproved(ctx context.Context, listing card.SignedListing, key ed25519.PrivateKey, token string, snapshot fleet.ShapedSnapshot) error {
	release, err := (fleet.DirectoryRelease{Source: listing.Source, Snapshot: snapshot}).Sign(key)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(release)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, listing.Source+"/release", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := social.AccountHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("publish approved snapshot: %s", resp.Status)
	}
	return nil
}
