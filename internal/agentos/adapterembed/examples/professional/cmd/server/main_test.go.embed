package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// monday is the fixed clock: Monday 2030-01-07, 08:00 local time.
var monday = time.Date(2030, 1, 7, 8, 0, 0, 0, time.Local)

func call(h http.Handler, method, path string, values url.Values, owner bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if owner {
		req.SetBasicAuth("pro", "test-passcode")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func open(t *testing.T, data string) (*practice, http.Handler) {
	t.Helper()
	p, err := openPractice(assets, data, "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	p.now = func() time.Time { return monday }
	return p, p.handler()
}

func profileOf(t *testing.T, h http.Handler) (out struct {
	Schema     string   `json:"schema"`
	BookingURL string   `json:"booking_url"`
	InquiryURL string   `json:"inquiry_url"`
	OpenSlots  []string `json:"open_slots"`
	Services   []service
}) {
	t.Helper()
	w := call(h, "GET", "/pro.json", nil, false)
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("pro.json: %v %s", err, w.Body)
	}
	return out
}

func TestPages(t *testing.T) {
	_, h := open(t, t.TempDir())
	for path, want := range map[string]string{
		"/":         "Certified cloud data engineer",
		"/work":     "Alerts the on-call team trusts",
		"/services": "2030-01-07 09:00",
		"/llms.txt": "/pro.json",
	} {
		if w := call(h, "GET", path, nil, false); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("GET %s: %d, want %q in %s", path, w.Code, want, w.Body)
		}
	}
}

func TestSlotsFollowHoursAndGrid(t *testing.T) {
	p, h := open(t, t.TempDir())
	slots := profileOf(t, h).OpenSlots
	for _, want := range []string{"2030-01-07 09:00", "2030-01-07 16:00", "2030-01-11 11:00"} {
		if !slices.Contains(slots, want) {
			t.Errorf("open slots miss %s: %v", want, slots)
		}
	}
	for _, not := range []string{"2030-01-07 17:00", "2030-01-11 12:00", "2030-01-12 10:00"} {
		if slices.Contains(slots, not) {
			t.Errorf("open slots include %s outside the hours", not)
		}
	}
	for _, c := range [][2]string{{"2030-01-07", "09:30"}, {"2030-01-12", "10:00"}, {"2030-01-07", "17:00"}, {"2029-12-31", "10:00"}, {"Monday", "10:00"}} {
		if p.slotError(c[0], c[1]) == "" {
			t.Errorf("%s %s accepted", c[0], c[1])
		}
	}
}

func TestBrowserBookingInquiryAndOffice(t *testing.T) {
	data := t.TempDir()
	p, h := open(t, data)
	book := url.Values{"name": {"Taylor"}, "contact": {"t@example.test"}, "service": {"review"}, "slot": {"2030-01-07 10:00"}, "brief": {"Our nightly job"}}
	if w := call(h, "POST", "/book", book, false); w.Code != 200 || !strings.Contains(w.Body.String(), "Booked Pipeline review") {
		t.Fatalf("book: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/book", book, false); w.Code != 409 || !strings.Contains(w.Body.String(), "taken") {
		t.Fatalf("double booking: %d %s", w.Code, w.Body)
	}
	book.Set("service", "project")
	book.Set("slot", "2030-01-07 11:00")
	if w := call(h, "POST", "/book", book, false); w.Code != 400 || !strings.Contains(w.Body.String(), "inquiry") {
		t.Fatalf("booking a project: %d %s", w.Code, w.Body)
	}
	inquiry := url.Values{"name": {"Sam"}, "contact": {"s@example.test"}, "service": {"project"}}
	if w := call(h, "POST", "/inquire", inquiry, false); w.Code != 400 {
		t.Fatalf("inquiry without brief: %d", w.Code)
	}
	inquiry.Set("brief", "Move our batch to streaming by March")
	if w := call(h, "POST", "/inquire", inquiry, false); w.Code != 200 || !strings.Contains(w.Body.String(), "quote") {
		t.Fatalf("inquiry: %d %s", w.Code, w.Body)
	}

	p, h = open(t, data)
	if len(p.records.Requests) != 2 || slices.Contains(profileOf(t, h).OpenSlots, "2030-01-07 10:00") {
		t.Fatalf("saved: %+v", p.records.Requests)
	}
	if w := call(h, "GET", "/office", nil, false); w.Code != 401 || strings.Contains(w.Body.String(), "Taylor") {
		t.Fatalf("public office: %d", w.Code)
	}
	w := call(h, "GET", "/office", nil, true)
	for _, want := range []string{"Taylor", "Our nightly job", "streaming by March", "2030-01-07 10:00", ">confirmed<"} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("office missing %q: %d %s", want, w.Code, w.Body)
		}
	}
	id := p.records.Requests[0].Receipt.ID
	form := url.Values{"id": {id}, "status": {"confirmed"}, "token": {"forged"}}
	if w := call(h, "POST", "/office/requests/status", form, true); w.Code != 403 {
		t.Fatalf("forged form: %d", w.Code)
	}
	form.Set("token", p.statusToken())
	if w := call(h, "POST", "/office/requests/status", form, true); w.Code != 303 || p.records.Requests[0].Receipt.Status != "confirmed" {
		t.Fatalf("confirm: %d %+v", w.Code, p.records.Requests[0].Receipt)
	}
	form.Set("status", "declined")
	call(h, "POST", "/office/requests/status", form, true)
	if !slices.Contains(profileOf(t, h).OpenSlots, "2030-01-07 10:00") {
		t.Fatal("a declined booking still holds its slot")
	}
	if w := call(h, "POST", "/office/requests/status", form, true); w.Code != 409 {
		t.Fatalf("changing a declined request: %d", w.Code)
	}
}

func TestAgentBookingAndInquiry(t *testing.T) {
	p, h := open(t, t.TempDir())
	pro := profileOf(t, h)
	if pro.Schema != "dhnt.professional/v1" || pro.BookingURL != "/api/bookings" || pro.InquiryURL != "/api/inquiries" || len(pro.Services) != 3 {
		t.Fatalf("profile: %+v", pro)
	}
	id := strings.Repeat("ab", 32)
	form := url.Values{"id": {id}, "name": {"Agent"}, "contact": {"a@example.test"}, "service": {"review"}, "date": {"2030-01-08"}, "time": {"14:00"}, "max_cents": {"20000"}}
	if w := call(h, "POST", "/api/bookings", form, false); w.Code != 409 || !strings.Contains(w.Body.String(), "max_cents") {
		t.Fatalf("over budget: %d %s", w.Code, w.Body)
	}
	form.Set("max_cents", "25000")
	w := call(h, "POST", "/api/bookings", form, false)
	var rec receipt
	if err := json.Unmarshal(w.Body.Bytes(), &rec); w.Code != 201 || err != nil || rec.Kind != "booking" || rec.Slot != "2030-01-08 14:00" || rec.Total != 25000 || rec.Status != "open" {
		t.Fatalf("booking: %d %s", w.Code, w.Body)
	}
	if again := call(h, "POST", "/api/bookings", form, false); again.Code != 200 || again.Body.String() != w.Body.String() {
		t.Fatalf("retry: %d %s", again.Code, again.Body)
	}
	form.Set("time", "15:00")
	if w := call(h, "POST", "/api/bookings", form, false); w.Code != 409 || !strings.Contains(w.Body.String(), "different request") {
		t.Fatalf("reused id: %d %s", w.Code, w.Body)
	}
	form.Set("id", strings.Repeat("cd", 32))
	form.Set("date", "2030-01-12")
	if w := call(h, "POST", "/api/bookings", form, false); w.Code != 409 || !strings.Contains(w.Body.String(), "/pro.json") {
		t.Fatalf("Saturday: %d %s", w.Code, w.Body)
	}
	form.Set("extra", "x")
	if w := call(h, "POST", "/api/bookings", form, false); w.Code != 400 || !strings.Contains(w.Body.String(), "max_cents") {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
	}

	inq := url.Values{"id": {strings.Repeat("ef", 32)}, "name": {"Agent"}, "contact": {"a@example.test"}, "service": {"project"}, "brief": {"A quote for a migration"}}
	w = call(h, "POST", "/api/inquiries", inq, false)
	rec = receipt{}
	if err := json.Unmarshal(w.Body.Bytes(), &rec); w.Code != 201 || err != nil || rec.Kind != "inquiry" || rec.Total != 0 || rec.Slot != "" {
		t.Fatalf("inquiry: %d %s", w.Code, w.Body)
	}
	if len(p.records.Requests) != 2 {
		t.Fatalf("records: %+v", p.records.Requests)
	}
}

func TestOwnerAPI(t *testing.T) {
	p, h := open(t, t.TempDir())
	call(h, "POST", "/inquire", url.Values{"name": {"S"}, "contact": {"s@example.test"}, "service": {"project"}, "brief": {"quote"}}, false)
	if w := call(h, "GET", "/office/api/records", nil, false); w.Code != 401 {
		t.Fatalf("records without sign-in: %d", w.Code)
	}
	w := call(h, "GET", "/office/api/records", nil, true)
	var got records
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil || len(got.Requests) != 1 {
		t.Fatalf("records: %d %s", w.Code, w.Body)
	}
	id := got.Requests[0].Receipt.ID
	set := func(contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/office/api/requests/status", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.SetBasicAuth("pro", "test-passcode")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := set("application/x-www-form-urlencoded", "id="+id+"&status=done"); w.Code != 415 {
		t.Fatalf("form status: %d", w.Code)
	}
	if w := set("application/json", `{"id":"`+id+`","status":"paid"}`); w.Code != 400 {
		t.Fatalf("unknown status: %d", w.Code)
	}
	if w := set("application/json", `{"id":"missing","status":"done"}`); w.Code != 404 || !strings.Contains(w.Body.String(), "bashy professional requests") {
		t.Fatalf("unknown id: %d %s", w.Code, w.Body)
	}
	if w := set("application/json", `{"id":"`+id+`","status":"done"}`); w.Code != 200 || p.records.Requests[0].Receipt.Status != "done" {
		t.Fatalf("done: %d %s", w.Code, w.Body)
	}
}

func TestOfficeNeedsPasscode(t *testing.T) {
	p, err := openPractice(assets, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if w := call(p.handler(), "GET", "/office", nil, true); w.Code != 503 || !strings.Contains(w.Body.String(), "PRO_PASSCODE") {
		t.Fatalf("office without passcode: %d %s", w.Code, w.Body)
	}
}
