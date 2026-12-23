package agentos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social/card"
)

func TestDirectoryItemCLI(t *testing.T) {
	hub := cloudboxfake.New(t)
	const email = "seller@example.invalid"
	token := hub.AddOwner(email)
	hub.SeedProfile(email, card.Profile{ID: "seller", Cards: map[string]card.Card{"public": {DisplayName: "Seller"}}})
	home := setupDirectoryHomeForTest(t, hub.URL(), "seller", email, token)
	t.Setenv("BASHY_CLOUDBOX_URL", hub.URL())
	t.Setenv("BASHY_API_KEY", "")
	file := filepath.Join(home, "item.json")
	item := card.Item{ID: "lamp", Title: "Desk lamp", PriceCents: 900, Currency: "USD", Condition: "used", Area: "North", Expires: time.Now().UTC().Add(time.Hour), OrderURL: "https://shop.example/catalog.json"}
	raw, _ := json.Marshal(item)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"publish", "--item", file}, {"publish", "--public", "--item", file, "--app", "shop"}, {"withdraw"}, {"search", "lamp", "--area", "North"}} {
		if _, err := runDirectoryCmdInHome(t, home, token, "", args...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, verb := range []string{"publish", "withdraw"} {
		args := []string{verb, "--item", file, "--json"}
		want := 0
		if verb == "publish" {
			args = append(args, "--public")
			want = 1
		}
		if _, err := runDirectoryCmdInHome(t, home, token, "", args...); err != nil {
			t.Fatal(err)
		}
		out, err := runDirectoryCmdInHome(t, t.TempDir(), "", "", "search", "lamp", "--master", hub.URL(), "--item", "--area", "north", "--max-cents", "900", "--json")
		var rows []card.SignedItem
		if err != nil || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != want {
			t.Fatalf("%s: %s %v", verb, out, err)
		}
	}
}
