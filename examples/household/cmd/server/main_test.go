package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// monday is the fixed clock: Monday 2030-01-07, 08:00 local time.
var monday = time.Date(2030, 1, 7, 8, 0, 0, 0, time.Local)

func openAt(t *testing.T, data string) (*home, http.Handler) {
	t.Helper()
	h, err := openHome(assets, data, "test-passcode", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	return h, h.handler()
}

func send(h http.Handler, method, path, contentType, body string, signedIn bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if signedIn {
		req.SetBasicAuth("home", "test-passcode")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func api(t *testing.T, h http.Handler, kind, action, body string) (int, map[string]any) {
	t.Helper()
	w := send(h, "POST", "/api/"+kind+"/"+action, "application/json", body, true)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %v %s", kind, action, err, w.Body)
	}
	return w.Code, out
}

func stateOf(t *testing.T, h http.Handler) state {
	t.Helper()
	var s state
	w := send(h, "GET", "/api/state", "", "", true)
	if err := json.Unmarshal(w.Body.Bytes(), &s); w.Code != 200 || err != nil {
		t.Fatalf("state: %d %v %s", w.Code, err, w.Body)
	}
	return s
}

func TestPrivateToTheHousehold(t *testing.T) {
	h, err := openHome(assets, t.TempDir(), "", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	if w := send(h.handler(), "GET", "/", "", "", true); w.Code != 503 || !strings.Contains(w.Body.String(), "HOUSEHOLD_PASSCODE") {
		t.Fatalf("no passcode: %d %s", w.Code, w.Body)
	}
	_, hh := openAt(t, t.TempDir())
	for _, path := range []string{"/", "/api/state"} {
		if w := send(hh, "GET", path, "", "", false); w.Code != 401 {
			t.Errorf("GET %s signed out: %d", path, w.Code)
		}
	}
}

func TestSeedPageAndForm(t *testing.T) {
	h, hh := openAt(t, t.TempDir())
	s := stateOf(t, hh)
	if s.Schema != "dhnt.household/v1" || len(s.Chores) != 2 || s.Chores[0].Title != "Water the plants" || s.Chores[0].Due != "2030-01-07" || s.Chores[1].Due != "2030-01-09" {
		t.Fatalf("seeded chores: %+v", s.Chores)
	}
	w := send(hh, "GET", "/", "", "", true)
	for _, want := range []string{"The Lane Street home", "Take out the recycling", "Nothing to buy."} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("page missing %q: %d %s", want, w.Code, w.Body)
		}
	}
	form := url.Values{"kind": {"shop"}, "action": {"add"}, "text": {"Oat milk"}, "by": {"Sam"}, "token": {"forged"}}
	if w := send(hh, "POST", "/form", "application/x-www-form-urlencoded", form.Encode(), true); w.Code != 403 {
		t.Fatalf("forged form: %d", w.Code)
	}
	form.Set("token", h.formToken())
	if w := send(hh, "POST", "/form", "application/x-www-form-urlencoded", form.Encode(), true); w.Code != 303 || len(h.records.Shop) != 1 {
		t.Fatalf("form add: %d %s", w.Code, w.Body)
	}
	if w := send(hh, "POST", "/api/shop/add", "application/x-www-form-urlencoded", "text=x", true); w.Code != 415 {
		t.Fatalf("form body on the API: %d", w.Code)
	}
}

func TestShoppingList(t *testing.T) {
	h, hh := openAt(t, t.TempDir())
	if code, out := api(t, hh, "shop", "add", `{"id":"eggs","text":"Eggs","qty":"12","by":"Jordan"}`); code != 201 || out["result"].(map[string]any)["qty"] != "12" {
		t.Fatalf("add: %d %v", code, out)
	}
	if code, out := api(t, hh, "shop", "add", `{"id":"eggs","text":"Eggs","qty":"12","by":"Jordan"}`); code != 200 || out["message"] != "Already there." || len(h.records.Shop) != 1 {
		t.Fatalf("retried add: %d %v", code, out)
	}
	if code, out := api(t, hh, "shop", "add", `{"text":"Bread","by":"Visitor"}`); code != 400 || !strings.Contains(out["message"].(string), "Sam, Jordan, Kai") {
		t.Fatalf("not a member: %d %v", code, out)
	}
	api(t, hh, "shop", "add", `{"id":"bread","text":"Bread","by":"Kai"}`)
	if code, _ := api(t, hh, "shop", "done", `{"id":"eggs"}`); code != 200 || !h.records.Shop[0].Done {
		t.Fatalf("bought: %d %+v", code, h.records.Shop)
	}
	if code, out := api(t, hh, "shop", "clear", `{}`); code != 200 || out["result"].(map[string]any)["removed"] != 1.0 || len(h.records.Shop) != 1 {
		t.Fatalf("clear: %d %v", code, out)
	}
}

func TestChoresRotate(t *testing.T) {
	h, hh := openAt(t, t.TempDir())
	recycling := h.records.Chores[0].ID
	if code, _ := api(t, hh, "chores", "done", `{"id":"`+recycling+`"}`); code != 400 {
		t.Fatalf("done without by: %d", code)
	}
	code, out := api(t, hh, "chores", "done", `{"id":"`+recycling+`","by":"Kai"}`)
	c := h.records.Chores[0]
	if code != 200 || c.Due != "2030-01-16" || c.Who != "Sam" || c.LastBy != "Kai" || c.LastDone != "2030-01-07" || !strings.Contains(out["message"].(string), "Sam's turn") {
		t.Fatalf("weekly done: %d %v %+v", code, out, c)
	}
	if code, _ := api(t, hh, "chores", "add", `{"id":"oven","title":"Clean the oven","who":"Jordan","every":"monthly","by":"Sam"}`); code != 400 {
		t.Fatalf("bad every: %d", code)
	}
	if code, out := api(t, hh, "chores", "add", `{"id":"oven","title":"Clean the oven","who":"Jordan","by":"Sam"}`); code != 201 || out["result"].(map[string]any)["due"] != "2030-01-07" {
		t.Fatalf("one-off: %d %v", code, out)
	}
	if code, _ := api(t, hh, "chores", "done", `{"id":"oven","by":"Jordan"}`); code != 200 || !h.records.Chores[2].Done {
		t.Fatalf("one-off done: %d %+v", code, h.records.Chores[2])
	}
}

func TestCalendarAndNotes(t *testing.T) {
	data := t.TempDir()
	h, hh := openAt(t, data)
	api(t, hh, "events", "add", `{"id":"past","title":"New year","date":"2030-01-01","by":"Sam"}`)
	api(t, hh, "events", "add", `{"id":"dentist","title":"Dentist","date":"2030-01-10","time":"15:30","who":"Kai","by":"Jordan"}`)
	api(t, hh, "events", "add", `{"id":"dinner","title":"Family dinner","date":"2030-01-08","who":"everyone","by":"Sam"}`)
	if code, _ := api(t, hh, "events", "add", `{"title":"Bad","date":"2030-01-08","time":"25:00","by":"Sam"}`); code != 400 {
		t.Fatalf("bad time: %d", code)
	}
	if s := stateOf(t, hh); len(s.Events) != 2 || s.Events[0].ID != "dinner" || s.Events[1].ID != "dentist" {
		t.Fatalf("upcoming events: %+v", s.Events)
	}
	if code, _ := api(t, hh, "events", "done", `{"id":"dinner","by":"Sam"}`); code != 400 {
		t.Fatalf("done on an event: %d", code)
	}
	if code, _ := api(t, hh, "events", "remove", `{"id":"dinner"}`); code != 200 {
		t.Fatalf("remove event: %d", code)
	}
	if code, out := api(t, hh, "events", "remove", `{"id":"dinner"}`); code != 404 || !strings.Contains(out["message"].(string), "bashy household show") {
		t.Fatalf("remove twice: %d %v", code, out)
	}
	if code, _ := api(t, hh, "notes", "add", `{"id":"wifi","text":"Wi-Fi password is on the fridge","by":"Jordan"}`); code != 201 {
		t.Fatalf("note: %d", code)
	}
	if code, _ := api(t, hh, "pets", "add", `{"text":"x","by":"Sam"}`); code != 404 {
		t.Fatalf("unknown kind: %d", code)
	}
	h, _ = openAt(t, data)
	if len(h.records.Events) != 2 || len(h.records.Notes) != 1 || len(h.records.Chores) != 2 {
		t.Fatalf("reopened (seeded once): %+v", h.records)
	}
}
