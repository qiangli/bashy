package agentos

import (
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

func newDirectoryCmd() *cobra.Command {
	var public, asJSON bool
	var app string
	root := &cobra.Command{Use: "directory", Short: "Publish and find member cards and apps", SilenceUsage: true, SilenceErrors: true}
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
		key, err := feed.LoadOrCreateKey(filepath.Join(feed.KeyDir(), "directory", fmt.Sprintf("%x", sha256.Sum256([]byte(base+"\x00"+p.ID)))))
		if err != nil {
			return err
		}
		listing := card.NewListing(base, p, a.Name, a.Label).Sign(key)
		if err = client.PublishListing(cmd.Context(), listing); err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(listing)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), listing.ProfileURL, listing.Source)
		return err
	}}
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
	root.AddCommand(publish, search)
	return root
}
