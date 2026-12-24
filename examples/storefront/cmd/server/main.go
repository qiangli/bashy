package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed catalog.json facets.json pages.html
var assets embed.FS

type item struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Condition string `json:"condition,omitempty"`
	Price     int64  `json:"price_cents"`
	Stock     int    `json:"stock"`
}

type catalog struct {
	Items          []item
	Hours          map[string]string
	BookingsPerDay int    `json:"bookings_per_day"`
	PickupPlace    string `json:"pickup_place"`
}

type line struct {
	Name     string
	Quantity int
	Price    int64
}

type order struct {
	Name, Contact string
	Lines         map[string]line
	Total         int64
	Receipt       *pickupReceipt `json:",omitempty"`
	RequestHash   string         `json:",omitempty"`
}

type booking struct {
	Name, Contact, Date string
}

type records struct {
	Orders   []order
	Bookings []booking
}

type shop struct {
	catalog   catalog
	blueprint blueprint
	formKey   []byte
	file      string
	passcode  string
	mu        sync.Mutex
	records   records
}

type openDay struct{ Day, Hours string }

// week lists the open days from Monday to Sunday.
func week(hours map[string]string) []openDay {
	var days []openDay
	for i := range 7 {
		day := time.Weekday((i + 1) % 7).String()
		if h := hours[day]; h != "" {
			days = append(days, openDay{day, h})
		}
	}
	return days
}

var pages = template.Must(template.New("pages.html").Funcs(template.FuncMap{
	"money": func(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) },
	"week":  week,
}).ParseFS(assets, "pages.html"))

func openShop(source fs.FS, data, passcode string) (*shop, error) {
	s := &shop{file: filepath.Join(data, "storefront.json"), passcode: passcode}
	raw, err := fs.ReadFile(source, "catalog.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.catalog); err != nil {
		return nil, err
	}
	if s.blueprint, err = loadBlueprint(source); err != nil {
		return nil, err
	}
	s.formKey = []byte(passcode)
	if passcode == "" {
		s.formKey = make([]byte, 32)
		if _, err := rand.Read(s.formKey); err != nil {
			return nil, err
		}
	}
	raw, err = os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.records); err != nil {
		return nil, err
	}
	return s, nil
}

// save publishes the replacement only after it reaches the data directory.
func (s *shop) save(next records) error {
	if err := os.MkdirAll(filepath.Dir(s.file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.file), ".storefront-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(next)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), s.file); err != nil {
		return err
	}
	s.records = next
	return nil
}

func (s *shop) inventory() []item {
	items := append([]item(nil), s.catalog.Items...)
	for i := range items {
		for _, order := range s.records.Orders {
			items[i].Stock -= order.Lines[items[i].ID].Quantity
		}
		items[i].Stock = max(0, items[i].Stock)
	}
	return items
}

func (s *shop) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		chosen := chosenOptions(r)
		items, err := s.applyOptions(s.inventory(), chosen)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		type option struct {
			visitorOption
			Chosen bool
		}
		var options []option
		for _, o := range s.blueprint.Options {
			options = append(options, option{o, slices.Contains(chosen, o.ID)})
		}
		render(w, "catalog", struct {
			Items   []item
			Hours   map[string]string
			Options []option
		}{items, s.catalog.Hours, options})
	})
	mux.HandleFunc("POST /order", s.placeOrder)
	mux.HandleFunc("GET /catalog.json", s.publicCatalog)
	mux.HandleFunc("GET /today.json", s.today)
	mux.HandleFunc("GET /book", func(w http.ResponseWriter, r *http.Request) {
		render(w, "book", s.catalog.Hours)
	})
	mux.HandleFunc("POST /book", s.book)
	mux.HandleFunc("GET /staff", s.staff)
	mux.HandleFunc("POST /staff/orders/close", s.closePickup)
	mux.HandleFunc("GET /staff/api/records", s.staffRecords)
	mux.HandleFunc("POST /staff/api/orders/close", s.closePickupAPI)
	// The records API; POST /api/orders and /api/bookings are also the
	// public order and booking contracts (form bodies, as bashy apps order
	// sends them).
	mux.HandleFunc("GET /api/{kind}", s.listAPI)
	mux.HandleFunc("POST /api/{kind}", s.createAPI)
	mux.HandleFunc("PATCH /api/{kind}/{id}", s.updateAPI)
	mux.HandleFunc("DELETE /api/{kind}/{id}", s.deleteAPI)
	mux.HandleFunc("GET /llms.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "# Storefront\n\nCatalog, opening hours and pickup orders at /. Book a visit at /book. Agents can read /catalog.json for terms, stock, hours and the reservation and booking tools.")
	})
	return mux
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		log.Print(err)
	}
}

func contact(w http.ResponseWriter, r *http.Request) (name, contact string) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.ParseForm() == nil {
		name = strings.TrimSpace(r.PostForm.Get("name"))
		contact = strings.TrimSpace(r.PostForm.Get("contact"))
	}
	if name == "" || contact == "" {
		http.Error(w, "Enter a name and contact information.", http.StatusBadRequest)
		return "", ""
	}
	return name, contact
}

func (s *shop) placeOrder(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.allow(w, r, "orders", 'c'); !ok {
		return
	}
	name, contact := contact(w, r)
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Browser orders get a receipt too, so staff can close them from /staff
	// or with bashy storefront close.
	receipt := &pickupReceipt{
		Schema: "dhnt.order/v1", ID: newReservationID(), Kind: "pickup", Status: "open", Currency: "USD",
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	order := order{Name: name, Contact: contact, Lines: make(map[string]line), Receipt: receipt}
	for _, item := range s.inventory() {
		raw := r.PostForm.Get("qty_" + item.ID)
		if raw == "" || raw == "0" {
			continue
		}
		quantity, err := strconv.Atoi(raw)
		if err != nil || quantity < 1 || quantity > item.Stock {
			http.Error(w, "Check the quantity available for "+item.Name+".", http.StatusBadRequest)
			return
		}
		order.Lines[item.ID] = line{item.Name, quantity, item.Price}
		receipt.Lines = append(receipt.Lines, pickupLine{item.ID, item.Name, quantity, item.Price})
		order.Total += int64(quantity) * item.Price
	}
	if len(order.Lines) == 0 {
		http.Error(w, "Add an item to your basket.", http.StatusBadRequest)
		return
	}
	receipt.Total = order.Total
	next := s.records
	next.Orders = append(next.Orders, order)
	if err := s.save(next); err != nil {
		log.Print(err)
		http.Error(w, "Could not save your request.", http.StatusInternalServerError)
		return
	}
	render(w, "ordered", struct {
		*pickupReceipt
		Payment string
		Place   string
		Hours   map[string]string
	}{receipt, payment(), s.catalog.PickupPlace, s.catalog.Hours})
}

func (s *shop) book(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.allow(w, r, "bookings", 'c'); !ok {
		return
	}
	name, contact := contact(w, r)
	if name == "" {
		return
	}
	status, message := s.addBooking(name, contact, r.PostForm.Get("date"), false)
	if status != http.StatusOK {
		http.Error(w, message, status)
		return
	}
	render(w, "confirmation", message)
}

// bookAPI is the agent and CLI route to book a visit. Booking the same day
// again with the same contact returns the existing booking.
func (s *shop) bookAPI(w http.ResponseWriter, r *http.Request) {
	name, contact := contact(w, r)
	if name == "" {
		return
	}
	date := r.PostForm.Get("date")
	status, message := s.addBooking(name, contact, date, true)
	if status != http.StatusOK {
		pickupJSON(w, status, map[string]string{"date": date, "message": message})
		return
	}
	pickupJSON(w, status, bookingReceipt(contact, date, message))
}

// bookingReceipt is the visitor's dhnt.order/v1 receipt for a visit. The id
// comes from the contact and the day, so a retry returns the same receipt.
func bookingReceipt(contact, date, message string) pickupReceipt {
	return pickupReceipt{
		Schema: "dhnt.order/v1", ID: bookingID(contact, date), Kind: "booking", Status: "open",
		CreatedAt: time.Now().UTC().Format(time.RFC3339), Slot: date, Lines: []pickupLine{},
		Currency: "USD", Message: message,
	}
}

// addBooking books a visit. With retrySafe, a booking for the same day and
// contact is returned instead of a second one (agents retry); the browser
// form keeps booking as many visits as the day allows.
func (s *shop) addBooking(name, contact, date string, retrySafe bool) (int, string) {
	day, err := time.Parse(time.DateOnly, date)
	today := time.Now().Format(time.DateOnly)
	if err != nil || date < today || s.catalog.Hours[day.Weekday().String()] == "" {
		return http.StatusBadRequest, "Choose an upcoming day when the shop is open (YYYY-MM-DD). The hours are in /catalog.json."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, booking := range s.records.Bookings {
		if booking.Date != date {
			continue
		}
		if retrySafe && strings.EqualFold(booking.Contact, contact) {
			return http.StatusOK, "Visit booked for " + date + "."
		}
		count++
	}
	if count >= s.catalog.BookingsPerDay {
		return http.StatusConflict, "This day is fully booked. Choose another day."
	}
	next := s.records
	next.Bookings = append(append([]booking(nil), next.Bookings...), booking{name, contact, date})
	if err := s.save(next); err != nil {
		log.Print(err)
		return http.StatusInternalServerError, "Could not save the booking. Try again."
	}
	return http.StatusOK, "Visit booked for " + date + "."
}

// staffAuthorized admits the staff view and its routes for op on orders:
// whoever the blueprint lets (the owner, and an active facet the owner
// granted it). Standalone, the staff passcode makes the owner; without a
// passcode it says how to enable the view.
func (s *shop) staffAuthorized(w http.ResponseWriter, r *http.Request, op byte) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !underConsole() && s.passcode == "" {
		http.Error(w, "Set STOREFRONT_STAFF_PASSCODE before starting the server to enable the staff view, or run the storefront in the bashy console (bashy storefront install).", http.StatusServiceUnavailable)
		return false
	}
	if res := s.blueprint.resolve(s.callerOf(r)); !res.can("orders", op) && !underConsole() {
		w.Header().Set("WWW-Authenticate", `Basic realm="Storefront staff"`)
		http.Error(w, "Staff sign-in required: user staff, password STOREFRONT_STAFF_PASSCODE (bashy storefront --passcode-stdin).", http.StatusUnauthorized)
		return false
	}
	_, ok := s.allow(w, r, "orders", op)
	return ok
}

func (s *shop) staff(w http.ResponseWriter, r *http.Request) {
	if !s.staffAuthorized(w, r, 'r') {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	render(w, "staff", struct {
		records
		CloseToken string
	}{s.records, s.pickupCloseToken()})
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	data := flag.String("data", ".storefront", "directory for orders and bookings")
	dir := flag.String("dir", "", "storefront source directory for site MCP")
	flag.Parse()
	var source fs.FS = assets
	if *dir != "" {
		source = os.DirFS(filepath.Join(*dir, "cmd", "server"))
	}
	s, err := openShop(source, *data, os.Getenv("STOREFRONT_STAFF_PASSCODE"))
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *addr, Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
