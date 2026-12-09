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

func openAt(t *testing.T, data string) (*club, http.Handler) {
	t.Helper()
	c, err := openClub(assets, data, "test-passcode", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	return c, c.handler()
}

func send(h http.Handler, method, path, contentType, body string, organizer bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if organizer {
		req.SetBasicAuth("organizer", "test-passcode")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func form(h http.Handler, path string, v url.Values) *httptest.ResponseRecorder {
	return send(h, "POST", path, "application/x-www-form-urlencoded", v.Encode(), false)
}

func organize(t *testing.T, h http.Handler, kind, action, body string) (int, map[string]any) {
	t.Helper()
	w := send(h, "POST", "/organizer/api/"+kind+"/"+action, "application/json", body, true)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %v %s", kind, action, err, w.Body)
	}
	return w.Code, out
}

type publicView struct {
	Schema  string `json:"schema"`
	Members int    `json:"members"`
	Events  []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Date      string `json:"date"`
		Going     int    `json:"going"`
		SpotsLeft *int   `json:"spots_left"`
	} `json:"events"`
	Announcements []announcement `json:"announcements"`
}

func public(t *testing.T, h http.Handler) (publicView, string) {
	t.Helper()
	w := send(h, "GET", "/club.json", "", "", false)
	var v publicView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("club.json: %v %s", err, w.Body)
	}
	return v, w.Body.String()
}

func TestPublicPageAndSeed(t *testing.T) {
	_, h := openAt(t, t.TempDir())
	v, _ := public(t, h)
	if v.Schema != "dhnt.club/v1" || len(v.Events) != 1 || v.Events[0].Date != "2030-01-12" || *v.Events[0].SpotsLeft != 20 {
		t.Fatalf("seeded: %+v", v)
	}
	for path, want := range map[string]string{"/": "Riverside Morning Runners", "/llms.txt": "/club.json"} {
		if w := send(h, "GET", path, "", "", false); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("GET %s: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestJoinAndRSVP(t *testing.T) {
	data := t.TempDir()
	c, h := openAt(t, data)
	run := c.records.Events[0].ID
	if w := form(h, "/api/rsvp", url.Values{"event": {run}, "contact": {"ana@example.test"}, "status": {"going"}}); w.Code != 403 || !strings.Contains(w.Body.String(), "Join first") {
		t.Fatalf("rsvp before joining: %d %s", w.Code, w.Body)
	}
	if w := form(h, "/api/join", url.Values{"name": {"Ana"}, "contact": {"ana@example.test"}}); w.Code != 201 {
		t.Fatalf("join: %d %s", w.Code, w.Body)
	}
	if w := form(h, "/api/join", url.Values{"name": {"Ana"}, "contact": {"ANA@example.test"}}); w.Code != 200 || !strings.Contains(w.Body.String(), "already") {
		t.Fatalf("join again: %d %s", w.Code, w.Body)
	}
	if w := form(h, "/join", url.Values{"name": {"Ben"}, "contact": {"ben@example.test"}}); w.Code != 200 || !strings.Contains(w.Body.String(), "Welcome") {
		t.Fatalf("browser join: %d %s", w.Code, w.Body)
	}
	w := form(h, "/api/rsvp", url.Values{"event": {run}, "contact": {"ana@example.test"}, "status": {"going"}})
	var rec receipt
	if err := json.Unmarshal(w.Body.Bytes(), &rec); w.Code != 201 || err != nil || rec.Kind != "rsvp" || rec.Status != "going" || rec.Slot != "2030-01-12 08:00" || len(rec.ID) != 64 {
		t.Fatalf("rsvp: %d %s", w.Code, w.Body)
	}
	again := form(h, "/api/rsvp", url.Values{"event": {run}, "contact": {"ana@example.test"}, "status": {"going"}})
	if again.Code != 200 || !strings.Contains(again.Body.String(), rec.ID) || c.going(run) != 1 {
		t.Fatalf("rsvp again: %d %s", again.Code, again.Body)
	}
	if w := form(h, "/rsvp", url.Values{"event": {run}, "contact": {"ben@example.test"}, "status": {"going"}}); w.Code != 200 {
		t.Fatalf("browser rsvp: %d %s", w.Code, w.Body)
	}
	v, raw := public(t, h)
	if v.Members != 2 || v.Events[0].Going != 2 || *v.Events[0].SpotsLeft != 18 || strings.Contains(raw, "example.test") {
		t.Fatalf("public view (no contacts): %+v %s", v, raw)
	}
	if w := form(h, "/api/rsvp", url.Values{"event": {run}, "contact": {"ana@example.test"}, "status": {"cancelled"}}); w.Code != 200 || c.going(run) != 1 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	if w := form(h, "/api/rsvp", url.Values{"event": {"nope"}, "contact": {"ana@example.test"}, "status": {"going"}}); w.Code != 404 || !strings.Contains(w.Body.String(), "/club.json") {
		t.Fatalf("unknown event: %d %s", w.Code, w.Body)
	}
	c, _ = openAt(t, data)
	if len(c.records.Members) != 2 || len(c.records.RSVPs) != 2 || len(c.records.Events) != 1 {
		t.Fatalf("reopened (seeded once): %+v", c.records)
	}
}

func TestCapacity(t *testing.T) {
	c, h := openAt(t, t.TempDir())
	if code, _ := organize(t, h, "events", "add", `{"id":"workshop","title":"Stretching workshop","date":"2030-01-09","time":"18:00","capacity":1}`); code != 201 {
		t.Fatalf("add event: %d", code)
	}
	for _, who := range []string{"a", "b"} {
		form(h, "/api/join", url.Values{"name": {who}, "contact": {who + "@example.test"}})
	}
	form(h, "/api/rsvp", url.Values{"event": {"workshop"}, "contact": {"a@example.test"}, "status": {"going"}})
	if w := form(h, "/api/rsvp", url.Values{"event": {"workshop"}, "contact": {"b@example.test"}, "status": {"going"}}); w.Code != 409 || !strings.Contains(w.Body.String(), "full") {
		t.Fatalf("full: %d %s", w.Code, w.Body)
	}
	form(h, "/api/rsvp", url.Values{"event": {"workshop"}, "contact": {"a@example.test"}, "status": {"cancelled"}})
	if w := form(h, "/api/rsvp", url.Values{"event": {"workshop"}, "contact": {"b@example.test"}, "status": {"going"}}); w.Code != 201 || c.going("workshop") != 1 {
		t.Fatalf("after a cancel: %d %s", w.Code, w.Body)
	}
}

func TestOrganizer(t *testing.T) {
	c, h := openAt(t, t.TempDir())
	if w := send(h, "GET", "/organizer", "", "", false); w.Code != 401 {
		t.Fatalf("organizer signed out: %d", w.Code)
	}
	if code, _ := organize(t, h, "events", "add", `{"title":"Bad","date":"2030-01-09","time":"7pm"}`); code != 400 {
		t.Fatalf("bad time: %d", code)
	}
	if code, out := organize(t, h, "announcements", "add", `{"id":"route","text":"New route along the river"}`); code != 201 || out["message"] != "Announced." {
		t.Fatalf("announce: %d %v", code, out)
	}
	if code, out := organize(t, h, "announcements", "add", `{"id":"route","text":"New route along the river"}`); code != 200 || out["message"] != "Already there." {
		t.Fatalf("announce again: %d %v", code, out)
	}
	if code, _ := organize(t, h, "members", "add", `{"name":"Cleo","contact":"cleo@example.test"}`); code != 201 {
		t.Fatalf("add member: %d", code)
	}
	run := c.records.Events[0].ID
	form(h, "/api/rsvp", url.Values{"event": {run}, "contact": {"cleo@example.test"}, "status": {"going"}})
	w := send(h, "GET", "/organizer", "", "", true)
	for _, want := range []string{"Cleo", "cleo@example.test", "New route along the river", "Saturday 5 km"} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("organizer page missing %q: %d %s", want, w.Code, w.Body)
		}
	}
	f := url.Values{"kind": {"announcements"}, "action": {"remove"}, "id": {"route"}, "token": {"forged"}}
	if w := send(h, "POST", "/organizer/form", "application/x-www-form-urlencoded", f.Encode(), true); w.Code != 403 {
		t.Fatalf("forged form: %d", w.Code)
	}
	f.Set("token", c.formToken())
	if w := send(h, "POST", "/organizer/form", "application/x-www-form-urlencoded", f.Encode(), true); w.Code != 303 || len(c.records.Announcements) != 0 {
		t.Fatalf("form remove: %d", w.Code)
	}
	cleo := c.records.Members[0].ID
	if code, _ := organize(t, h, "members", "remove", `{"id":"`+cleo+`"}`); code != 200 || len(c.records.RSVPs) != 0 {
		t.Fatalf("remove member with RSVPs: %d %+v", code, c.records.RSVPs)
	}
	if code, out := organize(t, h, "events", "remove", `{"id":"nope"}`); code != 404 || !strings.Contains(out["message"].(string), "bashy club organizer") {
		t.Fatalf("remove unknown: %d %v", code, out)
	}
	if w := send(h, "POST", "/organizer/api/events/add", "application/x-www-form-urlencoded", "title=x", true); w.Code != 415 {
		t.Fatalf("form body on the API: %d", w.Code)
	}
	nopass, _ := openClub(assets, t.TempDir(), "", func() time.Time { return monday })
	if w := send(nopass.handler(), "GET", "/organizer", "", "", true); w.Code != 503 || !strings.Contains(w.Body.String(), "CLUB_PASSCODE") {
		t.Fatalf("no passcode: %d", w.Code)
	}
}
