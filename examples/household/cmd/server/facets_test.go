package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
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

// homeWith opens the household with the embedded data, facets.json
// replaced when facets is not empty.
func homeWith(t *testing.T, facets, passcode string) *home {
	t.Helper()
	source := fstest.MapFS{}
	for _, name := range []string{"household.json", "facets.json"} {
		b, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source[name] = &fstest.MapFile{Data: b}
	}
	if facets != "" {
		source["facets.json"] = &fstest.MapFile{Data: []byte(facets)}
	}
	h, err := openHome(source, t.TempDir(), passcode, func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestBlueprintResolve(t *testing.T) {
	h := homeWith(t, "", "")
	for _, tc := range []struct {
		k             caller
		want, dormant string
	}{
		{caller{Facet: "owner"}, "owner", ""},
		{caller{Facet: "member", Groups: []string{"sitter"}}, "visitor", "sitter"},
		{caller{Facet: "member", Groups: []string{"teen"}}, "member", ""},
		{caller{Facet: "member"}, "member", ""},
		{caller{Facet: "visitor"}, "visitor", ""},
		{caller{Facet: "anonymous"}, "visitor", ""},
		{caller{Facet: "account"}, "visitor", ""},
	} {
		res := h.blueprint.resolve(tc.k)
		got := ""
		if res.Dormant != nil {
			got = res.Dormant.Name
		}
		if res.Name != tc.want || got != tc.dormant {
			t.Errorf("resolve(%+v) = %s (dormant %q), want %s (dormant %q)", tc.k, res.Name, got, tc.want, tc.dormant)
		}
	}
	if res := h.blueprint.resolve(caller{Facet: "member", Groups: []string{"sitter"}}); len(res.readable()) != 0 {
		t.Errorf("a dormant sitter may read %v; it falls back to the visitor, who reads nothing", res.readable())
	}
	for _, bad := range []string{
		`{"facets":[{"name":"owner","when":"owner","status":"on","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"shop":"crudx"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"pets":"r"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"a","when":"member:a","status":"dormant","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"v","when":"*","status":"active","can":{}},{"name":"v","when":"*","status":"active","can":{}}]}`,
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{}}]}`,
	} {
		if _, err := loadBlueprint(fstest.MapFS{"facets.json": {Data: []byte(bad)}}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// TestConsoleFacetsCRUD: under the console the owner and members get full
// create, read, update and delete; a visitor is refused everything with the
// reason; a dormant sitter is refused and told the wish that activates it.
func TestConsoleFacetsCRUD(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := homeWith(t, "", "")
	hh := h.handler()

	if w := as(hh, "owner", "", "POST", "/api/shop", `{"id":"eggs","text":"Eggs"}`); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"by":"owner:test"`) {
		t.Fatalf("owner create shop: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "owner", "", "PATCH", "/api/shop/eggs", `{"qty":"12"}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"qty":"12"`) {
		t.Fatalf("owner update shop: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "owner", "", "GET", "/api/shop", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Eggs") {
		t.Fatalf("owner read shop: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "", "PATCH", "/api/shop/eggs", `{"done":true}`); w.Code != http.StatusOK || !h.records.Shop[0].Done {
		t.Fatalf("member mark bought: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "", "POST", "/api/events", `{"id":"dentist","title":"Dentist","date":"2030-01-10","by":"Kai"}`); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"by":"Kai"`) {
		t.Fatalf("member create event: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "", "PATCH", "/api/events/dentist", `{"time":"15:30"}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"15:30"`) {
		t.Fatalf("member update event: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "", "POST", "/api/notes", `{"id":"wifi","text":"On the fridge"}`); w.Code != http.StatusCreated {
		t.Fatalf("member create note: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "", "POST", "/api/chores/done", `{"id":"`+h.records.Chores[0].ID+`"}`); w.Code != http.StatusOK {
		t.Fatalf("member chore done: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "", "GET", "/api/state", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "On the fridge") {
		t.Fatalf("member state: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "", "DELETE", "/api/notes/wifi", ""); w.Code != http.StatusOK || len(h.records.Notes) != 0 {
		t.Fatalf("member delete note: %d %s", w.Code, w.Body)
	}

	for _, facet := range []string{"visitor", "anonymous", ""} {
		for _, kind := range kinds {
			for _, req := range [][3]string{
				{"GET", "/api/" + kind, ""}, {"POST", "/api/" + kind, `{"text":"x","title":"x"}`},
				{"PATCH", "/api/" + kind + "/x", `{"text":"y"}`}, {"DELETE", "/api/" + kind + "/x", ""},
				{"POST", "/api/" + kind + "/add", `{"text":"x"}`},
			} {
				w := as(hh, facet, "", req[0], req[1], req[2])
				if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As visitor you cannot") || !strings.Contains(w.Body.String(), "private") {
					t.Fatalf("%q %s %s: %d %s", facet, req[0], req[1], w.Code, w.Body)
				}
			}
		}
		for _, path := range []string{"/", "/api/state"} {
			if w := as(hh, facet, "", "GET", path, ""); w.Code != http.StatusForbidden {
				t.Fatalf("%q GET %s: %d %s", facet, path, w.Code, w.Body)
			}
		}
	}

	for _, path := range []string{"/api/events", "/api/state"} {
		w := as(hh, "member", "sitter", "GET", path, "")
		if w.Code != http.StatusForbidden || w.Header().Get("X-Household-Dormant-Facet") != "sitter" ||
			!strings.Contains(w.Body.String(), "dormant") || !strings.Contains(w.Body.String(), `bashy shape wish household "Activate the household's sitter facet`) {
			t.Fatalf("dormant sitter %s: %d %v %s", path, w.Code, w.Header(), w.Body)
		}
	}
	if w := as(hh, "member", "sitter", "POST", "/api/chores/done", `{"id":"`+h.records.Chores[1].ID+`"}`); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "bashy shape wish household") {
		t.Fatalf("dormant sitter chore done: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "owner", "", "GET", "/", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `action="form"`) || strings.Contains(w.Body.String(), `action="/`) {
		t.Fatalf("owner page under the console mount needs relative actions: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "owner", "", "DELETE", "/api/shop/eggs", ""); w.Code != http.StatusOK || len(h.records.Shop) != 0 {
		t.Fatalf("owner delete shop: %d %s", w.Code, w.Body)
	}
}

// TestActivateDormantFacet: activating the sitter is a wish-sized change,
// its status in facets.json, and nothing else.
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
	before, _ := loadBlueprint(fstest.MapFS{"facets.json": {Data: b}})
	after, err := loadBlueprint(fstest.MapFS{"facets.json": {Data: []byte(active)}})
	if err != nil {
		t.Fatal(err)
	}
	after.Facets[1].Status = "dormant"
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("activating changed more than the sitter's status:\n%+v\n%+v", before, after)
	}

	h := homeWith(t, active, "")
	hh := h.handler()
	as(hh, "owner", "", "POST", "/api/events", `{"id":"dentist","title":"Dentist","date":"2030-01-10"}`)
	as(hh, "owner", "", "POST", "/api/shop", `{"id":"eggs","text":"Eggs"}`)
	if w := as(hh, "member", "sitter", "GET", "/api/events", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Dentist") || w.Header().Get("X-Household-Dormant-Facet") != "" {
		t.Fatalf("active sitter read events: %d %s", w.Code, w.Body)
	}
	plants := h.records.Chores[1].ID
	if w := as(hh, "member", "sitter", "POST", "/api/chores/done", `{"id":"`+plants+`"}`); w.Code != http.StatusOK || h.records.Chores[1].LastBy != "member:test" {
		t.Fatalf("active sitter chore done: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "sitter", "DELETE", "/api/chores/"+plants, ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As sitter you cannot delete chores") {
		t.Fatalf("active sitter delete chore: %d %s", w.Code, w.Body)
	}
	if w := as(hh, "member", "sitter", "GET", "/api/shop", ""); w.Code != http.StatusForbidden {
		t.Fatalf("active sitter read shop: %d %s", w.Code, w.Body)
	}
	var s map[string]any
	w := as(hh, "member", "sitter", "GET", "/api/state", "")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &s) != nil || s["shop"] != nil || s["events"] == nil {
		t.Fatalf("active sitter state shows only what it may read: %d %s", w.Code, w.Body)
	}
}

// TestStandaloneIgnoresFacetHeaders: outside the console anyone could send
// the headers, so only the passcode lets a caller in.
func TestStandaloneIgnoresFacetHeaders(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "")
	hh := homeWith(t, "", "test-passcode").handler()
	for _, req := range [][3]string{{"GET", "/api/state", ""}, {"GET", "/api/shop", ""}, {"POST", "/api/shop", `{"text":"x","by":"Sam"}`}} {
		if w := as(hh, "owner", "", req[0], req[1], req[2]); w.Code != http.StatusUnauthorized {
			t.Fatalf("spoofed owner header accepted standalone on %s %s: %d %s", req[0], req[1], w.Code, w.Body)
		}
	}
	if w := as(hh, "owner", "", "GET", "/today.json", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"facet":"visitor","rows":[]`) {
		t.Fatalf("spoofed owner today: %d %s", w.Code, w.Body)
	}
	r := httptest.NewRequest("POST", "/api/shop", strings.NewReader(`{"text":"Bread","by":"Sam"}`))
	r.Header.Set("Content-Type", "application/json")
	r.SetBasicAuth("home", "test-passcode")
	w := httptest.NewRecorder()
	hh.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("signed-in records API: %d %s", w.Code, w.Body)
	}
}

// TestTodayRowsPerFacet: the Today contract gives each facet its own rows;
// a visitor and a dormant sitter get none.
func TestTodayRowsPerFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	hh := homeWith(t, "", "").handler()
	as(hh, "owner", "", "POST", "/api/shop", `{"id":"eggs","text":"Eggs"}`)
	as(hh, "owner", "", "POST", "/api/shop", `{"id":"milk","text":"Milk"}`)
	as(hh, "owner", "", "PATCH", "/api/shop/milk", `{"done":true}`)
	as(hh, "owner", "", "POST", "/api/events", `{"id":"dentist","title":"Dentist","date":"2030-01-10"}`)
	as(hh, "owner", "", "POST", "/api/events", `{"id":"far","title":"Far","date":"2030-02-01"}`)
	rows := func(facet, groups string) string {
		t.Helper()
		var doc struct {
			Schema, Facet, App string
			Rows               []todayRow
		}
		w := as(hh, facet, groups, "GET", "/today.json", "")
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Schema != "dhnt.today.app/v1" || doc.App != "The Lane Street home" || doc.Rows == nil {
			t.Fatalf("%s today: %d %s", facet, w.Code, w.Body)
		}
		var out []string
		for _, r := range doc.Rows {
			out = append(out, r.ID+"="+r.Title+"|"+r.Next)
		}
		return doc.Facet + ":" + strings.Join(out, ";")
	}
	want := "shop=1 to buy|bashy household shop;chores=1 chore due|bashy household chores;events=1 event this week|bashy household events"
	if got := rows("owner", ""); got != "owner:"+want {
		t.Fatalf("owner rows: %s", got)
	}
	if got := rows("member", ""); got != "member:"+want {
		t.Fatalf("member rows: %s", got)
	}
	if got := rows("visitor", ""); got != "visitor:" {
		t.Fatalf("visitor rows: %s", got)
	}
	if got := rows("member", "sitter"); got != "visitor:" {
		t.Fatalf("dormant sitter rows: %s", got)
	}
}
