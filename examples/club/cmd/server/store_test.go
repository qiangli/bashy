package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func upstreamClub(t *testing.T, owner *httptest.Server) (*club, http.Handler, string) {
	t.Helper()
	t.Setenv("BASHY_APP_DATA_MODE", "upstream")
	t.Setenv("BASHY_APP_UPSTREAM", owner.URL+"/")
	t.Setenv("BASHY_APP_ADDR", "")
	data := t.TempDir()
	c, h := openAt(t, data)
	return c, h, data
}

func TestUpstreamRecordsViews(t *testing.T) {
	var calls atomic.Int32
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" {
			t.Errorf("unexpected upstream credentials or options on %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/club.json":
			writeJSON(w, 200, map[string]any{
				"name": "Owner identity", "about": "Owner about", "contact": "Owner contact",
				"members": calls.Add(1),
				"events": []map[string]any{
					{"id": "race", "title": "Owner race", "date": "2030-01-08", "going": 3},
					{"id": "later", "title": "Later race", "date": "2030-02-01"},
				},
				"announcements": []announcement{{ID: "notice", Text: "Owner notice"}},
			})
		case "/organizer/api/records":
			io.WriteString(w, `{"name":"Owner identity","members":[{"name":"Owner member"}],"events":[{"title":"Owner race","attendees":[{"name":"Race attendee"}]}]}`)
		case "/api/events":
			io.WriteString(w, `[{"id":"race","title":"Owner race","date":"2030-01-08"},{"id":"later","title":"Later race","date":"2030-02-01"}]`)
		case "/api/members", "/api/rsvps", "/api/announcements":
			writeJSON(w, 200, []string{r.URL.Path})
		default:
			http.NotFound(w, r)
		}
	}))
	defer owner.Close()
	c, h, _ := upstreamClub(t, owner)
	checks := []struct {
		path string
		want []string
		omit string
	}{
		{"/?options=week", []string{c.data.Name, "Owner race", "Owner notice"}, "Later race"},
		{"/club.json?options=week", []string{c.data.Name, c.data.About, c.data.Contact, `"members":2`, `"going":3`}, "Owner identity"},
		{"/today.json", []string{c.data.Name, `"count":3`}, "Owner identity"},
		{"/organizer", []string{c.data.Name, "Owner member", "Race attendee", c.formToken()}, "Owner identity"},
		{"/organizer/api/records", []string{c.data.Name, "Owner member", "Race attendee"}, "Owner identity"},
		{"/api/events?options=week", []string{"Owner race"}, "Later race"},
		{"/api/members", []string{"/api/members"}, ""},
		{"/api/rsvps", []string{"/api/rsvps"}, ""},
		{"/api/announcements", []string{"/api/announcements"}, ""},
	}
	for _, check := range checks {
		w := send(h, "GET", check.path, "", "", true)
		if w.Code != 200 || (check.omit != "" && strings.Contains(w.Body.String(), check.omit)) {
			t.Errorf("GET %s: %d %s", check.path, w.Code, w.Body)
		}
		for _, want := range check.want {
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("GET %s missing %q: %s", check.path, want, w.Body)
			}
		}
	}
}

func TestUpstreamRecordsWrites(t *testing.T) {
	type operation struct{ method, path, contentType, body string }
	requests := make(chan operation, 1)
	nextRequest := func() operation {
		t.Helper()
		select {
		case op := <-requests:
			return op
		default:
			t.Fatal("owner did not receive the write")
			return operation{}
		}
	}
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		requests <- operation{r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type"), string(raw)}
		writeJSON(w, 201, map[string]string{"message": "Owner confirmation", "status": "going"})
	}))
	defer owner.Close()
	c, h, data := upstreamClub(t, owner)
	const jsonType = "application/json"
	const formType = "application/x-www-form-urlencoded"
	for _, op := range []operation{
		{"POST", "/api/join", formType, "name=Club+Member&contact=member"},
		{"POST", "/api/rsvp", formType, "status=going&event=race&contact=member"},
		{"POST", "/api/events", jsonType, `{"title":"Race","date":"2030-01-08"}`},
		{"PATCH", "/api/announcements/notice", jsonType, `{"text":"Updated"}`},
		{"DELETE", "/api/members/member", "", ""},
		{"DELETE", "/api/rsvps/race?contact=club%20member", "", ""},
		{"POST", "/organizer/api/events/add", jsonType, `{"title":"Race"}`},
		{"POST", "/organizer/api/events/update", jsonType, `{"id":"race","title":"New title"}`},
		{"POST", "/organizer/api/events/remove", jsonType, `{"id":"race"}`},
	} {
		w := send(h, op.method, op.path, op.contentType, op.body, true)
		if w.Code != 201 || !strings.Contains(w.Body.String(), "Owner confirmation") {
			t.Fatalf("%s %s: %d %s", op.method, op.path, w.Code, w.Body)
		}
		if got := nextRequest(); got != op {
			t.Errorf("forwarded %+v, want %+v", got, op)
		}
	}
	for _, form := range []struct{ path, body, want string }{
		{"/join", "name=Club+Member&contact=member", "Owner confirmation"},
		{"/rsvp", "status=going&event=race&contact=member", "RSVP: going."},
	} {
		w := send(h, "POST", form.path, formType, form.body, false)
		if w.Code != 200 || !strings.Contains(w.Body.String(), form.want) {
			t.Fatalf("%s: %d %s", form.path, w.Code, w.Body)
		}
		if got := nextRequest(); got != (operation{"POST", "/api" + form.path, formType, form.body}) {
			t.Errorf("forwarded form as %+v", got)
		}
	}
	values := url.Values{"token": {c.formToken()}, "kind": {"events"}, "action": {"add"}, "title": {"Race"}, "capacity": {"5"}}
	w := send(h, "POST", "/organizer/form", formType, values.Encode(), true)
	if w.Code != 303 || w.Header().Get("Location") != "/organizer" {
		t.Fatalf("organizer form: %d %s", w.Code, w.Body)
	}
	got := nextRequest()
	var body organizerOp
	if got.method != "POST" || got.path != "/organizer/api/events/add" || got.contentType != jsonType ||
		json.Unmarshal([]byte(got.body), &body) != nil || body.Title != "Race" || body.Capacity != 5 {
		t.Errorf("forwarded organizer form as %+v", got)
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
		t.Fatalf("upstream wrote to own data directory: %v %v", entries, err)
	}
}

func TestUpstreamRecordsFailure(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, "Refused by owner")
	}))
	_, h, _ := upstreamClub(t, owner)
	for _, path := range []string{"/", "/club.json", "/today.json", "/organizer", "/organizer/api/records", "/api/events"} {
		w := send(h, "GET", path, "", "", true)
		if w.Code != 403 || w.Body.String() != "Refused by owner" {
			t.Errorf("GET %s: %d %q", path, w.Code, w.Body)
		}
	}
	w := send(h, "POST", "/join", "application/x-www-form-urlencoded", "name=Member&contact=member", false)
	if w.Code != 403 || w.Body.String() != "Refused by owner" {
		t.Errorf("POST /join: %d %q", w.Code, w.Body)
	}
	w = send(h, "PATCH", "/api/events/race", "application/json", `{"title":"New title"}`, true)
	if w.Code != 403 || w.Body.String() != "Refused by owner" {
		t.Errorf("PATCH /api/events/race: %d %q", w.Code, w.Body)
	}
	owner.Close()
	w = send(h, "GET", "/", "", "", false)
	for _, want := range []string{"connection refused", "the owner's app is not reachable through the member route", "retry, or check with bashy app show APP"} {
		if w.Code != 502 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("expected 502 with %q, got %d %s", want, w.Code, w.Body)
		}
	}
}
