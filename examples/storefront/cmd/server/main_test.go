package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// testShop is the shop the tests sell from. It is not the owner's catalog.json
// and facets.json: an owner changes those, and a changed price or an opened
// facet is not a broken shop. TestOwnersShopData checks the owner's files.
var testShop = os.DirFS(filepath.Join("..", "..", "spec", "shop", "cmd", "server"))

func request(h http.Handler, method, path string, values url.Values, staff bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if staff {
		req.SetBasicAuth("staff", "test-passcode")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestPickupOrderAndStaffView(t *testing.T) {
	data := t.TempDir()
	s, err := openShop(testShop, data, "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	if w := request(h, "GET", "/", nil, false); w.Code != 200 || !strings.Contains(w.Body.String(), "Used, good condition") {
		t.Fatalf("catalog: %d %s", w.Code, w.Body)
	}

	form := url.Values{"name": {"Taylor"}, "contact": {"taylor@example.test"}, "qty_lamp": {"3"}, "qty_basket": {"1"}}
	if w := request(h, "POST", "/order", form, false); w.Code != 400 {
		t.Fatalf("out-of-stock order: %d %s", w.Code, w.Body)
	}
	if len(s.records.Orders) != 0 {
		t.Fatal("refused order changed the records")
	}
	form.Set("qty_lamp", "2")
	if w := request(h, "POST", "/order", form, false); w.Code != 200 {
		t.Fatalf("pickup order: %d %s", w.Code, w.Body)
	}
	reopened, err := openShop(testShop, data, "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	if inventory := reopened.inventory(); inventory[1].Stock != 0 || inventory[2].Stock != 3 {
		t.Fatalf("saved stock: %+v", inventory)
	}
	h = reopened.handler()
	if w := request(h, "GET", "/staff", nil, false); w.Code != 401 || strings.Contains(w.Body.String(), "Taylor") {
		t.Fatalf("public staff view: %d %s", w.Code, w.Body)
	}
	if w := request(h, "GET", "/staff", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), "$63.00") || !strings.Contains(w.Body.String(), "Taylor") {
		t.Fatalf("staff orders: %d %s", w.Code, w.Body)
	}
}

func TestBookingHoursAndCapacity(t *testing.T) {
	s, err := openShop(testShop, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	sunday := time.Now().AddDate(0, 0, 7)
	for sunday.Weekday() != time.Sunday {
		sunday = sunday.AddDate(0, 0, 1)
	}
	form := url.Values{"name": {"Taylor"}, "contact": {"taylor@example.test"}, "date": {sunday.Format(time.DateOnly)}}
	if w := request(h, "POST", "/book", form, false); w.Code != 400 {
		t.Fatalf("closed-day booking: %d %s", w.Code, w.Body)
	}
	monday := sunday.AddDate(0, 0, 1).Format(time.DateOnly)
	form.Set("date", monday)
	for range s.catalog.BookingsPerDay {
		if w := request(h, "POST", "/book", form, false); w.Code != 200 {
			t.Fatalf("open-day booking: %d %s", w.Code, w.Body)
		}
	}
	if w := request(h, "POST", "/book", form, false); w.Code != 409 {
		t.Fatalf("full-day booking: %d %s", w.Code, w.Body)
	}
	if w := request(h, "GET", "/staff", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), monday) {
		t.Fatalf("staff bookings: %d %s", w.Code, w.Body)
	}
}

func TestPickupReceiptRetryAndClose(t *testing.T) {
	data := t.TempDir()
	s, err := openShop(testShop, data, "staff-fixture")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	id := strings.Repeat("f", 64)
	form := url.Values{"id": {id}, "name": {"Fixture"}, "contact": {"fixture@example.invalid"}, "qty_lamp": {"2"}, "max_cents": {"4800"}}
	post := func(path string, values url.Values, staff bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if staff {
			r.SetBasicAuth("staff", "staff-fixture")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	form.Set("max_cents", "4700")
	if w := post("/api/orders", form, false); w.Code != http.StatusConflict {
		t.Fatalf("price changed: %d %s", w.Code, w.Body)
	}
	form.Set("max_cents", "4800")
	first := post("/api/orders", form, false)
	if first.Code != http.StatusCreated || strings.Contains(first.Body.String(), "fixture@example.invalid") {
		t.Fatalf("receipt: %d %s", first.Code, first.Body)
	}
	reopened, err := openShop(testShop, data, "staff-fixture")
	if err != nil {
		t.Fatal(err)
	}
	h = reopened.handler()
	retry := post("/api/orders", form, false)
	if retry.Code != http.StatusOK || retry.Body.String() != first.Body.String() || len(reopened.records.Orders) != 1 {
		t.Fatalf("idempotent receipt: %d %s", retry.Code, retry.Body)
	}
	close := url.Values{"id": {id}, "token": {"invalid"}}
	if w := post("/staff/orders/close", close, true); w.Code != http.StatusForbidden {
		t.Fatalf("invalid staff form: %d %s", w.Code, w.Body)
	}
	close.Set("token", reopened.pickupCloseToken())
	if w := post("/staff/orders/close", close, true); w.Code != http.StatusSeeOther {
		t.Fatalf("close: %d %s", w.Code, w.Body)
	}
	if w := post("/api/orders", form, false); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"closed"`) {
		t.Fatalf("closed receipt: %d %s", w.Code, w.Body)
	}
}

func TestStaffAPI(t *testing.T) {
	s, err := openShop(testShop, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	id := strings.Repeat("e", 64)
	request(h, "POST", "/api/orders", url.Values{"id": {id}, "name": {"Agent"}, "contact": {"a@example.test"}, "qty_basket": {"1"}, "max_cents": {"1500"}}, false)
	if w := request(h, "GET", "/staff/api/records", nil, false); w.Code != 401 {
		t.Fatalf("records without sign-in: %d", w.Code)
	}
	if w := request(h, "GET", "/staff/api/records", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), `"`+id+`"`) {
		t.Fatalf("records: %d %s", w.Code, w.Body)
	}
	closeOrder := func(contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/staff/api/orders/close", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.SetBasicAuth("staff", "test-passcode")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := closeOrder("application/x-www-form-urlencoded", "id="+id); w.Code != 415 {
		t.Fatalf("form close: %d", w.Code)
	}
	if w := closeOrder("application/json", `{"id":"missing"}`); w.Code != 404 || !strings.Contains(w.Body.String(), "bashy storefront orders") {
		t.Fatalf("unknown close: %d %s", w.Code, w.Body)
	}
	if w := closeOrder("application/json", `{"id":"`+id+`"}`); w.Code != 200 || s.records.Orders[0].Receipt.Status != "closed" {
		t.Fatalf("close: %d %s", w.Code, w.Body)
	}
}

func TestBrowserOrderCanBeClosed(t *testing.T) {
	s, err := openShop(testShop, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	if w := request(h, "POST", "/order", url.Values{"name": {"Walk-in"}, "contact": {"w@example.test"}, "qty_planter": {"2"}}, false); w.Code != 200 {
		t.Fatalf("order: %d %s", w.Code, w.Body)
	}
	rec := s.records.Orders[0].Receipt
	if rec == nil || rec.Schema != "dhnt.order/v1" || rec.Status != "open" || rec.Total != 3600 || len(rec.Lines) != 1 || !reservationID.MatchString(rec.ID) {
		t.Fatalf("browser receipt: %+v", rec)
	}
	if w := request(h, "GET", "/staff", nil, true); !strings.Contains(w.Body.String(), "Mark picked up") {
		t.Fatalf("staff cannot close a browser order: %s", w.Body)
	}
	if s.closeOrder(rec.ID) != 200 || s.records.Orders[0].Receipt.Status != "closed" {
		t.Fatal("browser order did not close")
	}
}

func TestBookingAPI(t *testing.T) {
	s, err := openShop(testShop, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	monday := time.Now().AddDate(0, 0, 7)
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, 1)
	}
	form := url.Values{"name": {"Agent"}, "contact": {"a@example.test"}, "date": {monday.Format(time.DateOnly)}}
	for range 2 {
		if w := request(h, "POST", "/api/bookings", form, false); w.Code != 200 || !strings.Contains(w.Body.String(), "Visit booked") {
			t.Fatalf("api booking: %d %s", w.Code, w.Body)
		}
	}
	if len(s.records.Bookings) != 1 {
		t.Fatalf("retry booked twice: %+v", s.records.Bookings)
	}
	form.Set("contact", "A@Example.test")
	var first, again pickupReceipt
	json.Unmarshal(request(h, "POST", "/api/bookings", form, false).Body.Bytes(), &first)
	form.Set("contact", "a@example.test")
	json.Unmarshal(request(h, "POST", "/api/bookings", form, false).Body.Bytes(), &again)
	if first.Schema != "dhnt.order/v1" || first.Kind != "booking" || first.Slot != form.Get("date") || first.ID == "" || first.ID != again.ID {
		t.Fatalf("booking receipts: %+v %+v", first, again)
	}
	for i := 1; i < s.catalog.BookingsPerDay; i++ {
		form.Set("contact", fmt.Sprintf("b%d@example.test", i))
		request(h, "POST", "/api/bookings", form, false)
	}
	form.Set("contact", "late@example.test")
	if w := request(h, "POST", "/api/bookings", form, false); w.Code != 409 {
		t.Fatalf("full day: %d %s", w.Code, w.Body)
	}
	form.Set("date", "2000-01-03")
	if w := request(h, "POST", "/api/bookings", form, false); w.Code != 400 || !strings.Contains(w.Body.String(), "/catalog.json") {
		t.Fatalf("past day: %d %s", w.Code, w.Body)
	}
	if w := request(h, "GET", "/catalog.json", nil, false); !strings.Contains(w.Body.String(), `"booking_url":"/api/bookings"`) || !strings.Contains(w.Body.String(), `"Saturday"`) {
		t.Fatalf("catalog lacks booking tool: %s", w.Body)
	}
}

// TestOrderConfirmationPage: the buyer sees the order, cash at pickup, where and
// when, and a number the seller sees too; the shop's own text stays text.
func TestOrderConfirmationPage(t *testing.T) {
	source := fstest.MapFS{"catalog.json": {Data: []byte(`{"items":[{"id":"jam","name":"Jam <b>& \"honey\"</b>","price_cents":650,"stock":5}],` +
		`"hours":{"Saturday":"9:00<i>12:00"},"pickup_place":"<script>alert(1)</script> Side door","bookings_per_day":1}`)}}
	facets, err := fs.ReadFile(testShop, "facets.json")
	if err != nil {
		t.Fatal(err)
	}
	source["facets.json"] = &fstest.MapFile{Data: facets}
	s, err := openShop(source, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	order := func() string {
		t.Helper()
		w := request(h, "POST", "/order", url.Values{"name": {"Ana"}, "contact": {"a@example.test"}, "qty_jam": {"2"}}, false)
		if w.Code != 200 {
			t.Fatalf("order: %d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	page := order()
	number := s.records.Orders[0].Receipt.Number()
	for _, want := range []string{"2 × Jam &lt;b&gt;&amp; &#34;honey&#34;&lt;/b&gt;", "$13.00", "Pay in cash when you pick up",
		"&lt;script&gt;alert(1)&lt;/script&gt; Side door", "Saturday 9:00&lt;i&gt;12:00", `class="number">` + number + "<"} {
		if !strings.Contains(page, want) {
			t.Errorf("confirmation lacks %q: %s", want, page)
		}
	}
	if staff := request(h, "GET", "/staff", nil, true).Body.String(); len(number) != 8 || !strings.Contains(staff, `class="number">`+number+"<") {
		t.Errorf("staff page lacks the order number %q: %s", number, staff)
	}
	if catalog := request(h, "GET", "/catalog.json", nil, false).Body.String(); !strings.Contains(catalog, "Pay in cash when you pick up.") || strings.Contains(catalog, "Side door") {
		t.Errorf("catalog.json must say cash at pickup and not where: %s", catalog)
	}
}

// TestSecondOrderGetsAnotherNumber: two orders for the same goods by the same
// buyer are two numbers at the door.
func TestSecondOrderGetsAnotherNumber(t *testing.T) {
	s, err := openShop(testShop, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"name": {"Ana"}, "contact": {"a@example.test"}, "qty_planter": {"1"}}
	first := request(s.handler(), "POST", "/order", form, false).Body.String()
	second := request(s.handler(), "POST", "/order", form, false).Body.String()
	a, b := s.records.Orders[0].Receipt.Number(), s.records.Orders[1].Receipt.Number()
	if a == b || !strings.Contains(first, a) || !strings.Contains(second, b) || strings.Contains(second, a) {
		t.Fatalf("order numbers %q and %q: %s", a, b, second)
	}
}

// TestHoursInWeekOrder: the catalog and the order page list the open days from
// Monday to Sunday.
func TestHoursInWeekOrder(t *testing.T) {
	s, err := openShop(testShop, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s.catalog.Hours = map[string]string{"Sunday": "7", "Friday": "5", "Monday": "1", "Saturday": "6", "Wednesday": "3"}
	const want = "<li>Monday 1</li><li>Wednesday 3</li><li>Friday 5</li><li>Saturday 6</li><li>Sunday 7</li>"
	form := url.Values{"name": {"Ana"}, "contact": {"a@example.test"}, "qty_planter": {"1"}}
	for page, w := range map[string]*httptest.ResponseRecorder{
		"catalog": request(s.handler(), "GET", "/", nil, false),
		"order":   request(s.handler(), "POST", "/order", form, false),
	} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s page hours: %s", page, w.Body)
		}
	}
}

// TestPaymentTextWithCheckout: with an online checkout neither the order page
// nor /catalog.json promises cash.
func TestPaymentTextWithCheckout(t *testing.T) {
	t.Setenv("STOREFRONT_CHECKOUT_URL", "https://pay.example.test/shop")
	s, err := openShop(testShop, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"name": {"Ana"}, "contact": {"a@example.test"}, "qty_planter": {"1"}}
	for page, w := range map[string]*httptest.ResponseRecorder{
		"catalog.json": request(s.handler(), "GET", "/catalog.json", nil, false),
		"order":        request(s.handler(), "POST", "/order", form, false),
	} {
		if body := w.Body.String(); !strings.Contains(body, "Payment is handled separately by the shop.") || strings.Contains(body, "in cash") {
			t.Errorf("%s with a checkout: %s", page, body)
		}
	}
}
