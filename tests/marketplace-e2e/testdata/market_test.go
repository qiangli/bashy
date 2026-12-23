package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/social/card"
)

func TestMarketPickup(t *testing.T) {
	t.Setenv("BASHY_APPS_TEST_ALLOW_PRIVATE", "1")
	t.Setenv("STOREFRONT_DATA", "")
	root := t.TempDir()
	t.Setenv("BASHY_HOME", root)
	ctx := t.Context()
	hub := cloudboxfake.New(t)
	// Observe every request at the public boundary, including any request
	// that never appears in search. Only a signed pointer may cross it.
	audit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != card.ItemPath {
			t.Errorf("unexpected hub request %s: %v", r.URL, err)
		}
		if r.Method == "GET" {
			if len(raw) != 0 || r.Header.Get("Authorization") != "" || r.URL.RawQuery != "need=lamp" {
				t.Error("unexpected buyer data at hub")
			}
		} else {
			s, err := card.DecodeItem(raw, hub.URL(), time.Now())
			if err != nil || s.Item.Title != "Desk lamp" || s.Item.ID != "lamp" {
				t.Errorf("unexpected pointer: %v", err)
			}
			for _, private := range []string{"catalog-only", "buyer@example.invalid", "Pickup Guest", "total_cents", "lines", "contact", "qty_lamp", "dhnt.order"} {
				if bytes.Contains(raw, []byte(private)) {
					t.Errorf("private data sent to hub: %s", private)
				}
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		hub.Master.Config.Handler.ServeHTTP(w, r)
	}))
	defer audit.Close()
	hub.Master.URL = audit.URL

	var posts atomic.Int32
	type seller struct {
		client  social.Client
		listing card.SignedItem
		origin  string
		reads   atomic.Int32
	}
	publish := func(person string, advertised, actual int64) *seller {
		t.Helper()
		s := new(seller)
		shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method + " " + r.URL.Path {
			case "GET /catalog.json":
				s.reads.Add(1)
				extra := ""
				if person == "shop" {
					extra = `,{"id":"other","name":"catalog-only","stock":4,"price_cents":500}`
				}
				fmt.Fprintf(w, `{"title":"catalog-only","currency":"USD","order_url":"/api/orders","items":[{"id":"lamp","name":"Desk lamp","stock":1,"price_cents":%d}%s]}`, actual, extra)
			case "POST /api/orders":
				posts.Add(1)
				if person != "solo" || r.FormValue("contact") != "buyer@example.invalid" || r.FormValue("max_cents") != "900" || r.FormValue("qty_lamp") != "1" {
					t.Error("wrong reservation")
				}
				json.NewEncoder(w).Encode(pickupOrder{Schema: pickupSchema, ID: r.FormValue("id"), Kind: "pickup", Status: "open", CreatedAt: time.Now().UTC().Format(time.RFC3339), Currency: "USD", Total: actual, Lines: []pickupLine{{ID: "lamp", Name: "Desk lamp", Quantity: 1, Price: actual}}})
			default:
				t.Errorf("unexpected seller route %s", r.URL)
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(shop.Close)
		s.origin = shop.URL
		email := person + "@example.invalid"
		s.client = social.Client{BaseURL: hub.URL(), Token: hub.AddOwner(email)}
		hub.SeedProfile(email, card.Profile{ID: person, Cards: map[string]card.Card{"public": {DisplayName: person}}})
		_, key, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		l := card.ItemListing{Origin: hub.URL(), Person: person, Name: person, Item: card.Item{ID: "lamp", Title: "Desk lamp", Condition: "used", Area: "North", PriceCents: advertised, Currency: "USD", Expires: time.Now().UTC().Add(time.Hour), OrderURL: shop.URL + "/catalog.json"}}
		s.listing = l.Sign(key)
		if err := s.client.PublishItem(ctx, s.listing); err != nil {
			t.Fatal(err)
		}
		return s
	}
	shop := publish("shop", 700, 1200)
	solo := publish("solo", 1100, 900)
	search := func() []card.SignedItem {
		t.Helper()
		rows, err := social.SearchItems(ctx, hub.URL(), card.ItemFilter{Need: "lamp"})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := search()
	if len(rows) != 2 {
		t.Fatalf("wanted both sellers, got %d", len(rows))
	}
	var origins []string
	for _, row := range rows {
		origins = append(origins, strings.TrimSuffix(row.Item.OrderURL, "/catalog.json"))
	}
	offers, err := shoppingCompare("lamp", origins, 1500)
	if err != nil || len(offers) != 2 || shop.reads.Load() != 1 || solo.reads.Load() != 1 || offers[0].Source != solo.origin || offers[0].Price != 900 || offers[1].Price != 1200 {
		t.Fatalf("seller recheck: %+v %v", offers, err)
	}
	chosen := offers[0]
	requests := 0
	state := "pending"
	var need map[string]any
	decision := func(args []string, _ Limits, _ bool) (map[string]any, error) {
		if args[2] == "request" {
			requests++
			need = map[string]any{}
			for i, arg := range args {
				switch arg {
				case "--kind", "--key", "--title":
					need[arg[2:]] = args[i+1]
				case "--risk", "--ref":
					field := arg[2:]
					if field == "ref" {
						field = "refs"
					}
					need[field] = []any{args[i+1]}
				}
			}
			return nil, nil
		}
		if need == nil {
			return nil, errors.New("no decision yet")
		}
		return map[string]any{"id": "budget", "source": "needs", "state": state, "need": need, "decision": map[string]any{"option_id": "yes"}}, nil
	}
	home := root + "/apps"
	place := func() (any, error) {
		return shoppingPlace(home, "bashy", chosen.Source, chosen.ID, "Pickup Guest", "buyer@example.invalid", "", "", 1, chosen.Price, false, decision)
	}
	pending, err := place()
	preview, ok := pending.(map[string]any)
	if err != nil || !ok || preview["approval_id"] != "budget" || requests != 1 || posts.Load() != 0 || !strings.Contains(fmt.Sprint(need["title"]), "USD 9.00") {
		t.Fatalf("budget: %v %v", pending, err)
	}
	state = "allow"
	result, err := place()
	receipt, ok := result.(pickupOrder)
	if err != nil || !ok || receipt.Total != 900 || receipt.Status != "open" || requests != 1 || posts.Load() != 1 {
		t.Fatalf("receipt: %v %v", result, err)
	}
	if err := runShopping("order", []string{"close", receipt.ID, "--json"}); err != nil {
		t.Fatal(err)
	}
	orders, err := shoppingOrders(home, "", true)
	if err != nil || len(orders) != 1 || orders[0].ID != receipt.ID || orders[0].Status != "closed" {
		t.Fatalf("close: %v %v", orders, err)
	}
	if err := solo.client.WithdrawItem(ctx, solo.listing); err != nil {
		t.Fatal(err)
	}
	if remaining := search(); len(remaining) != 1 || remaining[0].Person != "shop" {
		t.Fatalf("after withdrawal: %v", remaining)
	}
}
