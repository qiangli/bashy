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

	"github.com/qiangli/yoke/pkg/feed"
	"github.com/qiangli/yoke/pkg/feed/gitstore"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/appserver"
	"github.com/qiangli/yoke/pkg/social"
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
	if err := checkPublishedData(app, snapshot.Files); err != nil {
		return empty, err
	}
	return fleet.ShapedSnapshot{Revision: c.Rev, Files: snapshot.Files}, nil
}

// A signed listing serves releases. It cannot relay a live owner's records.
// Never silently change the data policy on a buyer's machine.
func checkPublishedData(app string, files []fleet.SnapshotFile) error {
	for _, file := range files {
		if file.Path != appserver.File {
			continue
		}
		m, err := appserver.Parse(file.Content)
		if err != nil {
			return fmt.Errorf("check %s before publishing with bashy app show %s: %w", file.Path, app, err)
		}
		if m.Copy.DataMode() == appserver.DataUpstream {
			return fmt.Errorf("a directory listing has no live owner data route. For independent copies run bashy shape wish %s 'Keep records on each copy with copy.data=own', then review and approve the change before publishing", app)
		}
	}
	return nil
}

func packPublisher(ctx context.Context, repo, hosted string) func(string, []byte) (string, error) {
	return func(name string, content []byte) (string, error) {
		if hosted != "" {
			return hosted, nil
		}
		remote := "https://github.com/" + repo
		owner, project, ok := gitstore.GitHubRepository(remote)
		if !ok || owner+"/"+project != repo {
			return "", errors.New("use --repo OWNER/REPO for your public GitHub repository")
		}
		if err := feed.PutGitStoreFile(ctx, remote, name, content); err != nil {
			return "", fmt.Errorf("check GitHub repository access and retry bashy directory publish: %w", err)
		}
		return "https://raw.githubusercontent.com/" + repo + "/HEAD/" + name, nil
	}
}

func publishApproved(ctx context.Context, key ed25519.PrivateKey, token string, unsigned fleet.DirectoryRelease) error {
	release, err := unsigned.Sign(key)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(release)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, release.Source+"/release", bytes.NewReader(raw))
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
