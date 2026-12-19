package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func call(h http.Handler, method, path string, values url.Values, owner bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if owner {
		req.SetBasicAuth("artisan", "test-passcode")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func open(t *testing.T, data string) (*studio, http.Handler) {
	t.Helper()
	s, err := openStudio(assets, data, "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	return s, s.handler()
}

func remaining(s *studio, id string) int {
	for _, l := range s.listings() {
		if l.ID == id {
			return l.Available()
		}
	}
	return -1
}

func TestPagesShowWorkAndOffers(t *testing.T) {
	_, h := open(t, t.TempDir())
	for path, want := range map[string]string{
		"/":         "Sam Rivera",
		"/work":     "A tour of a one-table studio",
		"/offers":   "Custom journal commission",
		"/follow":   "Follow Sam Rivera",
		"/llms.txt": "/artisan.json",
	} {
		if w := call(h, "GET", path, nil, false); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("GET %s: %d, want %q in %s", path, w.Code, want, w.Body)
		}
	}
}

func TestRequestFollowAndStudio(t *testing.T) {
	data := t.TempDir()
	s, h := open(t, data)

	form := url.Values{"name": {"Taylor"}, "contact": {"taylor@example.test"}, "qty_custom-journal": {"3"}, "brief": {"A5, dot grid"}}
	if w := call(h, "POST", "/request", form, false); w.Code != 400 || len(s.records.Requests) != 0 {
		t.Fatalf("over-capacity request: %d %s", w.Code, w.Body)
	}
	form.Set("qty_custom-journal", "2")
	form.Set("qty_binding-guide", "1")
	if w := call(h, "POST", "/request", form, false); w.Code != 200 {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/request", url.Values{"name": {"A"}, "contact": {"b"}}, false); w.Code != 400 {
		t.Fatalf("empty request: %d", w.Code)
	}

	follow := url.Values{"name": {"Robin"}, "contact": {"robin@example.test"}}
	call(h, "POST", "/follow", follow, false)
	follow.Set("contact", "ROBIN@example.test")
	if w := call(h, "POST", "/follow", follow, false); !strings.Contains(w.Body.String(), "already follow") {
		t.Fatalf("second follow: %s", w.Body)
	}

	s, h = open(t, data)
	if len(s.records.Followers) != 1 || remaining(s, "custom-journal") != 0 || remaining(s, "binding-guide") != maxQuantity {
		t.Fatalf("saved records: %+v", s.records)
	}
	if w := call(h, "GET", "/offers", nil, false); !strings.Contains(w.Body.String(), "Not available right now") {
		t.Fatalf("sold-out commission still offered: %s", w.Body)
	}
	if w := call(h, "GET", "/studio", nil, false); w.Code != 401 || strings.Contains(w.Body.String(), "Taylor") {
		t.Fatalf("public studio: %d %s", w.Code, w.Body)
	}
	w := call(h, "GET", "/studio", nil, true)
	for _, want := range []string{"Taylor", "A5, dot grid", "$312.00", "Robin", "Mark done"} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("studio missing %q: %d %s", want, w.Code, w.Body)
		}
	}

	id := s.records.Requests[0].Receipt.ID
	if w := call(h, "POST", "/studio/requests/close", url.Values{"id": {id}, "token": {"forged"}}, true); w.Code != 403 {
		t.Fatalf("forged close: %d", w.Code)
	}
	if w := call(h, "POST", "/studio/requests/close", url.Values{"id": {id}, "token": {s.closeToken()}}, true); w.Code != 303 || s.records.Requests[0].Receipt.Status != "closed" {
		t.Fatalf("close: %d %+v", w.Code, s.records.Requests[0].Receipt)
	}
}

func TestOwnerAPI(t *testing.T) {
	s, h := open(t, t.TempDir())
	call(h, "POST", "/request", url.Values{"name": {"Taylor"}, "contact": {"t@example.test"}, "qty_binding-guide": {"1"}}, false)
	if w := call(h, "GET", "/studio/api/records", nil, false); w.Code != 401 {
		t.Fatalf("records without sign-in: %d", w.Code)
	}
	w := call(h, "GET", "/studio/api/records", nil, true)
	var got records
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil || len(got.Requests) != 1 {
		t.Fatalf("records: %d %s", w.Code, w.Body)
	}
	id := got.Requests[0].Receipt.ID
	closeReq := func(contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/studio/api/requests/close", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.SetBasicAuth("artisan", "test-passcode")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := closeReq("application/x-www-form-urlencoded", "id="+id); w.Code != 415 {
		t.Fatalf("form close: %d", w.Code)
	}
	if w := closeReq("application/json", `{"id":"missing"}`); w.Code != 404 || !strings.Contains(w.Body.String(), "bashy artisan requests") {
		t.Fatalf("unknown close: %d %s", w.Code, w.Body)
	}
	if w := closeReq("application/json", `{"id":"`+id+`"}`); w.Code != 200 || s.records.Requests[0].Receipt.Status != "closed" {
		t.Fatalf("close: %d %s", w.Code, w.Body)
	}
}

func TestStudioNeedsPasscode(t *testing.T) {
	s, err := openStudio(assets, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if w := call(s.handler(), "GET", "/studio", nil, true); w.Code != 503 || !strings.Contains(w.Body.String(), "ARTISAN_PASSCODE") {
		t.Fatalf("studio without passcode: %d %s", w.Code, w.Body)
	}
}

func TestAgentProfileRequestAndFollow(t *testing.T) {
	t.Setenv("ARTISAN_ROOM", "room-1")
	data := t.TempDir()
	s, h := open(t, data)

	w := call(h, "GET", "/artisan.json", nil, false)
	var profile struct {
		Schema     string `json:"schema"`
		RequestURL string `json:"request_url"`
		Room       string `json:"room"`
		Works      []work `json:"works"`
		Offers     []struct {
			ID        string `json:"id"`
			Price     int64  `json:"price_cents"`
			Remaining *int   `json:"remaining"`
		} `json:"offers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &profile); err != nil || profile.Schema != "dhnt.artisan/v1" || profile.RequestURL != "/api/requests" || profile.Room != "room-1" || len(profile.Works) != 3 || len(profile.Offers) != 4 {
		t.Fatalf("profile: %v %s", err, w.Body)
	}
	if profile.Offers[0].Remaining == nil || *profile.Offers[0].Remaining != 6 || profile.Offers[1].Remaining != nil {
		t.Fatalf("remaining: %s", w.Body)
	}

	id := strings.Repeat("ab", 32)
	form := url.Values{"id": {id}, "name": {"Agent buyer"}, "contact": {"buyer@example.test"}, "max_cents": {"6000"}, "qty_binding-session": {"1"}, "brief": {"Weekday evenings"}}
	w = call(h, "POST", "/api/requests", form, false)
	var rec receipt
	if err := json.Unmarshal(w.Body.Bytes(), &rec); w.Code != 201 || err != nil || rec.Schema != "dhnt.order/v1" || rec.Kind != "request" || rec.Status != "open" || rec.Total != 6000 || rec.Lines[0].Kind != "session" {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	again := call(h, "POST", "/api/requests", form, false)
	if again.Code != 200 || again.Body.String() != w.Body.String() {
		t.Fatalf("retry: %d %s", again.Code, again.Body)
	}
	if len(s.records.Requests) != 1 || remaining(s, "binding-session") != 3 {
		t.Fatalf("retry changed records: %+v", s.records.Requests)
	}

	form.Set("brief", "Mornings instead")
	if w := call(h, "POST", "/api/requests", form, false); w.Code != 409 {
		t.Fatalf("reused id: %d %s", w.Code, w.Body)
	}
	form.Set("id", strings.Repeat("cd", 32))
	form.Set("max_cents", "5000")
	if w := call(h, "POST", "/api/requests", form, false); w.Code != 409 || !strings.Contains(w.Body.String(), "/artisan.json") {
		t.Fatalf("over budget: %d %s", w.Code, w.Body)
	}
	form.Set("max_cents", "6000")
	form.Set("extra", "x")
	if w := call(h, "POST", "/api/requests", form, false); w.Code != 409 {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/requests", url.Values{"name": {"a"}, "contact": {"b"}, "id": {"short"}}, false); w.Code != 400 || !strings.Contains(w.Body.String(), "max_cents") {
		t.Fatalf("bad id: %d %s", w.Code, w.Body)
	}

	w = call(h, "POST", "/api/follow", url.Values{"name": {"Agent"}, "contact": {"agent@example.test"}}, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"following"`) || len(s.records.Followers) != 1 {
		t.Fatalf("api follow: %d %s", w.Code, w.Body)
	}
	if reopened, _ := open(t, data); len(reopened.records.Requests) != 1 || len(reopened.records.Followers) != 1 {
		t.Fatalf("not persisted: %+v", reopened.records)
	}
}

func TestMobileHome(t *testing.T) {
	_, h := open(t, t.TempDir())
	// Resolve the same relative links at an origin and under a console mount.
	for _, mount := range []string{"", "/apps/artisan"} {
		root := http.StripPrefix(mount, h)
		home := call(root, "GET", mount+"/", nil, false)
		page := home.Body.String()
		for _, want := range []string{
			`name="viewport" content="width=device-width`,
			`rel="alternate" type="application/json" href="artisan.json"`,
			`<nav aria-label="Artisan"><a href="follow">Follow</a><a href="#ask">Ask</a>`,
			`id="ask"`, `name="question"`, "Follow with your assistant",
			`href="artisan.json"`, `href="llms.txt"`, "Recent work",
		} {
			_, after, ok := strings.Cut(page, want)
			if !ok {
				t.Fatalf("home %s missing or out of order: %s", mount, want)
			}
			page = after
		}
		for path, want := range map[string]string{
			"follow": `action="follow"`, "llms.txt": "(artisan.json)", "artisan.json": `"schema":"dhnt.artisan/v1"`,
		} {
			got := call(root, "GET", mount+"/"+path, nil, false)
			if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), want) {
				t.Errorf("%s/%s: want 200 containing %s, got %d", mount, path, want, got.Code)
			}
		}
	}
}

func TestVisitorQuestion(t *testing.T) {
	s, h := open(t, t.TempDir())
	form := url.Values{"name": {"Robin"}, "contact": {"private@example.test"}, "question": {"  "}}
	for _, qty := range []string{"0", "1"} {
		if qty == "1" {
			form.Set("question", "Private question")
		}
		form.Set("qty_field-notebook", qty)
		if w := call(h, "POST", "/request", form, false); w.Code != http.StatusBadRequest || len(s.records.Requests) != 0 {
			t.Fatal("accepted blank or mixed question")
		}
	}
	form.Del("qty_field-notebook")
	if w := call(h, "POST", "/request", form, false); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Question sent") || len(s.records.Requests) != 1 {
		t.Fatalf("post question: %d %s", w.Code, w.Body)
	}
	r := s.records.Requests[0]
	if r.Total != 0 || len(r.Lines) != 0 || r.Receipt == nil || r.Receipt.Status != "open" || r.Brief != "Private question" {
		t.Fatal("question must be an open, free request")
	}
	for _, path := range []string{"/", "/artisan.json", "/today.json", "/studio", "/api/requests"} {
		page := call(h, "GET", path, nil, false).Body.String()
		if strings.Contains(page, r.Brief) || strings.Contains(page, r.Contact) {
			t.Errorf("leaked private question at %s", path)
		}
	}
	if page := call(h, "GET", "/studio", nil, true).Body.String(); !strings.Contains(page, r.Brief) || !strings.Contains(page, r.Contact) {
		t.Fatal("owner cannot see question")
	}
}
