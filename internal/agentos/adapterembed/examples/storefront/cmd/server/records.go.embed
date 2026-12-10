package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The records API: create, read, update and delete orders and bookings,
// each checked against the caller's facet (facets.json). Create keeps the
// public contracts (form fields, as bashy apps order sends them) and also
// takes the same fields as a JSON object; update and delete take JSON or no
// body, so a browser cannot send them cross-site without a preflight.

func knownKind(w http.ResponseWriter, kind string) bool {
	if !slices.Contains(kinds, kind) {
		http.Error(w, "Unknown kind "+kind+". Use "+strings.Join(kinds, ", ")+".", http.StatusNotFound)
		return false
	}
	return true
}

// bookingID is a booking's receipt id: from the contact and the day.
func bookingID(contact, date string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(contact) + "\n" + date))
	return hex.EncodeToString(sum[:])
}

// bookingView and orderView are records as data for agents: lowercase keys,
// each with its id. Storage keeps the booking and order structs unchanged,
// so data written by earlier versions still loads.
type bookingView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Date    string `json:"date"`
}

type orderView struct {
	ID        string       `json:"id"`
	Status    string       `json:"status"`
	Name      string       `json:"name"`
	Contact   string       `json:"contact"`
	Lines     []pickupLine `json:"lines"`
	Total     int64        `json:"total_cents"`
	CreatedAt string       `json:"created_at"`
}

func viewBooking(b booking) bookingView {
	return bookingView{bookingID(b.Contact, b.Date), b.Name, b.Contact, b.Date}
}

func viewOrder(o order) orderView {
	v := orderView{Name: o.Name, Contact: o.Contact, Lines: []pickupLine{}, Total: o.Total}
	if o.Receipt != nil {
		v.ID, v.Status, v.CreatedAt = o.Receipt.ID, o.Receipt.Status, o.Receipt.CreatedAt
		v.Lines = append(v.Lines, o.Receipt.Lines...)
	}
	return v
}

func (s *shop) listAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := s.allow(w, r, kind, 'r'); !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if kind == "orders" {
		out := []orderView{}
		for _, o := range s.records.Orders {
			out = append(out, viewOrder(o))
		}
		pickupJSON(w, http.StatusOK, out)
		return
	}
	out := []bookingView{}
	for _, b := range s.records.Bookings {
		out = append(out, viewBooking(b))
	}
	pickupJSON(w, http.StatusOK, out)
}

func (s *shop) createAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := s.allow(w, r, kind, 'c'); !ok {
		return
	}
	if r.Header.Get("Content-Type") == "application/json" {
		fields := map[string]any{}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		d := json.NewDecoder(r.Body)
		d.UseNumber()
		if d.Decode(&fields) != nil {
			http.Error(w, `Send a JSON object of the form fields, as in {"name":"...","contact":"...","date":"YYYY-MM-DD"}.`, http.StatusBadRequest)
			return
		}
		r.PostForm = url.Values{}
		for k, v := range fields {
			r.PostForm.Set(k, fmt.Sprint(v))
		}
		r.Body = http.NoBody
	}
	if kind == "orders" {
		s.reservePickup(w, r)
	} else {
		s.bookAPI(w, r)
	}
}

func (s *shop) updateAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := s.allow(w, r, kind, 'u'); !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `Send Content-Type: application/json with a body {"status":"closed"}.`, http.StatusUnsupportedMediaType)
		return
	}
	if kind != "orders" || body.Status != "closed" {
		http.Error(w, `Orders update to {"status":"closed"} when picked up; a booking changes by deleting it and booking again.`, http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	switch s.closeOrder(id) {
	case http.StatusOK:
		pickupJSON(w, http.StatusOK, map[string]string{"id": id, "message": "Reservation closed."})
	case http.StatusNotFound:
		http.Error(w, "No order has id "+id+". Run bashy storefront list orders for current ids.", http.StatusNotFound)
	default:
		http.Error(w, "Could not save. Check the shop data directory and retry.", http.StatusInternalServerError)
	}
}

// deleteAPI cancels an order (its stock returns) or removes a booking.
func (s *shop) deleteAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := s.allow(w, r, kind, 'd'); !ok {
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	next := records{Orders: slices.Clone(s.records.Orders), Bookings: slices.Clone(s.records.Bookings)}
	n := len(next.Orders) + len(next.Bookings)
	if kind == "orders" {
		next.Orders = slices.DeleteFunc(next.Orders, func(o order) bool { return o.Receipt != nil && o.Receipt.ID == id })
	} else {
		next.Bookings = slices.DeleteFunc(next.Bookings, func(b booking) bool { return bookingID(b.Contact, b.Date) == id })
	}
	if n == len(next.Orders)+len(next.Bookings) {
		http.Error(w, "No "+strings.TrimSuffix(kind, "s")+" has id "+id+". Run bashy storefront list "+kind+" for current ids.", http.StatusNotFound)
		return
	}
	if err := s.save(next); err != nil {
		http.Error(w, "Could not save. Check the shop data directory and retry.", http.StatusInternalServerError)
		return
	}
	pickupJSON(w, http.StatusOK, map[string]string{"id": id, "message": "Removed."})
}

// todayRow is one line an app gives the caller's Today: a count, its
// title, and the command that opens the details.
type todayRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
	Next  string `json:"next"`
}

// today is the Today contract (GET /today.json): rows for the caller's
// facet. A dormant facet gets its fallback's rows, never its own.
func (s *shop) today(w http.ResponseWriter, r *http.Request) {
	res := s.blueprint.resolve(s.callerOf(r))
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := []todayRow{}
	if res.can("orders", 'r') {
		open, visits, day := 0, 0, time.Now().Format(time.DateOnly)
		for _, o := range s.records.Orders {
			if o.Receipt != nil && o.Receipt.Status == "open" {
				open++
			}
		}
		for _, b := range s.records.Bookings {
			if b.Date >= day {
				visits++
			}
		}
		rows = append(rows,
			todayRow{ID: "orders", Title: plural(open, "open order", "open orders"), Count: open, Next: "bashy storefront orders"},
			todayRow{ID: "bookings", Title: plural(visits, "upcoming visit", "upcoming visits"), Count: visits, Next: "bashy storefront bookings"})
	} else {
		stocked := 0
		for _, i := range s.inventory() {
			if i.Stock > 0 {
				stocked++
			}
		}
		rows = append(rows, todayRow{ID: "catalog", Title: plural(stocked, "item in stock", "items in stock"), Count: stocked, Next: "bashy storefront catalog"})
	}
	pickupJSON(w, http.StatusOK, map[string]any{"schema": "dhnt.today.app/v1", "app": "storefront", "facet": res.Name, "rows": rows})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
