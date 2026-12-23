package agentos

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/social/card"
	"github.com/spf13/cobra"
)

func readDirectoryItem(file string) (card.Item, error) {
	var item card.Item
	if file == "" {
		return item, errors.New("supply --item FILE")
	}
	f, err := os.Open(file)
	if err != nil {
		return item, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, card.MaxItemBytes+1))
	if err != nil {
		return item, err
	}
	if len(raw) > card.MaxItemBytes {
		return item, errors.New("oversized item file")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(&item); err != nil {
		return item, err
	}
	if d.Decode(new(any)) != io.EOF {
		return item, errors.New("expected one item")
	}
	return item, nil
}

func writeDirectoryItem(cmd *cobra.Command, file string, withdraw, asJSON bool) error {
	item, err := readDirectoryItem(file)
	if err != nil {
		return err
	}
	base, token, _ := fleet.ResolveSocialAccount("", "")
	if token == "" {
		return errors.New("sign up or log in to change a directory item")
	}
	origin, ok := card.ValidDirectoryOrigin(base)
	if !ok {
		return errors.New("invalid directory origin")
	}
	client := social.Client{BaseURL: origin, Token: token}
	p, err := client.GetSelf(cmd.Context())
	if err != nil {
		return err
	}
	key, err := directorySigningKey(origin, p.ID)
	if err != nil {
		return err
	}
	listing := card.ItemListing{Origin: origin, Person: p.ID, Name: p.Cards[card.PublicAudience].DisplayName, Item: item}
	signed := listing.Sign(key)
	write := client.PublishItem
	if withdraw {
		write = client.WithdrawItem
	}
	if err = write(cmd.Context(), signed); err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(signed)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), p.ID, item.ID)
	return err
}

func searchDirectoryItems(cmd *cobra.Command, base string, q card.ItemFilter, asJSON bool) error {
	rows, err := social.SearchItems(cmd.Context(), base, q)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(rows)
	}
	for _, row := range rows {
		i := row.Item
		if _, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s %d.%02d (%s, %s) %s %s %s\n", i.Title, i.Currency, i.PriceCents/100, i.PriceCents%100, i.Condition, i.Area, row.Person, i.ID, i.OrderURL); err != nil {
			return err
		}
	}
	return nil
}
