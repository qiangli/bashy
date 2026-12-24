package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// as sends one request under the console with the facet headers the
// console would set ("" facet = no headers). A body starting with { is
// sent as JSON, anything else as a form.
func as(h http.Handler, facet, groups, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	switch {
	case strings.HasPrefix(body, "{"):
		r.Header.Set("Content-Type", "application/json")
	case body != "":
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if facet != "" {
		r.Header.Set("X-Bashy-Facet", facet)
		r.Header.Set("X-Bashy-Principal", facet+":test")
	}
	if groups != "" {
		r.Header.Set("X-Bashy-Groups", groups)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// shopWith opens the shop with the test shop's data and, if not empty, the
// given facets.json; no staff passcode.
func shopWith(t *testing.T, facets string) *shop {
	t.Helper()
	source := fstest.MapFS{}
	for _, name := range []string{"catalog.json", "facets.json"} {
		b, err := fs.ReadFile(testShop, name)
		if err != nil {
			t.Fatal(err)
		}
		source[name] = &fstest.MapFile{Data: b}
	}
	if facets != "" {
		source["facets.json"] = &fstest.MapFile{Data: []byte(facets)}
	}
	s, err := openShop(source, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func nextMonday() string {
	d := time.Now().AddDate(0, 0, 7)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	return d.Format(time.DateOnly)
}

const lampOrder = "id=" + "abababababababababababababababababababababababababababababababab" + "&name=Ana&contact=ana%40example.test&qty_lamp=1&max_cents=2400"

func TestBlueprintResolve(t *testing.T) {
	s := shopWith(t, "")
	for _, tc := range []struct {
		k             caller
		want, dormant string
	}{
		{caller{Facet: "owner"}, "owner", ""},
		{caller{Facet: "member", Groups: []string{"clerk"}}, "member", "clerk"},
		{caller{Facet: "member", Groups: []string{"friends"}}, "member", ""},
		{caller{Facet: "visitor"}, "visitor", ""},
		{caller{Facet: "anonymous"}, "visitor", ""},
	} {
		res := s.blueprint.resolve(tc.k)
		got := ""
		if res.Dormant != nil {
			got = res.Dormant.Name
		}
		if res.Name != tc.want || got != tc.dormant {
			t.Errorf("resolve(%+v) = %s (dormant %q), want %s (dormant %q)", tc.k, res.Name, got, tc.want, tc.dormant)
		}
	}
	for _, bad := range []string{
		`{"facets":[{"name":"owner","when":"owner","status":"on","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"orders":"crudx"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"events":"r"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"a","when":"member:a","status":"dormant","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{}}]}`,
	} {
		if _, err := loadBlueprint(fstest.MapFS{"facets.json": {Data: []byte(bad)}}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// TestConsoleFacetsCRUD: under the console each facet gets exactly the
// operations facets.json grants it, and a refusal says how the operation
// becomes possible.
func TestConsoleFacetsCRUD(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	s := shopWith(t, "")
	h := s.handler()
	day := nextMonday()

	if w := as(h, "visitor", "", "POST", "/api/orders", lampOrder); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"dhnt.order/v1"`) {
		t.Fatalf("visitor order (public contract): %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "", "POST", "/api/bookings", `{"name":"Ben","contact":"ben@example.test","date":"`+day+`"}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"booking"`) {
		t.Fatalf("member JSON booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "GET", "/api/orders", ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As visitor you cannot read orders") {
		t.Fatalf("visitor read orders: %d %s", w.Code, w.Body)
	}
	if w := as(h, "anonymous", "", "GET", "/staff", ""); w.Code != http.StatusForbidden {
		t.Fatalf("anonymous staff view: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "", "DELETE", "/api/bookings/"+bookingID("ben@example.test", day), ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As member you cannot delete bookings") {
		t.Fatalf("member delete booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/api/orders", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "ana@example.test") {
		t.Fatalf("owner read orders: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/api/bookings", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), bookingID("ben@example.test", day)) {
		t.Fatalf("owner read bookings: %d %s", w.Code, w.Body)
	}
	id := strings.Repeat("ab", 32)
	if w := as(h, "owner", "", "PATCH", "/api/orders/"+id, `{"status":"closed"}`); w.Code != http.StatusOK || s.records.Orders[0].Receipt.Status != "closed" {
		t.Fatalf("owner close order: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/staff", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Ana") {
		t.Fatalf("owner staff view: %d %s", w.Code, w.Body)
	}

	// A member in the clerk group acts as a member while clerk is dormant,
	// and is told the wish that activates it.
	w := as(h, "member", "clerk", "GET", "/api/orders", "")
	if w.Code != http.StatusForbidden || w.Header().Get("X-Storefront-Dormant-Facet") != "clerk" ||
		!strings.Contains(w.Body.String(), "dormant") || !strings.Contains(w.Body.String(), `bashy shape wish storefront "Activate the storefront's clerk facet`) {
		t.Fatalf("dormant clerk: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/orders/"+id, ""); w.Code != http.StatusOK || len(s.records.Orders) != 0 {
		t.Fatalf("owner delete order: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/bookings/"+bookingID("ben@example.test", day), ""); w.Code != http.StatusOK || len(s.records.Bookings) != 0 {
		t.Fatalf("owner delete booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "GET", "/catalog.json", ""); !strings.Contains(w.Body.String(), `"you":{"can":{"bookings":"c","orders":"c"},"facet":"visitor","perspective":"consumer"}`) ||
		!strings.Contains(w.Body.String(), `"records_url":"/api/{kind}"`) || !strings.Contains(w.Body.String(), `"order_url":"/api/orders"`) {
		t.Fatalf("catalog.json lacks the caller's facet: %s", w.Body)
	}
}

// TestActivateDormantFacet: activating clerk is a wish-sized change, its
// status in facets.json, and nothing else.
func TestActivateDormantFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	b, err := fs.ReadFile(testShop, "facets.json")
	if err != nil {
		t.Fatal(err)
	}
	active := strings.Replace(string(b), `"status": "dormant"`, `"status": "active"`, 1)
	if active == string(b) || strings.Count(string(b), "\n") != strings.Count(active, "\n") {
		t.Fatal("facets.json has no dormant facet to activate in one line")
	}
	h := shopWith(t, active).handler()
	as(h, "visitor", "", "POST", "/api/orders", lampOrder)
	w := as(h, "member", "clerk", "GET", "/api/orders", "")
	if w.Code != http.StatusOK || w.Header().Get("X-Storefront-Dormant-Facet") != "" || !strings.Contains(w.Body.String(), "Ana") {
		t.Fatalf("active clerk read orders: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "clerk", "DELETE", "/api/orders/"+strings.Repeat("ab", 32), ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As clerk you cannot delete orders") {
		t.Fatalf("active clerk delete order: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "friends", "GET", "/api/orders", ""); w.Code != http.StatusForbidden {
		t.Fatalf("plain member read orders: %d", w.Code)
	}
}

// TestStandaloneIgnoresFacetHeaders: outside the console anyone could send
// the headers, so only the staff passcode makes an owner.
func TestStandaloneIgnoresFacetHeaders(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "")
	s, err := openShop(testShop, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	if w := as(h, "owner", "", "GET", "/api/orders", ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "STOREFRONT_STAFF_PASSCODE") {
		t.Fatalf("spoofed owner header accepted standalone: %d %s", w.Code, w.Body)
	}
	if w := request(h, "GET", "/api/orders", nil, true); w.Code != http.StatusOK {
		t.Fatalf("staff passcode read orders: %d %s", w.Code, w.Body)
	}
}

// TestTodayRowsPerFacet: the Today contract gives each facet its own rows;
// a dormant clerk gets the member's rows, never the clerk's.
func TestTodayRowsPerFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := shopWith(t, "").handler()
	as(h, "visitor", "", "POST", "/api/orders", lampOrder)
	as(h, "visitor", "", "POST", "/api/bookings", `{"name":"Ben","contact":"ben@example.test","date":"`+nextMonday()+`"}`)
	rows := func(facet, groups string) string {
		t.Helper()
		var doc struct {
			Schema, App, Facet string
			Rows               []todayRow
		}
		w := as(h, facet, groups, "GET", "/today.json", "")
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Schema != "dhnt.today.app/v1" || doc.App != "storefront" {
			t.Fatalf("%s today: %d %s", facet, w.Code, w.Body)
		}
		var out []string
		for _, r := range doc.Rows {
			out = append(out, r.ID+"="+r.Title+"|"+r.Next)
		}
		return doc.Facet + ":" + strings.Join(out, ";")
	}
	if got := rows("owner", ""); got != "owner:orders=1 open order|bashy storefront orders;bookings=1 upcoming visit|bashy storefront bookings" {
		t.Fatalf("owner rows: %s", got)
	}
	if got := rows("visitor", ""); got != "visitor:catalog=3 items in stock|bashy storefront catalog" {
		t.Fatalf("visitor rows: %s", got)
	}
	if got := rows("member", "clerk"); got != "member:catalog=3 items in stock|bashy storefront catalog" {
		t.Fatalf("dormant clerk rows: %s", got)
	}
}

// TestVisitorOptions: a visitor narrows the items by the options the owner
// offers; an option the owner does not offer is refused.
func TestVisitorOptions(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := shopWith(t, "").handler()
	both := "id=" + strings.Repeat("cd", 32) + "&name=Ana&contact=ana%40example.test&qty_lamp=2&max_cents=4800"
	if w := as(h, "visitor", "", "POST", "/api/orders", both); w.Code != http.StatusCreated {
		t.Fatalf("sell out the lamp: %d %s", w.Code, w.Body)
	}
	all := as(h, "visitor", "", "GET", "/catalog.json", "").Body.String()
	stocked := as(h, "visitor", "", "GET", "/catalog.json?options=in_stock", "").Body.String()
	if !strings.Contains(all, "Desk lamp") || strings.Contains(stocked, "Desk lamp") || !strings.Contains(stocked, "Woven basket") || !strings.Contains(stocked, `"in_stock"`) {
		t.Fatalf("in_stock option: all=%s stocked=%s", all, stocked)
	}
	page := as(h, "visitor", "", "GET", "/?options=in_stock", "").Body.String()
	if !strings.Contains(page, `value="in_stock" checked`) || strings.Contains(page, "Desk lamp") || !strings.Contains(page, `action="order"`) || strings.Contains(page, `href="/`) {
		t.Fatalf("home page with the in_stock option: %s", page)
	}
	if w := as(h, "visitor", "", "GET", "/catalog.json?options=cheap", ""); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "offers in_stock") {
		t.Fatalf("unknown option: %d %s", w.Code, w.Body)
	}
}

// TestOwnersShopData checks the owner's catalog.json and facets.json, the files
// a wish changes. It holds rules, never the owner's values, so any catalog,
// hours and rights that keep the rules pass.
func TestOwnersShopData(t *testing.T) {
	s, err := openShop(assets, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, i := range s.catalog.Items {
		if !regexp.MustCompile(`^[A-Za-z0-9._-]+$`).MatchString(i.ID) || seen[i.ID] {
			t.Errorf("catalog.json: item id %q must be unique and use only letters, digits, dots, dashes and underscores", i.ID)
		}
		seen[i.ID] = true
		if strings.TrimSpace(i.Name) == "" || i.Price < 0 || i.Stock < 0 {
			t.Errorf("catalog.json: item %q needs a name, and a price_cents and stock of 0 or more", i.ID)
		}
	}
	days := map[string]bool{}
	for d := time.Sunday; d <= time.Saturday; d++ {
		days[d.String()] = true
	}
	for day := range s.catalog.Hours {
		if !days[day] {
			t.Errorf("catalog.json: hours has %q; write the full English day, as in \"Sunday\", or the shop stays closed that day", day)
		}
	}
	if s.catalog.BookingsPerDay < 0 {
		t.Errorf("catalog.json: bookings_per_day is %d; use 0 or more", s.catalog.BookingsPerDay)
	}
	for _, f := range s.blueprint.Facets {
		if f.Status == "dormant" && f.Activate == "" {
			t.Errorf("facets.json: dormant facet %s needs an activate text, the wish that opens it", f.Name)
		}
		// Orders and bookings hold people's names and contacts.
		for kind, ops := range f.Can {
			if f.When == "*" && strings.Trim(ops, "c") != "" {
				t.Errorf("facets.json: facet %s is anyone at all, so can.%s may only be \"c\", not %q", f.Name, kind, ops)
			}
		}
	}
}
