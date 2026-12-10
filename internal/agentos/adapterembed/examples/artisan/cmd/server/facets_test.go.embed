package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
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

// studioWith opens the starter with facets.json replaced when facets is
// not empty, and no passcode.
func studioWith(t *testing.T, facets string) *studio {
	t.Helper()
	source := fstest.MapFS{}
	for _, name := range []string{"studio.json", "facets.json"} {
		b, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source[name] = &fstest.MapFile{Data: b}
	}
	if facets != "" {
		source["facets.json"] = &fstest.MapFile{Data: []byte(facets)}
	}
	s, err := openStudio(source, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func requestJSON(id string) string {
	return `{"id":"` + strings.Repeat(id, 32) + `","name":"Taylor","contact":"t@example.test","max_cents":4800,"brief":"A5","lines":{"field-notebook":1}}`
}

func TestBlueprintResolve(t *testing.T) {
	s := studioWith(t, "")
	for _, tc := range []struct {
		k             caller
		want, dormant string
	}{
		{caller{Facet: "owner"}, "owner", ""},
		{caller{Facet: "member", Groups: []string{"assistant"}}, "member", "assistant"},
		{caller{Facet: "member", Groups: []string{"friends"}}, "member", ""},
		{caller{Facet: "visitor"}, "visitor", ""},
		{caller{Facet: "anonymous"}, "visitor", ""},
		{caller{Facet: "account"}, "visitor", ""},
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
		`{"facets":[{"name":"owner","when":"owner","status":"active","can":{"requests":"crudx"}},{"name":"v","when":"*","status":"active","can":{}}]}`,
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
// create, read, update and delete operations facets.json grants it, and a
// refusal says how the operation becomes possible.
func TestConsoleFacetsCRUD(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	s := studioWith(t, "")
	h := s.handler()

	var rec receipt
	w := as(h, "visitor", "", "POST", "/api/requests", requestJSON("ab"))
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &rec) != nil || rec.Status != "open" || rec.Total != 4800 {
		t.Fatalf("visitor create request: %d %s", w.Code, w.Body)
	}
	if again := as(h, "visitor", "", "POST", "/api/requests", requestJSON("ab")); again.Code != http.StatusOK || again.Body.String() != w.Body.String() {
		t.Fatalf("retried JSON request: %d %s", again.Code, again.Body)
	}
	if w := as(h, "member", "", "POST", "/api/followers", `{"name":"Robin","contact":"r@example.test"}`); w.Code != http.StatusCreated {
		t.Fatalf("member follow: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "GET", "/api/requests", ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "As visitor you cannot read requests") {
		t.Fatalf("visitor read requests: %d %s", w.Code, w.Body)
	}
	if w := as(h, "anonymous", "", "GET", "/studio/api/records", ""); w.Code != http.StatusForbidden {
		t.Fatalf("anonymous studio records: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "", "DELETE", "/api/followers/"+followerID("r@example.test"), ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "cannot delete followers") {
		t.Fatalf("member unfollow someone: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/api/requests", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "t@example.test") {
		t.Fatalf("owner read requests: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "PATCH", "/api/requests/"+rec.ID, `{"status":"closed","brief":"A5, dot grid"}`); w.Code != http.StatusOK ||
		s.records.Requests[0].Receipt.Status != "closed" || s.records.Requests[0].Brief != "A5, dot grid" {
		t.Fatalf("owner update request: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "PATCH", "/api/requests/"+rec.ID, `{"status":"lost"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad status: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/api/followers", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), followerID("r@example.test")) {
		t.Fatalf("owner read followers: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "PATCH", "/api/followers/"+followerID("r@example.test"), `{"name":"Robin B"}`); w.Code != http.StatusOK || s.records.Followers[0].Name != "Robin B" {
		t.Fatalf("owner update follower: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/studio", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Robin B") {
		t.Fatalf("owner studio page: %d", w.Code)
	}

	// A member in the assistant group acts as a member while assistant is
	// dormant, and is told the wish that activates it.
	w = as(h, "member", "assistant", "GET", "/api/requests", "")
	if w.Code != http.StatusForbidden || w.Header().Get("X-Artisan-Dormant-Facet") != "assistant" ||
		!strings.Contains(w.Body.String(), "dormant") || !strings.Contains(w.Body.String(), `bashy shape wish artisan "Activate the artisan's assistant facet`) {
		t.Fatalf("dormant assistant: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/followers/"+followerID("r@example.test"), ""); w.Code != http.StatusOK || len(s.records.Followers) != 0 {
		t.Fatalf("owner delete follower: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/requests/"+rec.ID, ""); w.Code != http.StatusOK || len(s.records.Requests) != 0 {
		t.Fatalf("owner delete request: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "DELETE", "/api/requests/"+rec.ID, ""); w.Code != http.StatusNotFound {
		t.Fatalf("delete twice: %d", w.Code)
	}
	if w := as(h, "visitor", "", "GET", "/artisan.json", ""); !strings.Contains(w.Body.String(), `"you":{"can":{"followers":"c","requests":"c"},"facet":"visitor","perspective":"consumer"}`) ||
		!strings.Contains(w.Body.String(), `"records_url":"/api/{kind}"`) {
		t.Fatalf("artisan.json lacks the caller's facet: %s", w.Body)
	}
	if w := as(h, "owner", "", "GET", "/api/events", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown kind: %d", w.Code)
	}
}

// TestActivateDormantFacet: activating assistant is a wish-sized change,
// its status in facets.json, and nothing else.
func TestActivateDormantFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	b, err := assets.ReadFile("facets.json")
	if err != nil {
		t.Fatal(err)
	}
	active := strings.Replace(string(b), `"status": "dormant"`, `"status": "active"`, 1)
	if active == string(b) || strings.Count(string(b), "\n") != strings.Count(active, "\n") {
		t.Fatal("facets.json has no dormant facet to activate on one line")
	}
	s := studioWith(t, active)
	h := s.handler()
	var rec receipt
	json.Unmarshal(as(h, "visitor", "", "POST", "/api/requests", requestJSON("cd")).Body.Bytes(), &rec)
	w := as(h, "member", "assistant", "GET", "/api/requests", "")
	if w.Code != http.StatusOK || w.Header().Get("X-Artisan-Dormant-Facet") != "" || !strings.Contains(w.Body.String(), rec.ID) {
		t.Fatalf("active assistant read requests: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "assistant", "PATCH", "/api/requests/"+rec.ID, `{"status":"closed"}`); w.Code != http.StatusOK {
		t.Fatalf("active assistant update request: %d %s", w.Code, w.Body)
	}
	if w := as(h, "member", "assistant", "DELETE", "/api/requests/"+rec.ID, ""); w.Code != http.StatusForbidden {
		t.Fatalf("active assistant delete request: %d", w.Code)
	}
	if w := as(h, "member", "friends", "GET", "/api/requests", ""); w.Code != http.StatusForbidden {
		t.Fatalf("plain member read requests: %d", w.Code)
	}
}

// TestStandaloneIgnoresFacetHeaders: outside the console anyone could send
// the headers, so only the passcode makes an owner.
func TestStandaloneIgnoresFacetHeaders(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "")
	h := studioWith(t, "").handler()
	if w := as(h, "owner", "", "GET", "/api/requests", ""); w.Code != http.StatusForbidden {
		t.Fatalf("spoofed owner header accepted standalone: %d %s", w.Code, w.Body)
	}
	s, err := openStudio(assets, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/followers", nil)
	r.Header.Set("X-Bashy-Facet", "owner")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "ARTISAN_PASSCODE") {
		t.Fatalf("spoofed owner with a passcode set: %d %s", w.Code, w.Body)
	}
	r = httptest.NewRequest("GET", "/api/followers", nil)
	r.SetBasicAuth("artisan", "test-passcode")
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("signed-in owner: %d %s", w.Code, w.Body)
	}
}

// TestTodayRowsPerFacet: the Today contract gives each facet its own rows;
// a dormant assistant gets the member's rows, never the assistant's.
func TestTodayRowsPerFacet(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := studioWith(t, "").handler()
	as(h, "visitor", "", "POST", "/api/requests", requestJSON("ef"))
	as(h, "visitor", "", "POST", "/api/followers", `{"name":"Robin","contact":"r@example.test"}`)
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
	if got := rows("owner", ""); got != "owner:requests=1 open request|bashy artisan requests;followers=1 follower|bashy artisan followers" {
		t.Fatalf("owner rows: %s", got)
	}
	if got := rows("visitor", ""); got != "visitor:offers=4 offers available|bashy artisan profile" {
		t.Fatalf("visitor rows: %s", got)
	}
	if got := rows("member", "assistant"); got != "member:offers=4 offers available|bashy artisan profile" {
		t.Fatalf("dormant assistant rows: %s", got)
	}
}

// TestVisitorOptions: a visitor narrows the offers by the options the
// owner offers; an option the owner does not offer is refused.
func TestVisitorOptions(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	h := studioWith(t, "").handler()
	big := `{"id":"` + strings.Repeat("12", 32) + `","name":"A","contact":"a@example.test","max_cents":30000,"lines":{"custom-journal":2}}`
	if w := as(h, "visitor", "", "POST", "/api/requests", big); w.Code != http.StatusCreated {
		t.Fatalf("sell out the commission: %d %s", w.Code, w.Body)
	}
	all := as(h, "visitor", "", "GET", "/artisan.json", "").Body.String()
	avail := as(h, "visitor", "", "GET", "/artisan.json?options=available", "").Body.String()
	if !strings.Contains(all, "custom-journal") || strings.Contains(avail, "custom-journal") || !strings.Contains(avail, "field-notebook") || !strings.Contains(avail, `"options":[{"id":"available"`) {
		t.Fatalf("available option: all=%s avail=%s", all, avail)
	}
	page := as(h, "visitor", "", "GET", "/offers?options=available", "").Body.String()
	if !strings.Contains(page, `value="available" checked`) || strings.Contains(page, "Custom journal commission") || !strings.Contains(page, `action="request"`) {
		t.Fatalf("offers page with the available option: %s", page)
	}
	if w := as(h, "visitor", "", "GET", "/artisan.json?options=cheap", ""); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "available") {
		t.Fatalf("unknown option: %d %s", w.Code, w.Body)
	}
}
