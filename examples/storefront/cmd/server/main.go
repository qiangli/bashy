package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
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

//go:embed catalog.json pages.html
var assets embed.FS

const (
	orderSchema   = "dhnt.order/v1"
	catalogSchema = "dhnt.catalog/v1"
	shopModule    = "github.com/qiangli/bashy/examples/storefront"
	defaultTerms  = "Pickup order; no online payment required. Check opening hours before pickup."
)

type item struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Condition string `json:"condition,omitempty"`
	Price     int64  `json:"price_cents"`
	Stock     int    `json:"stock"`
}

type catalog struct {
	Shop           string            `json:"shop,omitempty"`
	Currency       string            `json:"currency,omitempty"`
	Terms          string            `json:"terms,omitempty"`
	SellerAgent    string            `json:"seller_agent,omitempty"`
	Room           string            `json:"room,omitempty"`
	CheckoutURL    string            `json:"checkout_url,omitempty"`
	Items          []item            `json:"items"`
	Hours          map[string]string `json:"hours"`
	BookingsPerDay int               `json:"bookings_per_day"`
}

type line struct {
	Name     string
	Quantity int
	Price    int64
}

type order struct {
	ID            string `json:"id,omitempty"`
	Name, Contact string
	Lines         map[string]line
	Total         int64
}

type orderBuyer struct {
	Name    string `json:"name"`
	Contact string `json:"contact"`
}

type orderLine struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Quantity   int    `json:"quantity"`
	PriceCents int64  `json:"price_cents"`
}

type orderRecord struct {
	Schema      string      `json:"schema"`
	ID          string      `json:"id"`
	Shop        string      `json:"shop"`
	ShopURL     string      `json:"shop_url,omitempty"`
	SellerAgent string      `json:"seller_agent,omitempty"`
	Room        string      `json:"room,omitempty"`
	CheckoutURL string      `json:"checkout_url,omitempty"`
	Group       string      `json:"group,omitempty"`
	Kind        string      `json:"kind"`
	Status      string      `json:"status"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
	ClosedAt    string      `json:"closed_at,omitempty"`
	ApprovalID  string      `json:"approval_id,omitempty"`
	Buyer       orderBuyer  `json:"buyer"`
	Lines       []orderLine `json:"lines"`
	Currency    string      `json:"currency"`
	TotalCents  int64       `json:"total_cents"`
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
	file      string
	ordersDir string
	passcode  string
	now       func() time.Time
	mu        sync.Mutex
	records   records
}

var pages = template.Must(template.New("pages.html").Funcs(template.FuncMap{
	"money": func(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) },
}).ParseFS(assets, "pages.html"))

func openShop(source fs.FS, data, passcode string) (*shop, error) {
	s := &shop{file: filepath.Join(data, "storefront.json"), passcode: passcode, now: time.Now}
	raw, err := fs.ReadFile(source, "catalog.json")
	if err != nil {
		return nil, fmt.Errorf("read catalog.json: %w. Check cmd/server/catalog.json", err)
	}
	if err := json.Unmarshal(raw, &s.catalog); err != nil {
		return nil, fmt.Errorf("parse catalog.json: %w. Fix the JSON in cmd/server/catalog.json", err)
	}
	raw, err = os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w. Check permissions on the -data directory", s.file, err)
	}
	if err := json.Unmarshal(raw, &s.records); err != nil {
		return nil, fmt.Errorf("parse %s: %w. Fix or move the corrupt storefront.json file", s.file, err)
	}
	return s, nil
}

func (s *shop) shopName() string {
	if strings.TrimSpace(s.catalog.Shop) != "" {
		return strings.TrimSpace(s.catalog.Shop)
	}
	return "Storefront"
}

func (s *shop) currency() string {
	if strings.TrimSpace(s.catalog.Currency) != "" {
		return strings.ToUpper(strings.TrimSpace(s.catalog.Currency))
	}
	return "USD"
}

func (s *shop) terms() string {
	if strings.TrimSpace(s.catalog.Terms) != "" {
		return strings.TrimSpace(s.catalog.Terms)
	}
	return defaultTerms
}

func (s *shop) sellerAgent() string {
	if strings.TrimSpace(s.catalog.SellerAgent) != "" {
		return strings.TrimSpace(s.catalog.SellerAgent)
	}
	return strings.TrimSpace(os.Getenv("STOREFRONT_SELLER_AGENT"))
}

func writeJSONAtomic(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".order-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	writeErr := enc.Encode(value)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func newOrderID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		sum := sha256.Sum256([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
		return "ord-" + hex.EncodeToString(sum[:4])
	}
	return "ord-" + hex.EncodeToString(b[:])
}

// save publishes the replacement only after it reaches the data directory.
func (s *shop) save(next records, rec *orderRecord) error {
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
	if rec != nil {
		localOrders := filepath.Join(filepath.Dir(s.file), "orders")
		if err := writeJSONAtomic(filepath.Join(localOrders, rec.ID+".json"), rec); err != nil {
			return err
		}
		if s.ordersDir != "" && filepath.Clean(s.ordersDir) != filepath.Clean(localOrders) {
			if err := writeJSONAtomic(filepath.Join(s.ordersDir, rec.ID+".json"), rec); err != nil {
				return err
			}
		}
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

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" || strings.ContainsAny(host, " \t\r\n/") {
		host = "127.0.0.1:8090"
	}
	return scheme + "://" + host
}

func (s *shop) skillDoc() string {
	return fmt.Sprintf("---\nname: storefront\ndescription: Browse %s catalog, opening hours, terms, and place pickup orders returning %s records.\n---\n# %s\n\n- Catalog and terms: `GET /catalog.json` (`%s`)\n- Place a pickup order: `POST /orders` with JSON `{\"buyer\":{\"name\":\"...\",\"contact\":\"...\"},\"lines\":[{\"id\":\"ITEM_ID\",\"quantity\":1}],\"approval_id\":\"...\"}` returning `%s`.\n- Terms: %s\n",
		s.shopName(), orderSchema, s.shopName(), catalogSchema, orderSchema, s.terms())
}

func (s *shop) setShapedHeader(w http.ResponseWriter) {
	w.Header().Set("Bashy-Shaped", "module="+shopModule+", agents.txt=/agents.txt, skill=/skill.md, mcp=/mcp, shape=/")
}

func (s *shop) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		s.setShapedHeader(w)
		s.mu.Lock()
		defer s.mu.Unlock()
		render(w, "catalog", struct {
			Items []item
			Hours map[string]string
		}{s.inventory(), s.catalog.Hours})
	})
	mux.HandleFunc("GET /catalog.json", s.serveCatalogJSON)
	mux.HandleFunc("GET /agents.txt", s.serveAgentsTxt)
	mux.HandleFunc("GET /skill.md", func(w http.ResponseWriter, _ *http.Request) {
		s.setShapedHeader(w)
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprint(w, s.skillDoc())
	})
	mux.HandleFunc("GET /.well-known/agent-skills/index.json", func(w http.ResponseWriter, _ *http.Request) {
		s.setShapedHeader(w)
		doc := s.skillDoc()
		sum := sha256.Sum256([]byte(doc))
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": "0.2.0",
			"skills": []map[string]string{{
				"name":   "storefront",
				"type":   "skill-md",
				"url":    "/skill.md",
				"sha256": hex.EncodeToString(sum[:]),
			}},
		})
	})
	mux.HandleFunc("POST /order", s.placeOrder)
	mux.HandleFunc("POST /orders", s.placeOrderJSON)
	mux.HandleFunc("GET /book", func(w http.ResponseWriter, r *http.Request) {
		s.setShapedHeader(w)
		render(w, "book", s.catalog.Hours)
	})
	mux.HandleFunc("POST /book", s.book)
	mux.HandleFunc("GET /staff", s.staff)
	mux.HandleFunc("GET /llms.txt", func(w http.ResponseWriter, r *http.Request) {
		s.setShapedHeader(w)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "# %s\n\nCatalog, opening hours and pickup orders at /. Book a visit at /book.\nCatalog JSON and terms at /catalog.json. Order API at POST /orders (%s).\n", s.shopName(), orderSchema)
	})
	return mux
}

func (s *shop) serveAgentsTxt(w http.ResponseWriter, r *http.Request) {
	s.setShapedHeader(w)
	origin := requestOrigin(r)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "site: %s/\ntitle: %s\nmodule: %s\nindex: /llms.txt\njson: /catalog.json\nskill: /skill.md\nskills_index: /.well-known/agent-skills/index.json\nmcp: /mcp\nshape: /\nbashy: bashy site attach %s\n\n## For agents {#agents}\nAgent-ready storefront (%s). Terms: %s\nRead live catalog and stock from GET %s/catalog.json (%s).\nPlace a pickup order with POST %s/orders returning %s, or run: bashy apps order --shop %s --item ID --qty 1\nbashy: bashy site attach %s\n",
		origin, s.shopName(), shopModule, origin, s.shopName(), s.terms(), origin, catalogSchema, origin, orderSchema, origin, origin)
}

func (s *shop) serveCatalogJSON(w http.ResponseWriter, r *http.Request) {
	s.setShapedHeader(w)
	s.mu.Lock()
	items := s.inventory()
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"schema":           catalogSchema,
		"shop":             s.shopName(),
		"shop_url":         requestOrigin(r),
		"currency":         s.currency(),
		"terms":            s.terms(),
		"order_endpoint":   "/orders",
		"seller_agent":     s.sellerAgent(),
		"room":             strings.TrimSpace(s.catalog.Room),
		"checkout_url":     strings.TrimSpace(s.catalog.CheckoutURL),
		"items":            items,
		"hours":            s.catalog.Hours,
		"bookings_per_day": s.catalog.BookingsPerDay,
	})
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		log.Print(err)
	}
}

func writeJSONError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func contact(w http.ResponseWriter, r *http.Request) (name, contact string) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.ParseForm() == nil {
		name = strings.TrimSpace(r.PostForm.Get("name"))
		contact = strings.TrimSpace(r.PostForm.Get("contact"))
	}
	if name == "" || contact == "" {
		http.Error(w, "Enter a name and contact information, then submit the form again.", http.StatusBadRequest)
		return "", ""
	}
	return name, contact
}

func (s *shop) buildOrderRecord(origin, name, contactInfo, approvalID, group string, quantities map[string]int) (order, orderRecord, int, string) {
	id := newOrderID()
	stored := order{ID: id, Name: name, Contact: contactInfo, Lines: make(map[string]line)}
	inv := s.inventory()
	byID := make(map[string]item, len(inv))
	for _, it := range inv {
		byID[it.ID] = it
	}
	ids := make([]string, 0, len(quantities))
	for itemID := range quantities {
		ids = append(ids, itemID)
	}
	slices.Sort(ids)
	var lines []orderLine
	for _, itemID := range ids {
		qty := quantities[itemID]
		if qty == 0 {
			continue
		}
		it, ok := byID[itemID]
		if !ok {
			return order{}, orderRecord{}, http.StatusBadRequest, fmt.Sprintf("unknown item %q. Read GET /catalog.json for valid item IDs.", itemID)
		}
		if qty < 1 || qty > it.Stock {
			return order{}, orderRecord{}, http.StatusBadRequest, fmt.Sprintf("Check the quantity available for %s (%d in stock). Read GET /catalog.json and adjust quantity.", it.Name, it.Stock)
		}
		stored.Lines[it.ID] = line{it.Name, qty, it.Price}
		stored.Total += int64(qty) * it.Price
		lines = append(lines, orderLine{ID: it.ID, Name: it.Name, Quantity: qty, PriceCents: it.Price})
	}
	if len(lines) == 0 {
		return order{}, orderRecord{}, http.StatusBadRequest, "Add an item to your basket. Include at least one line with quantity >= 1 from GET /catalog.json."
	}
	at := s.now().UTC().Format(time.RFC3339)
	rec := orderRecord{
		Schema:      orderSchema,
		ID:          id,
		Shop:        s.shopName(),
		ShopURL:     origin,
		SellerAgent: s.sellerAgent(),
		Room:        strings.TrimSpace(s.catalog.Room),
		CheckoutURL: strings.TrimSpace(s.catalog.CheckoutURL),
		Group:       strings.TrimSpace(group),
		Kind:        "pickup",
		Status:      "open",
		CreatedAt:   at,
		UpdatedAt:   at,
		ApprovalID:  strings.TrimSpace(approvalID),
		Buyer:       orderBuyer{Name: name, Contact: contactInfo},
		Lines:       lines,
		Currency:    s.currency(),
		TotalCents:  stored.Total,
	}
	return stored, rec, 0, ""
}

func (s *shop) placeOrder(w http.ResponseWriter, r *http.Request) {
	name, contactInfo := contact(w, r)
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	quantities := make(map[string]int)
	for _, it := range s.inventory() {
		raw := r.PostForm.Get("qty_" + it.ID)
		if raw == "" || raw == "0" {
			continue
		}
		quantity, err := strconv.Atoi(raw)
		if err != nil || quantity < 1 || quantity > it.Stock {
			http.Error(w, "Check the quantity available for "+it.Name+" at GET / and retry.", http.StatusBadRequest)
			return
		}
		quantities[it.ID] = quantity
	}
	stored, rec, code, msg := s.buildOrderRecord(requestOrigin(r), name, contactInfo, "", "", quantities)
	if code != 0 {
		http.Error(w, msg, code)
		return
	}
	next := s.records
	next.Orders = append(next.Orders, stored)
	s.confirm(w, next, &rec, "Pickup order placed.")
}

func (s *shop) placeOrderJSON(w http.ResponseWriter, r *http.Request) {
	s.setShapedHeader(w)
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var req struct {
		Buyer      orderBuyer `json:"buyer"`
		Lines      []struct {
			ID       string `json:"id"`
			Quantity int    `json:"quantity"`
		} `json:"lines"`
		ApprovalID string `json:"approval_id"`
		Group      string `json:"group"`
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid order JSON: %v. Send {\"buyer\":{\"name\":\"...\",\"contact\":\"...\"},\"lines\":[{\"id\":\"ITEM\",\"quantity\":1}]} to POST /orders.", err))
		return
	}
	name := strings.TrimSpace(req.Buyer.Name)
	contactInfo := strings.TrimSpace(req.Buyer.Contact)
	if name == "" || contactInfo == "" {
		writeJSONError(w, http.StatusBadRequest, "buyer.name and buyer.contact are required. Supply both fields and retry POST /orders.")
		return
	}
	if len(req.Lines) == 0 {
		writeJSONError(w, http.StatusBadRequest, "order lines are empty. Read GET /catalog.json and include at least one line with quantity >= 1.")
		return
	}
	quantities := make(map[string]int, len(req.Lines))
	for _, l := range req.Lines {
		id := strings.TrimSpace(l.ID)
		if id == "" || l.Quantity < 1 {
			writeJSONError(w, http.StatusBadRequest, "each order line requires a non-empty id and quantity >= 1. Check GET /catalog.json and retry POST /orders.")
			return
		}
		quantities[id] += l.Quantity
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, rec, code, msg := s.buildOrderRecord(requestOrigin(r), name, contactInfo, req.ApprovalID, req.Group, quantities)
	if code != 0 {
		writeJSONError(w, code, msg)
		return
	}
	next := s.records
	next.Orders = append(next.Orders, stored)
	if err := s.save(next, &rec); err != nil {
		log.Print(err)
		writeJSONError(w, http.StatusInternalServerError, "could not save the order record. Check disk space and permissions on the storefront -data directory.")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(rec)
}

func (s *shop) book(w http.ResponseWriter, r *http.Request) {
	name, contact := contact(w, r)
	if name == "" {
		return
	}
	date := r.PostForm.Get("date")
	day, err := time.Parse(time.DateOnly, date)
	today := time.Now().Format(time.DateOnly)
	if err != nil || date < today || s.catalog.Hours[day.Weekday().String()] == "" {
		http.Error(w, "Choose an upcoming day when the shop is open at GET /book.", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, booking := range s.records.Bookings {
		if booking.Date == date {
			count++
		}
	}
	if count >= s.catalog.BookingsPerDay {
		http.Error(w, "This day is fully booked. Choose another open day at GET /book.", http.StatusConflict)
		return
	}
	next := s.records
	next.Bookings = append(next.Bookings, booking{name, contact, date})
	s.confirm(w, next, nil, "Visit booked for "+date+".")
}

func (s *shop) confirm(w http.ResponseWriter, next records, rec *orderRecord, message string) {
	if err := s.save(next, rec); err != nil {
		log.Print(err)
		http.Error(w, "Could not save your request. Check the storefront -data directory and retry.", http.StatusInternalServerError)
		return
	}
	render(w, "confirmation", message)
}

func (s *shop) staff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.passcode == "" {
		http.Error(w, "Set STOREFRONT_STAFF_PASSCODE to enable the staff view.", http.StatusServiceUnavailable)
		return
	}
	user, password, _ := r.BasicAuth()
	actual, expected := sha256.Sum256([]byte(password)), sha256.Sum256([]byte(s.passcode))
	if user != "staff" || subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="Storefront staff"`)
		http.Error(w, "Staff sign-in required. Supply basic auth user staff and STOREFRONT_STAFF_PASSCODE.", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	render(w, "staff", s.records)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	data := flag.String("data", ".storefront", "directory for orders and bookings")
	dir := flag.String("dir", "", "storefront source directory for site MCP")
	orders := flag.String("orders", "", "directory for dhnt.order/v1 records (default $BASHY_HOME/apps/orders when BASHY_HOME is set)")
	flag.Parse()
	var source fs.FS = assets
	if *dir != "" {
		source = os.DirFS(filepath.Join(*dir, "cmd", "server"))
	}
	s, err := openShop(source, *data, os.Getenv("STOREFRONT_STAFF_PASSCODE"))
	if err != nil {
		log.Fatal(err)
	}
	if *orders != "" {
		s.ordersDir = *orders
	} else if home := os.Getenv("BASHY_HOME"); home != "" {
		s.ordersDir = filepath.Join(home, "apps", "orders")
	}
	server := &http.Server{Addr: *addr, Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
