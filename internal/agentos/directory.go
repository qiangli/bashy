package agentos

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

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
	var public, asJSON, items bool
	var itemFile, withdrawFile string
	var filter card.ItemFilter
	var app, approved, pack, repo, packURL string
	root := &cobra.Command{Use: "directory", Short: "Publish, verify and find member cards, apps and items", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().BoolVar(&asJSON, "json", false, "machine-readable output")
	publish := &cobra.Command{Use: "publish --public (--app NAME | --item FILE)", Short: "List your public card and a registered shaped app or item", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("item") {
			if !public || app != "" || approved != "" || pack != "" || repo != "" || packURL != "" {
				return errors.New("use --public --item FILE without app or release flags")
			}
			return writeDirectoryItem(cmd, itemFile, false, asJSON)
		}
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
	publish.Flags().StringVar(&itemFile, "item", "", "public item JSON file")
	publish.Flags().StringVar(&app, "app", "", "registered shaped app")
	var master string
	search := &cobra.Command{Use: "search NEED --master URL", Short: "Find public member and app listings by need without signing in", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		need := strings.Join(args, " ")
		if items {
			if cmd.Flags().Changed("max-cents") && filter.MaxCents <= 0 {
				return errors.New("expected positive --max-cents")
			}
			filter.Need = need
			return searchDirectoryItems(cmd, master, filter, asJSON)
		}
		if cmd.Flags().Changed("area") || cmd.Flags().Changed("max-cents") {
			return errors.New("price and area filters require --item")
		}
		matches, err := social.SearchDirectory(cmd.Context(), master, need)
		if err != nil {
			return err
		}
		rows := directoryAgents(cmd.Context(), master, need, matches)
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(rows)
		}
		for _, m := range rows {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s (%s) %s\n%s %s\n", m.Name, m.Person, m.ProfileURL, m.App, m.Source); err != nil {
				return err
			}
			for _, a := range m.Agents {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  %s (%s)\n", a.Name, a.Source); err != nil {
					return err
				}
			}
		}
		return nil
	}}
	search.Flags().StringVar(&master, "master", "", "satellite URL")
	search.Flags().BoolVar(&items, "item", false, "find items for sale")
	search.Flags().StringVar(&filter.Area, "area", "", "match coarse area")
	search.Flags().Int64Var(&filter.MaxCents, "max-cents", 0, "inclusive item price limit in cents")
	withdraw := &cobra.Command{Use: "withdraw --item FILE", Short: "Withdraw your current item using its original JSON", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return writeDirectoryItem(cmd, withdrawFile, true, asJSON) }}
	withdraw.Flags().StringVar(&withdrawFile, "item", "", "original public item JSON file")
	root.AddCommand(publish, search, withdraw, newDirectoryIssuerCmd(&asJSON), newDirectoryEnrollCmd(&asJSON), newDirectoryConfirmCmd(&asJSON))
	return root
}

// Keep the signed projection intact. Only the offer is authenticated.
type directoryRow struct {
	card.SignedListing
	Agents []directoryAgent `json:"agents,omitempty"`
}

type directoryAgent struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	card.Offer
}

// SearchDirectory verifies the entire batch before any anonymous card read.
func directoryAgents(ctx context.Context, base, need string, listings []card.SignedListing) []directoryRow {
	client := social.Client{BaseURL: strings.TrimRight(strings.TrimSpace(base), "/")}
	cards := map[string][]card.AgentEntry{}
	rows := make([]directoryRow, len(listings))
	for i, l := range listings {
		row := &rows[i]
		row.SignedListing = l
		if len(l.Offers) == 0 {
			continue
		}
		entries, seen := cards[l.Person]
		if !seen {
			if v, err := client.GetProfile(ctx, l.Person); err == nil && v.ID == l.Person {
				entries = v.Card.Agents
			}
			cards[l.Person] = entries
		}
		offers := matchingOffers(l, need)
		for j, offer := range offers {
			if slices.ContainsFunc(offers[:j], func(prev card.Offer) bool { return sameOffer(prev, offer) }) {
				continue
			}
			before := len(row.Agents)
			for _, entry := range entries {
				if strings.TrimSpace(entry.Name) == "" || !sameOffer(card.Offer{Skills: entry.Skills, Terms: entry.Terms}, offer) {
					continue
				}
				row.Agents = append(row.Agents, directoryAgent{entry.Name, "unsigned public card", offer})
			}
			if len(row.Agents) == before {
				row.Agents = append(row.Agents, directoryAgent{"unresolved", "unsigned public card", offer})
			}
		}
	}
	return rows
}

func sameOffer(a, b card.Offer) bool {
	return slices.Equal(a.Skills, b.Skills) && (a.Terms == b.Terms || a.Terms != nil && b.Terms != nil && *a.Terms == *b.Terms)
}

// The directory searches whole words across a listing. Narrow the contacts
// by skill when possible, retaining all offers for a sponsor-only search.
func matchingOffers(l card.SignedListing, need string) []card.Offer {
	words := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	query := words(need)
	var matches []card.Offer
	for _, offer := range l.Offers {
		fields := append([]string{l.Person, l.Name, l.Bio, l.App, l.Label}, l.Tags...)
		for _, skill := range offer.Skills {
			fields = append(fields, skill.Sentence)
		}
		index := words(strings.Join(fields, " "))
		if !slices.ContainsFunc(query, func(w string) bool { return !slices.Contains(index, w) }) {
			matches = append(matches, offer)
		}
	}
	if len(matches) == 0 {
		return l.Offers
	}
	return matches
}
