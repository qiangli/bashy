package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func request(h http.Handler, method, path string, values url.Values, staff bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if staff {
		req.SetBasicAuth("staff", "test-passcode")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestPickupOrderAndStaffView(t *testing.T) {
	data := t.TempDir()
	s, err := openShop(assets, data, "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	if w := request(h, "GET", "/", nil, false); w.Code != 200 || !strings.Contains(w.Body.String(), "Used, good condition") {
		t.Fatalf("catalog: %d %s", w.Code, w.Body)
	}

	form := url.Values{"name": {"Taylor"}, "contact": {"taylor@example.test"}, "qty_lamp": {"3"}, "qty_basket": {"1"}}
	if w := request(h, "POST", "/order", form, false); w.Code != 400 {
		t.Fatalf("out-of-stock order: %d %s", w.Code, w.Body)
	}
	if len(s.records.Orders) != 0 {
		t.Fatal("refused order changed the records")
	}
	form.Set("qty_lamp", "2")
	if w := request(h, "POST", "/order", form, false); w.Code != 200 {
		t.Fatalf("pickup order: %d %s", w.Code, w.Body)
	}
	reopened, err := openShop(assets, data, "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	if inventory := reopened.inventory(); inventory[1].Stock != 0 || inventory[2].Stock != 3 {
		t.Fatalf("saved stock: %+v", inventory)
	}
	h = reopened.handler()
	if w := request(h, "GET", "/staff", nil, false); w.Code != 401 || strings.Contains(w.Body.String(), "Taylor") {
		t.Fatalf("public staff view: %d %s", w.Code, w.Body)
	}
	if w := request(h, "GET", "/staff", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), "$63.00") || !strings.Contains(w.Body.String(), "Taylor") {
		t.Fatalf("staff orders: %d %s", w.Code, w.Body)
	}
}

func TestBookingHoursAndCapacity(t *testing.T) {
	s, err := openShop(assets, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	sunday := time.Now().AddDate(0, 0, 7)
	for sunday.Weekday() != time.Sunday {
		sunday = sunday.AddDate(0, 0, 1)
	}
	form := url.Values{"name": {"Taylor"}, "contact": {"taylor@example.test"}, "date": {sunday.Format(time.DateOnly)}}
	if w := request(h, "POST", "/book", form, false); w.Code != 400 {
		t.Fatalf("closed-day booking: %d %s", w.Code, w.Body)
	}
	monday := sunday.AddDate(0, 0, 1).Format(time.DateOnly)
	form.Set("date", monday)
	for range s.catalog.BookingsPerDay {
		if w := request(h, "POST", "/book", form, false); w.Code != 200 {
			t.Fatalf("open-day booking: %d %s", w.Code, w.Body)
		}
	}
	if w := request(h, "POST", "/book", form, false); w.Code != 409 {
		t.Fatalf("full-day booking: %d %s", w.Code, w.Body)
	}
	if w := request(h, "GET", "/staff", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), monday) {
		t.Fatalf("staff bookings: %d %s", w.Code, w.Body)
	}
}

func TestAgentReadyCatalogAndOrderRecord(t *testing.T) {
	data := t.TempDir()
	sellerOrders := t.TempDir()
	s, err := openShop(assets, data, "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	s.ordersDir = sellerOrders
	fixed := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return fixed }
	h := s.handler()

	agents := request(h, "GET", "/agents.txt", nil, false)
	if agents.Code != 200 || !strings.Contains(agents.Body.String(), "json: /catalog.json") ||
		!strings.Contains(agents.Body.String(), "## For agents {#agents}") ||
		agents.Header().Get("Bashy-Shaped") == "" {
		t.Fatalf("agents.txt: %d %s", agents.Code, agents.Body)
	}

	skill := request(h, "GET", "/skill.md", nil, false)
	idx := request(h, "GET", "/.well-known/agent-skills/index.json", nil, false)
	sum := sha256.Sum256(skill.Body.Bytes())
	if skill.Code != 200 || idx.Code != 200 || !strings.Contains(idx.Body.String(), hex.EncodeToString(sum[:])) {
		t.Fatalf("skill/index mismatch: %d %s / %d %s", skill.Code, skill.Body, idx.Code, idx.Body)
	}

	catResp := request(h, "GET", "/catalog.json", nil, false)
	var cat struct {
		Schema        string
		Shop          string
		Terms         string
		OrderEndpoint string `json:"order_endpoint"`
		Items         []item
	}
	if catResp.Code != 200 || json.Unmarshal(catResp.Body.Bytes(), &cat) != nil ||
		cat.Schema != catalogSchema || cat.OrderEndpoint != "/orders" || cat.Terms == "" || len(cat.Items) != 3 {
		t.Fatalf("catalog.json: %d %s", catResp.Code, catResp.Body)
	}

	postJSON := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	for _, bad := range []struct{ body, fix string }{
		{`{`, "POST /orders"},
		{`{"buyer":{"name":"Taylor"},"lines":[{"id":"basket","quantity":1}]}`, "buyer.contact"},
		{`{"buyer":{"name":"Taylor","contact":"t@example.test"},"lines":[]}`, "/catalog.json"},
		{`{"buyer":{"name":"Taylor","contact":"t@example.test"},"lines":[{"id":"unknown","quantity":1}]}`, "/catalog.json"},
		{`{"buyer":{"name":"Taylor","contact":"t@example.test"},"lines":[{"id":"lamp","quantity":9}]}`, "/catalog.json"},
	} {
		w := postJSON(bad.body)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), bad.fix) {
			t.Fatalf("bad order %s: %d %s (want fix %q)", bad.body, w.Code, w.Body, bad.fix)
		}
	}

	okResp := postJSON(`{"buyer":{"name":"Taylor","contact":"taylor@example.test"},"lines":[{"id":"basket","quantity":2}],"approval_id":"req-1"}`)
	if okResp.Code != http.StatusCreated {
		t.Fatalf("POST /orders: %d %s", okResp.Code, okResp.Body)
	}
	var rec orderRecord
	if err := json.Unmarshal(okResp.Body.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Schema != orderSchema || !strings.HasPrefix(rec.ID, "ord-") || rec.Status != "open" ||
		rec.Kind != "pickup" || rec.TotalCents != 3000 || rec.ApprovalID != "req-1" ||
		len(rec.Lines) != 1 || rec.Lines[0].ID != "basket" || rec.Lines[0].Quantity != 2 {
		t.Fatalf("order record: %+v", rec)
	}
	for _, dir := range []string{filepath.Join(data, "orders"), sellerOrders} {
		raw, err := os.ReadFile(filepath.Join(dir, rec.ID+".json"))
		if err != nil {
			t.Fatalf("missing saved order in %s: %v", dir, err)
		}
		var saved orderRecord
		if json.Unmarshal(raw, &saved) != nil || saved.ID != rec.ID || saved.TotalCents != 3000 {
			t.Fatalf("saved order in %s: %s", dir, raw)
		}
	}
	afterCat := request(h, "GET", "/catalog.json", nil, false)
	if json.Unmarshal(afterCat.Body.Bytes(), &cat) != nil || cat.Items[2].Stock != 2 {
		t.Fatalf("stock did not decrement: %+v", cat.Items)
	}
}
