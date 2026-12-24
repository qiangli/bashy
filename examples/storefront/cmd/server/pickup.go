package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"
)

type pickupLine struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Price    int64  `json:"price_cents"`
}

type pickupReceipt struct {
	Schema    string       `json:"schema"`
	ID        string       `json:"id"`
	Kind      string       `json:"kind"`
	Status    string       `json:"status"`
	CreatedAt string       `json:"created_at"`
	Slot      string       `json:"slot,omitempty"`
	Lines     []pickupLine `json:"lines"`
	Message   string       `json:"message,omitempty"`
	Currency  string       `json:"currency"`
	Total     int64        `json:"total_cents"`
}

// Number is the short order number the buyer names at pickup: the start of
// the receipt's id, so staff find the same order on /staff and in the CLI.
func (p pickupReceipt) Number() string { return p.ID[:min(8, len(p.ID))] }

// Cost is what the line's items cost together.
func (l pickupLine) Cost() int64 { return int64(l.Quantity) * l.Price }

var reservationID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func newReservationID() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func pickupJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// payment is how a buyer pays, in the one wording the order page and
// /catalog.json share: cash at pickup, unless the shop has an online checkout.
func payment() string {
	if os.Getenv("STOREFRONT_CHECKOUT_URL") != "" {
		return "Payment is handled separately by the shop."
	}
	return "Pay in cash when you pick up."
}

func (s *shop) publicCatalog(w http.ResponseWriter, r *http.Request) {
	res := s.blueprint.resolve(s.callerOf(r))
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.applyOptions(s.inventory(), chosenOptions(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	pickupJSON(w, http.StatusOK, struct {
		Schema      string            `json:"schema"`
		Title       string            `json:"title"`
		Terms       string            `json:"terms"`
		OrderURL    string            `json:"order_url"`
		BookingURL  string            `json:"booking_url"`
		Hours       map[string]string `json:"hours"`
		Currency    string            `json:"currency"`
		Room        string            `json:"room,omitempty"`
		SellerAgent string            `json:"seller_agent,omitempty"`
		Checkout    string            `json:"checkout_url,omitempty"`
		Items       []item            `json:"items"`
		Options     []visitorOption   `json:"options"`
		RecordsURL  string            `json:"records_url"`
		You         map[string]any    `json:"you"`
	}{
		Schema: "dhnt.storefront/v1", Title: "Storefront", Terms: "Reserve for pickup. " + payment(),
		OrderURL: "/api/orders", BookingURL: "/api/bookings", Hours: s.catalog.Hours, Currency: "USD", Room: os.Getenv("STOREFRONT_ROOM"),
		SellerAgent: os.Getenv("STOREFRONT_SELLER_AGENT"), Checkout: os.Getenv("STOREFRONT_CHECKOUT_URL"),
		Items: items, Options: s.blueprint.Options, RecordsURL: "/api/{kind}",
		You: map[string]any{"facet": res.Name, "can": res.Can, "perspective": s.blueprint.perspective(res.Name)},
	})
}

func (s *shop) reservePickup(w http.ResponseWriter, r *http.Request) {
	name, address := contact(w, r)
	if name == "" {
		return
	}
	id := r.PostForm.Get("id")
	total, err := strconv.ParseInt(r.PostForm.Get("max_cents"), 10, 64)
	if !reservationID.MatchString(id) || err != nil || total < 0 {
		http.Error(w, "Provide a reservation ID and approved price in cents. Run bashy apps order --help.", http.StatusBadRequest)
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(r.PostForm.Encode())))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.records.Orders {
		if existing.Receipt == nil || existing.Receipt.ID != id {
			continue
		}
		if existing.RequestHash != hash {
			http.Error(w, "This reservation ID belongs to a different request. Retry the original order.", http.StatusConflict)
			return
		}
		pickupJSON(w, http.StatusOK, existing.Receipt)
		return
	}
	receipt := &pickupReceipt{
		Schema: "dhnt.order/v1", ID: id, Kind: "pickup", Status: "open", Currency: "USD",
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	order := order{Name: name, Contact: address, Lines: make(map[string]line), Receipt: receipt, RequestHash: hash}
	for _, item := range s.inventory() {
		key := "qty_" + item.ID
		if !r.PostForm.Has(key) {
			continue
		}
		n, err := strconv.Atoi(r.PostForm.Get(key))
		if err != nil || n < 1 || n > 1000 || n > item.Stock || item.Price < 0 {
			http.Error(w, "Quantity or price changed. Run bashy apps compare and review the current offer.", http.StatusConflict)
			return
		}
		if item.Price > (total-order.Total)/int64(n) {
			http.Error(w, "The items cost more than max_cents ("+strconv.FormatInt(total, 10)+"). Read GET /catalog.json, get the total approved, and send max_cents equal to it.", http.StatusConflict)
			return
		}
		order.Lines[item.ID] = line{item.Name, n, item.Price}
		receipt.Lines = append(receipt.Lines, pickupLine{item.ID, item.Name, n, item.Price})
		order.Total += int64(n) * item.Price
	}
	if len(receipt.Lines) == 0 || len(r.PostForm) != 4+len(receipt.Lines) || total != order.Total {
		http.Error(w, "Items or price do not match the reviewed order. Run bashy apps compare and request a new quote.", http.StatusConflict)
		return
	}
	receipt.Total = order.Total
	next := s.records
	next.Orders = append(next.Orders, order)
	if err := s.save(next); err != nil {
		http.Error(w, "Could not save the reservation. Check the shop data directory and retry the same order.", http.StatusInternalServerError)
		return
	}
	pickupJSON(w, http.StatusCreated, receipt)
}

// The staff form token prevents cross-origin pages from closing reservations
// using the browser's cached Basic Auth credentials.
func (s *shop) pickupCloseToken() string {
	mac := hmac.New(sha256.New, s.formKey)
	mac.Write([]byte("storefront:close-pickup"))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func (s *shop) closePickup(w http.ResponseWriter, r *http.Request) {
	if !s.staffAuthorized(w, r, 'u') {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !hmac.Equal([]byte(r.PostForm.Get("token")), []byte(s.pickupCloseToken())) {
		http.Error(w, "Invalid staff form. Reload /staff and try again.", http.StatusForbidden)
		return
	}
	switch s.closeOrder(r.PostForm.Get("id")) {
	case http.StatusOK:
		// Relative, so it stays under the console's mount of the app.
		w.Header().Set("Location", "../../staff")
		w.WriteHeader(http.StatusSeeOther)
	case http.StatusNotFound:
		http.Error(w, "Reservation ID was not found. Reload /staff for current reservations.", http.StatusNotFound)
	default:
		http.Error(w, "Could not close the reservation. Check the shop data directory and retry from /staff.", http.StatusInternalServerError)
	}
}

// staffRecords gives the staff CLI the shop's orders and bookings.
func (s *shop) staffRecords(w http.ResponseWriter, r *http.Request) {
	if !s.staffAuthorized(w, r, 'r') {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pickupJSON(w, http.StatusOK, s.records)
}

// closePickupAPI is the staff CLI route to mark a reservation picked up. It
// takes a JSON body: a browser cannot send one cross-site without a preflight
// this server never answers, so cached Basic Auth credentials cannot be
// replayed.
func (s *shop) closePickupAPI(w http.ResponseWriter, r *http.Request) {
	if !s.staffAuthorized(w, r, 'u') {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `Send Content-Type: application/json and a body {"id":"RESERVATION-ID"}, as bashy storefront close ID does.`, http.StatusUnsupportedMediaType)
		return
	}
	status := s.closeOrder(body.ID)
	message := map[int]string{
		http.StatusOK:       "Reservation closed.",
		http.StatusNotFound: "Reservation ID was not found. Run bashy storefront orders for current reservations.",
	}[status]
	if message == "" {
		message = "Could not close the reservation. Check the shop data directory and retry."
	}
	pickupJSON(w, status, map[string]string{"id": body.ID, "message": message})
}

func (s *shop) closeOrder(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.records
	next.Orders = append([]order(nil), s.records.Orders...)
	for i, order := range next.Orders {
		if order.Receipt == nil || order.Receipt.ID != id {
			continue
		}
		receipt := *order.Receipt
		receipt.Status = "closed"
		next.Orders[i].Receipt = &receipt
		if err := s.save(next); err != nil {
			return http.StatusInternalServerError
		}
		return http.StatusOK
	}
	return http.StatusNotFound
}
