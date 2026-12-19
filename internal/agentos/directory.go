package agentos

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/qiangli/yoke/pkg/feed"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/social/card"
	"github.com/spf13/cobra"
)

func directorySigningKey(base, personID string) (ed25519.PrivateKey, error) {
	cleanBase, ok := card.ValidDirectoryOrigin(base)
	if !ok {
		cleanBase = strings.TrimRight(strings.TrimSpace(base), "/")
	}
	return feed.LoadOrCreateKey(filepath.Join(feed.KeyDir(), "directory", fmt.Sprintf("%x", sha256.Sum256([]byte(cleanBase+"\x00"+personID)))))
}

func newDirectoryCmd() *cobra.Command {
	var public, asJSON bool
	var app, approved, pack, repo, packURL string
	root := &cobra.Command{Use: "directory", Short: "Publish, verify and find member cards and apps", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().BoolVar(&asJSON, "json", false, "machine-readable output")
	publish := &cobra.Command{Use: "publish --public --app NAME", Short: "List your public card and a registered shaped app", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if !public || app == "" {
			return errors.New("publishing requires --public and --app NAME")
		}
		base, token, _ := fleet.ResolveSocialAccount("", "")
		if token == "" {
			return errors.New("sign up or log in before publishing")
		}
		a, ok := fleet.New().App(app)
		if !ok || !a.IsShaped() || a.IsRetired() {
			return fmt.Errorf("no active shaped app %q", app)
		}
		client := social.Client{BaseURL: base, Token: token}
		p, err := client.GetSelf(cmd.Context())
		if err != nil {
			return err
		}
		if p.Cards[card.PublicAudience].DisplayName == "" {
			return errors.New("set a public name with bashy profile card set --public name=NAME")
		}
		key, err := directorySigningKey(base, p.ID)
		if err != nil {
			return err
		}
		if (pack != "" || repo != "" || packURL != "") && (approved == "" || pack == "" || (repo == "") == (packURL == "")) {
			return errors.New("run bashy directory publish --public --app NAME --approved ID --pack public/data.json with either --repo OWNER/REPO or --pack-url URL")
		}
		var release fleet.DirectoryRelease
		if approved != "" {
			release.Snapshot, err = approvedSource(cmd.Context(), a.Name, approved)
			if err != nil {
				return err
			}
		}
		listing := card.NewListing(base, p, a.Name, a.Label).Sign(key)
		release.Source = listing.Source
		if pack != "" {
			if err := release.ExternalizePack(cmd.Context(), pack, packPublisher(cmd.Context(), repo, packURL)); err != nil {
				return err
			}
		}
		if err = client.PublishListing(cmd.Context(), listing); err != nil {
			return err
		}
		if approved != "" {
			if err = publishApproved(cmd.Context(), key, token, release); err != nil {
				return err
			}
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(listing)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), listing.ProfileURL, listing.Source)
		return err
	}}
	publish.Example = "  bashy directory publish --public --app tracker --approved ID --pack public/data.json --repo OWNER/REPO"
	publish.Flags().StringVar(&pack, "pack", "", "approved public JSON file to host separately. Keep private records out of public files")
	publish.Flags().StringVar(&repo, "repo", "", "publish the pack to your existing public GitHub repository OWNER/REPO")
	publish.Flags().StringVar(&packURL, "pack-url", "", "instead use an exact copy already hosted at a public HTTPS URL")
	publish.Flags().StringVar(&approved, "approved", "", "publish the active approved candidate ID as a signed source snapshot")
	publish.Flags().BoolVar(&public, "public", false, "opt in to public discovery")
	publish.Flags().StringVar(&app, "app", "", "registered shaped app")
	var master string
	search := &cobra.Command{Use: "search NEED --master URL", Short: "Find public member and app listings by need without signing in", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		matches, err := social.SearchDirectory(cmd.Context(), master, strings.Join(args, " "))
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(matches)
		}
		for _, m := range matches {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s (%s) %s\n%s %s\n", m.Name, m.Person, m.ProfileURL, m.App, m.Source); err != nil {
				return err
			}
		}
		return nil
	}}
	search.Flags().StringVar(&master, "master", "", "satellite URL")
	root.AddCommand(publish, search, newDirectoryIssuerCmd(&asJSON), newDirectoryEnrollCmd(&asJSON), newDirectoryConfirmCmd(&asJSON))
	return root
}
