package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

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
	s, err := openShop(assets, data, "test-passcode")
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
	reopened, err := openShop(assets, data, "test-passcode")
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
	s, err := openShop(assets, t.TempDir(), "test-passcode")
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
