package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// as sends one request under the console with the facet headers the
// console would set ("" facet = no headers).
func as(h http.Handler, facet, groups, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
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

// proWith opens the practice with no passcode on the fixed clock, with
// facets.json replaced when facets is not empty.
func proWith(t *testing.T, facets string) *practice {
	t.Helper()
	source := fstest.MapFS{}
	for _, name := range []string{"practice.json", "facets.json"} {
		b, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source[name] = &fstest.MapFile{Data: b}
	}
	if facets != "" {
		source["facets.json"] = &fstest.MapFile{Data: []byte(facets)}
	}
	p, err := openPractice(source, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	p.now = func() time.Time { return monday }
	return p
}

const booking = `{"id":"%s","name":"Taylor","contact":"t@example.test","service":"review","date":"2030-01-08","time":"10:00","max_cents":25000}`

func bookingID(c string) string { return strings.Repeat(c, 64) }

func TestBlueprintResolve(t *testing.T) {
	p := proWith(t, "")
	for _, tc := range []struct {
		k             caller
		want, dormant string
	}{
		{caller{Facet: "owner"}, "owner", ""},
		{caller{Facet: "member", Groups: []string{"contractor"}}, "member", "contractor"},
		{caller{Facet: "member", Groups: []string{"admin"}}, "member", ""},
		{caller{Facet: "visitor"}, "visitor", ""},
		{caller{Facet: "anonymous"}, "visitor", ""},
		{caller{Facet: "account"}, "visitor", ""},
	} {
		res := p.blueprint.resolve(tc.k)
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
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"bookings":"crudx"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"events":"r"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"a","when":"member:a","status":"dormant","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"v","when":"*","status":"active","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{}}]}`,
	} {
		if _, err := loadBlueprint(fstest.MapFS{"facets.json": {Data: []byte(bad)}}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// TestConsoleFacetsCRUD: under the console each facet gets exactly the
// create, read, update and delete operations facets.json grants it, and a
// refusal says how the operation becomes possible.
func TestConsoleFacetsCRUD(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	p := proWith(t, "")
	h := p.handler()
	id := bookingID("a")
	w := as(h, "visitor", "", "POST", "/api/bookings", strings.Replace(booking, "%s", id, 1))
	var rec receipt
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &rec) != nil || rec.Kind != "booking" || rec.Status != "open" || rec.Total != 25000 {
		t.Fatalf("visitor create booking: %d %s", w.Code, w.Body)
	}
	if again := as(h, "visitor", "", "POST", "/api/bookings", strings.Replace(booking, "%s", id, 1)); again.Code != http.StatusOK || again.Body.String() != w.Body.String() {
		t.Fatalf("retry create: %d %s", again.Code, again.Body)
	}
	if w := as(h, "member", "", "POST", "/api/inquiries", `{"name":"Sam","contact":"s@example.test","service":"project","brief":"A quote"}`); w.Code != http.StatusCreated {
		t.Fatalf("member create inquiry: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "GET", "/api/bookings", ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As visitor you cannot read bookings") ||
		!strings.Contains(w.Body.String(), "facets.json") {
		t.Fatalf("visitor read bookings: %d %s", w.Code, w.Body)
	}
	if w := as(h, "anonymous", "", "PATCH", "/api/bookings/"+id, `{"status":"confirmed"}`); w.Code != http.StatusForbidden {
		t.Fatalf("anonymous update: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/api/bookings", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "t@example.test") || strings.Contains(w.Body.String(), "s@example.test") {
		t.Fatalf("owner read bookings: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "PATCH", "/api/bookings/"+id, `{"status":"confirmed"}`); w.Code != http.StatusOK || p.records.Requests[0].Receipt.Status != "confirmed" {
		t.Fatalf("owner update booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "PATCH", "/api/inquiries/"+id, `{"status":"done"}`); w.Code != http.StatusNotFound {
		t.Fatalf("update under the wrong kind: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "PATCH", "/api/bookings/"+id, "status=done"); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON update: %d", w.Code)
	}

	// A member in the contractor group acts as a member while contractor is
	// dormant, and is told the wish that activates it.
	w = as(h, "member", "contractor", "GET", "/api/bookings", "")
	if w.Code != http.StatusForbidden || w.Header().Get("X-Professional-Dormant-Facet") != "contractor" ||
		!strings.Contains(w.Body.String(), "dormant") || !strings.Contains(w.Body.String(), `bashy shape wish professional "Activate the professional's contractor facet`) {
		t.Fatalf("dormant contractor: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := as(h, "member", "contractor", "GET", "/office", ""); w.Code != http.StatusForbidden {
		t.Fatalf("dormant contractor office: %d", w.Code)
	}
	if w := as(h, "owner", "", "GET", "/office", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Taylor") || !strings.Contains(w.Body.String(), `action="office/requests/status"`) {
		t.Fatalf("owner office under the console: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "", "DELETE", "/api/bookings/"+id, ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As member you cannot delete bookings") {
		t.Fatalf("member delete: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/bookings/"+id, ""); w.Code != http.StatusOK || len(p.records.Requests) != 1 {
		t.Fatalf("owner delete booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/bookings/"+id, ""); w.Code != http.StatusNotFound {
		t.Fatalf("delete twice: %d", w.Code)
	}
	if w := as(h, "visitor", "", "GET", "/api/events", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown kind: %d", w.Code)
	}
	if w := as(h, "visitor", "", "GET", "/pro.json", ""); !strings.Contains(w.Body.String(), `"you":{"can":{"bookings":"c","inquiries":"c"},"facet":"visitor","perspective":"consumer"}`) ||
		!strings.Contains(w.Body.String(), `"records_url":"/api/{kind}"`) {
		t.Fatalf("pro.json lacks the caller's facet: %s", w.Body)
	}
}

// TestActivateDormantFacet: activating contractor is a wish-sized change,
// its status in facets.json, and nothing else.
func TestActivateDormantFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	b, err := assets.ReadFile("facets.json")
	if err != nil {
		t.Fatal(err)
	}
	active := strings.Replace(string(b), `"status": "dormant"`, `"status": "active"`, 1)
	if active == string(b) || strings.Count(string(b), "\n") != strings.Count(active, "\n") {
		t.Fatal("facets.json has no dormant facet to activate")
	}
	p := proWith(t, active)
	h := p.handler()
	id := bookingID("b")
	as(h, "visitor", "", "POST", "/api/bookings", strings.Replace(booking, "%s", id, 1))
	w := as(h, "member", "contractor", "GET", "/api/bookings", "")
	if w.Code != http.StatusOK || w.Header().Get("X-Professional-Dormant-Facet") != "" || !strings.Contains(w.Body.String(), id) {
		t.Fatalf("active contractor read bookings: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "contractor", "PATCH", "/api/bookings/"+id, `{"status":"confirmed"}`); w.Code != http.StatusOK {
		t.Fatalf("active contractor update booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "contractor", "DELETE", "/api/bookings/"+id, ""); w.Code != http.StatusForbidden {
		t.Fatalf("active contractor delete: %d", w.Code)
	}
	if w := as(h, "member", "", "GET", "/api/bookings", ""); w.Code != http.StatusForbidden {
		t.Fatalf("plain member read bookings: %d", w.Code)
	}
}

// TestStandaloneIgnoresFacetHeaders: outside the console anyone could send
// the headers, so only the passcode makes an owner.
func TestStandaloneIgnoresFacetHeaders(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "")
	_, h := open(t, t.TempDir())
	if w := as(h, "owner", "", "GET", "/api/bookings", ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "PRO_PASSCODE") {
		t.Fatalf("spoofed owner header accepted standalone: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/today.json", ""); !strings.Contains(w.Body.String(), `"facet":"visitor"`) {
		t.Fatalf("spoofed owner today: %s", w.Body)
	}
	r := httptest.NewRequest("GET", "/api/bookings", nil)
	r.SetBasicAuth("pro", "test-passcode")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("signed-in owner read bookings: %d %s", w.Code, w.Body)
	}
}

// TestTodayRowsPerFacet: the Today contract gives each facet its own rows;
// a dormant contractor gets the member's rows, never the contractor's.
func TestTodayRowsPerFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := proWith(t, "").handler()
	as(h, "visitor", "", "POST", "/api/bookings", strings.Replace(booking, "%s", bookingID("c"), 1))
	var doc struct {
		Schema, App, Facet string
		Rows               []todayRow
	}
	rows := func(facet, groups string) string {
		t.Helper()
		w := as(h, facet, groups, "GET", "/today.json", "")
		doc.Rows = nil
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Schema != "dhnt.today.app/v1" || doc.App != "Alex Moreno" {
			t.Fatalf("%s today: %d %s", facet, w.Code, w.Body)
		}
		var out []string
		for _, r := range doc.Rows {
			out = append(out, r.ID+"="+r.Title+"|"+r.Next)
		}
		return doc.Facet + ":" + strings.Join(out, ";")
	}
	if got := rows("owner", ""); got != "owner:requests=1 open request|bashy professional requests" {
		t.Fatalf("owner rows: %s", got)
	}
	// Monday 08:00: 8+8+8+8+3 weekday slots this week and next, minus one booked.
	if got := rows("visitor", ""); got != "visitor:slots=69 open slots in the next 14 days|bashy professional slots" {
		t.Fatalf("visitor rows: %s", got)
	}
	if got := rows("member", "contractor"); got != "member:slots=69 open slots in the next 14 days|bashy professional slots" {
		t.Fatalf("dormant contractor rows: %s", got)
	}
}

// TestVisitorOptions: a visitor narrows services by the options the owner
// offers; an option the owner does not offer is refused.
func TestVisitorOptions(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := proWith(t, "").handler()
	all := as(h, "visitor", "", "GET", "/pro.json", "").Body.String()
	bookable := as(h, "visitor", "", "GET", "/pro.json?options=bookable", "").Body.String()
	if !strings.Contains(all, "Fixed-scope project") || strings.Contains(bookable, "Fixed-scope project") || !strings.Contains(bookable, "Pipeline review") ||
		!strings.Contains(bookable, `"options":[{"id":"bookable","label":"Only services you can book"}]`) {
		t.Fatalf("bookable option: all=%s bookable=%s", all, bookable)
	}
	page := as(h, "visitor", "", "GET", "/services?options=bookable", "").Body.String()
	if !strings.Contains(page, `value="bookable" checked`) || strings.Contains(page, "Fixed-scope project") || !strings.Contains(page, `action="book"`) {
		t.Fatalf("services page with the bookable option: %s", page)
	}
	for _, path := range []string{"/pro.json?options=cheap", "/services?options=cheap"} {
		if w := as(h, "visitor", "", "GET", path, ""); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "offers bookable") {
			t.Fatalf("unknown option %s: %d %s", path, w.Code, w.Body)
		}
	}
}
