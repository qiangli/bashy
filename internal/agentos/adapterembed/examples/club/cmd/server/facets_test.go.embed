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

func clubWith(t *testing.T, facets string) *club {
	t.Helper()
	source := fstest.MapFS{}
	for _, name := range []string{"club.json", "facets.json"} {
		b, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source[name] = &fstest.MapFile{Data: b}
	}
	if facets != "" {
		source["facets.json"] = &fstest.MapFile{Data: []byte(facets)}
	}
	c, err := openClub(source, t.TempDir(), "", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBlueprintResolve(t *testing.T) {
	c := clubWith(t, "")
	for _, tc := range []struct {
		k             caller
		want, dormant string
	}{
		{caller{Facet: "owner"}, "owner", ""},
		{caller{Facet: "member", Groups: []string{"admin"}}, "member", "admin"},
		{caller{Facet: "member", Groups: []string{"contractor"}}, "member", ""},
		{caller{Facet: "visitor"}, "visitor", ""},
		{caller{Facet: "anonymous"}, "visitor", ""},
		{caller{Facet: "account"}, "visitor", ""},
	} {
		res := c.blueprint.resolve(tc.k)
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
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"events":"crudx"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"a","when":"member:a","status":"dormant","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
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
	h := clubWith(t, "").handler()

	ev := `{"id":"picnic","title":"Picnic","date":"2030-01-12","capacity":1}`
	if w := as(h, "owner", "", "POST", "/api/events", ev); w.Code != http.StatusCreated {
		t.Fatalf("owner create event: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "PATCH", "/api/events/picnic", `{"capacity":3,"place":"Park"}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"capacity":3`) {
		t.Fatalf("owner update event: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "GET", "/api/events", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Picnic") {
		t.Fatalf("visitor read events: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "POST", "/api/events", ev); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As visitor you cannot create events") {
		t.Fatalf("visitor create event: %d %s", w.Code, w.Body)
	}
	if w := as(h, "anonymous", "", "GET", "/api/members", ""); w.Code != http.StatusForbidden {
		t.Fatalf("anonymous read members: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "POST", "/api/members", `{"name":"Ana","contact":"ana@example.test"}`); w.Code != http.StatusCreated {
		t.Fatalf("visitor join: %d %s", w.Code, w.Body)
	}
	var rec receipt
	w := as(h, "visitor", "", "POST", "/api/rsvps", `{"event":"picnic","contact":"ana@example.test"}`)
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &rec) != nil || rec.Status != "going" {
		t.Fatalf("visitor rsvp: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "DELETE", "/api/rsvps/picnic?contact=ana@example.test", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"cancelled"`) {
		t.Fatalf("visitor cancel rsvp: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/api/members", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "ana@example.test") {
		t.Fatalf("owner read members: %d %s", w.Code, w.Body)
	}

	// A member in the admin group acts as a member while admin is dormant,
	// and is told the wish that activates it.
	w = as(h, "member", "admin", "POST", "/api/events", ev)
	if w.Code != http.StatusForbidden || w.Header().Get("X-Club-Dormant-Facet") != "admin" ||
		!strings.Contains(w.Body.String(), "dormant") || !strings.Contains(w.Body.String(), "bashy shape wish club") {
		t.Fatalf("dormant admin: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/events/picnic", ""); w.Code != http.StatusOK {
		t.Fatalf("owner delete event: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "GET", "/club.json", ""); !strings.Contains(w.Body.String(), `"facet":"visitor"`) {
		t.Fatalf("club.json lacks the caller's facet: %s", w.Body)
	}
}

// TestActivateDormantFacet: activating admin is a wish-sized change, its
// status in facets.json, and nothing else.
func TestActivateDormantFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	b, err := assets.ReadFile("facets.json")
	if err != nil {
		t.Fatal(err)
	}
	active := strings.Replace(string(b), `"status": "dormant"`, `"status": "active"`, 1)
	if active == string(b) {
		t.Fatal("facets.json has no dormant facet to activate")
	}
	h := clubWith(t, active).handler()
	w := as(h, "member", "admin", "POST", "/api/events", `{"id":"bake","title":"Bake sale","date":"2030-01-13"}`)
	if w.Code != http.StatusCreated || w.Header().Get("X-Club-Dormant-Facet") != "" {
		t.Fatalf("active admin create event: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "contractor", "POST", "/api/events", `{"id":"x","title":"X","date":"2030-01-13"}`); w.Code != http.StatusForbidden {
		t.Fatalf("plain member create event: %d", w.Code)
	}
}

// TestStandaloneIgnoresFacetHeaders: outside the console anyone could send
// the headers, so only the passcode makes an owner.
func TestStandaloneIgnoresFacetHeaders(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "")
	h := clubWith(t, "").handler()
	if w := as(h, "owner", "", "POST", "/api/events", `{"title":"X","date":"2030-01-13"}`); w.Code != http.StatusForbidden {
		t.Fatalf("spoofed owner header accepted standalone: %d %s", w.Code, w.Body)
	}
}

// TestVisitorOptions: a visitor narrows events by the options the owner
// offers; an option the owner does not offer is refused.
func TestVisitorOptions(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	c := clubWith(t, "")
	h := c.handler()
	as(h, "owner", "", "POST", "/api/events", `{"id":"full","title":"Full one","date":"2030-01-08","capacity":1}`)
	as(h, "owner", "", "POST", "/api/events", `{"id":"later","title":"Later one","date":"2030-03-01"}`)
	as(h, "visitor", "", "POST", "/api/members", `{"name":"Ben","contact":"ben@example.test"}`)
	as(h, "visitor", "", "POST", "/api/rsvps", `{"event":"full","contact":"ben@example.test"}`)
	all := as(h, "visitor", "", "GET", "/api/events", "").Body.String()
	open := as(h, "visitor", "", "GET", "/api/events?options=open", "").Body.String()
	week := as(h, "visitor", "", "GET", "/club.json?options=week", "").Body.String()
	if !strings.Contains(all, "Full one") || strings.Contains(open, "Full one") || !strings.Contains(open, "Later one") {
		t.Fatalf("open option: all=%s open=%s", all, open)
	}
	if strings.Contains(week, "Later one") || !strings.Contains(week, `"options"`) {
		t.Fatalf("week option: %s", week)
	}
	page := as(h, "visitor", "", "GET", "/?options=open", "").Body.String()
	if !strings.Contains(page, `value="open" checked`) || strings.Contains(page, "Full one") || !strings.Contains(page, `action="rsvp"`) {
		t.Fatalf("home page with the open option: %s", page)
	}
	if w := as(h, "visitor", "", "GET", "/api/events?options=cheap", ""); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "open, week") {
		t.Fatalf("unknown option: %d %s", w.Code, w.Body)
	}
}

// TestTodayRowsPerFacet: the Today contract gives each facet its own rows;
// a dormant admin gets the member's rows, never the admin's.
func TestTodayRowsPerFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := clubWith(t, "").handler()
	as(h, "visitor", "", "POST", "/api/members", `{"name":"Ana","contact":"ana@example.test"}`)
	var doc struct {
		Schema, Facet string
		Rows          []todayRow
	}
	rows := func(facet, groups string) string {
		t.Helper()
		w := as(h, facet, groups, "GET", "/today.json", "")
		doc.Rows = nil
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Schema != "dhnt.today.app/v1" {
			t.Fatalf("%s today: %d %s", facet, w.Code, w.Body)
		}
		var out []string
		for _, r := range doc.Rows {
			out = append(out, r.ID+"="+r.Title+"|"+r.Next)
		}
		return doc.Facet + ":" + strings.Join(out, ";")
	}
	if got := rows("owner", ""); got != "owner:events=1 upcoming event, 0 going|bashy club organizer;members=1 member|bashy club list members" {
		t.Fatalf("owner rows: %s", got)
	}
	if got := rows("visitor", ""); got != "visitor:events=1 upcoming event|bashy club events" {
		t.Fatalf("visitor rows: %s", got)
	}
	if got := rows("member", "admin"); got != "member:events=1 upcoming event|bashy club events" {
		t.Fatalf("dormant admin rows: %s", got)
	}
}
