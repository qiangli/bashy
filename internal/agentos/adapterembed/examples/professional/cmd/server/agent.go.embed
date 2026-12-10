package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type receiptLine struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Quantity int    `json:"quantity"`
	Price    int64  `json:"price_cents"`
}

// receipt is a dhnt.order/v1 receipt, the schema the storefront and artisan
// starters return, with kind "booking" (and its slot) or "inquiry". Status
// moves from open to confirmed, declined or done.
type receipt struct {
	Schema    string        `json:"schema"`
	ID        string        `json:"id"`
	Kind      string        `json:"kind"`
	Status    string        `json:"status"`
	CreatedAt string        `json:"created_at"`
	Slot      string        `json:"slot,omitempty"`
	Lines     []receiptLine `json:"lines"`
	Currency  string        `json:"currency"`
	Total     int64         `json:"total_cents"`
}

var requestID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// publicProfile is what an agent reads first: who the professional is, what
// they have done, what they offer at what rate, when they are free, the
// terms, and the tools to book or inquire.
func (p *practice) publicProfile(w http.ResponseWriter, r *http.Request) {
	res := p.blueprint.resolve(p.callerOf(r))
	services, err := p.applyOptions(p.data.Services, chosenOptions(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	writeJSON(w, http.StatusOK, struct {
		Schema       string            `json:"schema"`
		Professional profile           `json:"professional"`
		Credentials  []credential      `json:"credentials"`
		Work         []caseStudy       `json:"work"`
		Services     []service         `json:"services"`
		Hours        map[string]string `json:"hours"`
		SlotMinutes  int               `json:"slot_minutes"`
		OpenSlots    []string          `json:"open_slots"`
		Terms        string            `json:"terms"`
		Currency     string            `json:"currency"`
		BookingURL   string            `json:"booking_url"`
		InquiryURL   string            `json:"inquiry_url"`
		Room         string            `json:"room,omitempty"`
		Agent        string            `json:"professional_agent,omitempty"`
		Checkout     string            `json:"checkout_url,omitempty"`
		RecordsURL   string            `json:"records_url"`
		Options      []visitorOption   `json:"options"`
		You          map[string]any    `json:"you"`
	}{
		Schema: "dhnt.professional/v1", Professional: p.data.Professional, Credentials: p.data.Credentials,
		Work: p.data.Work, Services: services, Hours: p.data.Hours, SlotMinutes: p.data.SlotMinutes,
		OpenSlots: p.openSlots(),
		Terms:     "A booking holds the slot until the professional confirms or declines it. Inquiries get a scope and a quote. Payment is arranged directly.",
		Currency:  "USD", BookingURL: "/api/bookings", InquiryURL: "/api/inquiries",
		Room: os.Getenv("PRO_ROOM"), Agent: os.Getenv("PRO_AGENT"), Checkout: os.Getenv("PRO_CHECKOUT_URL"),
		RecordsURL: "/api/{kind}", Options: p.blueprint.Options,
		You: map[string]any{"facet": res.Name, "can": res.Can, "perspective": p.blueprint.perspective(res.Name)},
	})
}

// api is the agent booking and inquiry tool, on the storefront's retry
// contract: a 64-hex id reused on retry returns the same receipt. A booking
// takes id, name, contact, service, date, time and max_cents (the approved
// rate), and an optional brief; an inquiry takes id, name, contact, service
// and brief.
func (p *practice) api(w http.ResponseWriter, r *http.Request, kind string) {
	name, address := contact(w, r)
	if name == "" {
		return
	}
	f := r.PostForm
	id := f.Get("id")
	fields := 5
	if kind == "booking" {
		fields = 7
		if f.Has("brief") {
			fields++
		}
	}
	if !requestID.MatchString(id) || len(f) != fields {
		usage := "id (64 lowercase hex characters, reused on retry), name, contact, service, date (YYYY-MM-DD), time (HH:MM), max_cents and an optional brief"
		if kind == "inquiry" {
			usage = "id (64 lowercase hex characters, reused on retry), name, contact, service and brief"
		}
		http.Error(w, "Send exactly "+usage+". Read GET /pro.json for services and open slots.", http.StatusBadRequest)
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(kind+"\x00"+f.Encode())))
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, existing := range p.records.Requests {
		if existing.Receipt.ID != id {
			continue
		}
		if existing.RequestHash != hash {
			http.Error(w, "This id belongs to a different request. Retry the original request, or send a new id.", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, existing.Receipt)
		return
	}
	req, status, msg := p.newRequest(kind, id, name, address, f.Get("service"), f.Get("date"), f.Get("time"), f.Get("brief"))
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	if kind == "booking" {
		max, err := strconv.ParseInt(f.Get("max_cents"), 10, 64)
		if err != nil || req.Receipt.Total > max {
			http.Error(w, "The rate is above max_cents. Read GET /pro.json and review the current rate.", http.StatusConflict)
			return
		}
	}
	req.RequestHash = hash
	if err := p.add(req); err != nil {
		http.Error(w, "Could not save the request. Check the professional's data directory and retry with the same id.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, req.Receipt)
}

// recordsAPI gives the owner's CLI the bookings and inquiries.
func (p *practice) recordsAPI(w http.ResponseWriter, r *http.Request) {
	if !p.officeAllowed(w, r, "bookings", 'r') {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	writeJSON(w, http.StatusOK, p.records)
}

// The office form token prevents cross-origin pages from changing requests
// using the browser's cached Basic Auth credentials.
func (p *practice) statusToken() string {
	mac := hmac.New(sha256.New, p.formKey)
	mac.Write([]byte("professional:request-status"))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func (p *practice) statusForm(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	parseErr := r.ParseForm()
	if !p.officeAllowed(w, r, p.kindOf(r.PostForm.Get("id")), 'u') {
		return
	}
	if parseErr != nil || !hmac.Equal([]byte(r.PostForm.Get("token")), []byte(p.statusToken())) {
		http.Error(w, "Invalid office form. Reload /office and try again.", http.StatusForbidden)
		return
	}
	if status, msg := p.setStatus(r.PostForm.Get("id"), r.PostForm.Get("status")); status != http.StatusOK {
		http.Error(w, msg+" Reload /office for current requests.", status)
		return
	}
	// Relative, so the redirect stays under the console's mount.
	w.Header().Set("Location", "../../office")
	w.WriteHeader(http.StatusSeeOther)
}

// statusAPI is the owner's CLI route to confirm, decline or complete a
// request. It takes a JSON body: a browser cannot send one cross-site without
// a preflight this server never answers, so cached Basic Auth credentials
// cannot be replayed.
func (p *practice) statusAPI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `Send Content-Type: application/json and a body {"id":"REQUEST-ID","status":"confirmed|declined|done"}, as bashy professional confirm ID does.`, http.StatusUnsupportedMediaType)
		return
	}
	if !p.officeAllowed(w, r, p.kindOf(body.ID), 'u') {
		return
	}
	status, msg := p.setStatus(body.ID, body.Status)
	writeJSON(w, status, map[string]string{"id": body.ID, "status": body.Status, "message": msg})
}

func (p *practice) setStatus(id, status string) (int, string) {
	if status != "confirmed" && status != "declined" && status != "done" {
		return http.StatusBadRequest, "Set the status to confirmed, declined or done."
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.records
	next.Requests = append([]request(nil), p.records.Requests...)
	for i, req := range next.Requests {
		if req.Receipt.ID != id {
			continue
		}
		if req.Receipt.Status != "open" && req.Receipt.Status != "confirmed" {
			return http.StatusConflict, "This request is already " + req.Receipt.Status + "."
		}
		rec := *req.Receipt
		rec.Status = status
		next.Requests[i].Receipt = &rec
		if err := p.save(next); err != nil {
			return http.StatusInternalServerError, "Could not update the request. Check the professional's data directory and retry."
		}
		return http.StatusOK, "Request " + status + "."
	}
	return http.StatusNotFound, "Request id was not found. Run bashy professional requests for current ids."
}

// recordKind is the records API kind of a receipt kind (booking, inquiry).
func recordKind(receiptKind string) string {
	if receiptKind == "booking" {
		return "bookings"
	}
	return "inquiries"
}

// receiptKind is the receipt kind of a records API kind.
func receiptKind(kind string) string {
	if kind == "bookings" {
		return "booking"
	}
	return "inquiry"
}

// kindOf is the records API kind of request id; an unknown id counts as a
// booking, so the check still runs and the lookup then says it is unknown.
func (p *practice) kindOf(id string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, req := range p.records.Requests {
		if req.Receipt.ID == id {
			return recordKind(req.Receipt.Kind)
		}
	}
	return "bookings"
}

// The records API: create, read, update and delete bookings and inquiries,
// each checked against the caller's facet (facets.json). JSON writes cannot
// be sent cross-site by a browser without a preflight; a form-encoded POST
// is the public booking and inquiry tool (api above).

func knownKind(w http.ResponseWriter, kind string) bool {
	if !slices.Contains(kinds, kind) {
		http.Error(w, "Unknown kind "+kind+". Use "+strings.Join(kinds, ", ")+".", http.StatusNotFound)
		return false
	}
	return true
}

type recordOp struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Contact  string `json:"contact"`
	Service  string `json:"service"`
	Date     string `json:"date"`
	Time     string `json:"time"`
	Brief    string `json:"brief"`
	MaxCents *int64 `json:"max_cents"`
	Status   string `json:"status"`
}

func readOp(w http.ResponseWriter, r *http.Request) (recordOp, bool) {
	var o recordOp
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&o) != nil {
		http.Error(w, "Send Content-Type: application/json with a JSON object body, as bashy professional does.", http.StatusUnsupportedMediaType)
		return o, false
	}
	return o, true
}

func (p *practice) listAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := p.allow(w, r, kind, 'r'); !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []requestView{}
	for _, req := range p.records.Requests {
		if req.Receipt.Kind == receiptKind(kind) {
			out = append(out, viewRequest(req))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// createAPI takes a JSON booking or inquiry (id optional; reusing one on
// retry returns the same receipt); a form-encoded POST is the public tool.
func (p *practice) createAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := p.allow(w, r, kind, 'c'); !ok {
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		p.api(w, r, receiptKind(kind))
		return
	}
	o, ok := readOp(w, r)
	if !ok {
		return
	}
	if o.ID == "" {
		o.ID = newID()
	}
	if !requestID.MatchString(o.ID) || strings.TrimSpace(o.Name) == "" || strings.TrimSpace(o.Contact) == "" {
		http.Error(w, "Give name, contact and service (bookings also date, time and optionally max_cents; inquiries a brief), and optionally an id of 64 lowercase hex characters.", http.StatusBadRequest)
		return
	}
	raw, _ := json.Marshal(o)
	hash := fmt.Sprintf("%x", sha256.Sum256(append([]byte(kind+"\x00"), raw...)))
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, existing := range p.records.Requests {
		if existing.Receipt.ID == o.ID {
			if existing.RequestHash != hash {
				http.Error(w, "This id belongs to a different request. Retry the original request, or send a new id.", http.StatusConflict)
				return
			}
			writeJSON(w, http.StatusOK, existing.Receipt)
			return
		}
	}
	req, status, msg := p.newRequest(receiptKind(kind), o.ID, strings.TrimSpace(o.Name), strings.TrimSpace(o.Contact), o.Service, o.Date, o.Time, strings.TrimSpace(o.Brief))
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	if o.MaxCents != nil && req.Receipt.Total > *o.MaxCents {
		http.Error(w, "The rate is above max_cents. Read GET /pro.json and review the current rate.", http.StatusConflict)
		return
	}
	req.RequestHash = hash
	if err := p.add(req); err != nil {
		http.Error(w, "Could not save the request. Check the professional's data directory and retry with the same id.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, req.Receipt)
}

// requestView is a booking or inquiry as data for agents: lowercase keys,
// with its id, kind, status, slot and lines from the receipt. Storage keeps
// the request struct unchanged, so data written by earlier versions loads.
type requestView struct {
	ID        string        `json:"id"`
	Kind      string        `json:"kind"`
	Status    string        `json:"status"`
	Slot      string        `json:"slot"`
	Name      string        `json:"name"`
	Contact   string        `json:"contact"`
	Brief     string        `json:"brief"`
	Lines     []receiptLine `json:"lines"`
	Total     int64         `json:"total_cents"`
	CreatedAt string        `json:"created_at"`
}

func viewRequest(r request) requestView {
	return requestView{ID: r.Receipt.ID, Kind: r.Receipt.Kind, Status: r.Receipt.Status, Slot: r.Receipt.Slot,
		Name: r.Name, Contact: r.Contact, Brief: r.Brief, Lines: append([]receiptLine{}, r.Receipt.Lines...),
		Total: r.Receipt.Total, CreatedAt: r.Receipt.CreatedAt}
}

// setBrief replaces a request's brief.
func (p *practice) setBrief(id, brief string) (int, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.records
	next.Requests = append([]request(nil), p.records.Requests...)
	for i, req := range next.Requests {
		if req.Receipt.ID != id {
			continue
		}
		next.Requests[i].Brief = strings.TrimSpace(brief)
		if err := p.save(next); err != nil {
			return http.StatusInternalServerError, "Could not update the request. Check the professional's data directory and retry."
		}
		return http.StatusOK, "Request updated."
	}
	return http.StatusNotFound, "Request id was not found. Run bashy professional requests for current ids."
}

// updateAPI moves a request on with {"status":"confirmed|declined|done"}
// and replaces its brief with {"brief":"..."}; either or both.
func (p *practice) updateAPI(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := p.allow(w, r, kind, 'u'); !ok {
		return
	}
	var o struct {
		Status string  `json:"status"`
		Brief  *string `json:"brief"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&o) != nil {
		http.Error(w, "Send Content-Type: application/json with a JSON object body, as bashy professional does.", http.StatusUnsupportedMediaType)
		return
	}
	if o.Status == "" && o.Brief == nil {
		http.Error(w, `Send Content-Type: application/json with {"status":"confirmed|declined|done"}, {"brief":"TEXT"} or both, as bashy professional update does.`, http.StatusBadRequest)
		return
	}
	if p.kindOf(id) != kind {
		http.Error(w, "No "+kind+" request has id "+id+". Run bashy professional list "+kind+" for current ids.", http.StatusNotFound)
		return
	}
	// The status first: a refused move (a request already done) must leave
	// the brief unchanged too, so a refusal means nothing changed.
	status, msg := http.StatusOK, ""
	if o.Status != "" {
		if status, msg = p.setStatus(id, o.Status); status != http.StatusOK {
			http.Error(w, msg, status)
			return
		}
	}
	if o.Brief != nil {
		briefStatus, briefMsg := p.setBrief(id, *o.Brief)
		if briefStatus != http.StatusOK {
			http.Error(w, briefMsg, briefStatus)
			return
		}
		if o.Status == "" {
			status, msg = briefStatus, briefMsg
		}
	}
	writeJSON(w, status, map[string]string{"id": id, "status": o.Status, "message": msg})
}

// deleteAPI removes a request; a booking's slot is free again.
func (p *practice) deleteAPI(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := p.allow(w, r, kind, 'd'); !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.records
	next.Requests = slices.DeleteFunc(slices.Clone(p.records.Requests), func(req request) bool {
		return req.Receipt.ID == id && req.Receipt.Kind == receiptKind(kind)
	})
	if len(next.Requests) == len(p.records.Requests) {
		http.Error(w, "No "+kind+" request has id "+id+". Run bashy professional list "+kind+" for current ids.", http.StatusNotFound)
		return
	}
	if err := p.save(next); err != nil {
		http.Error(w, "Could not remove the request. Check the professional's data directory and retry.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "message": "Request removed."})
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
// facet. Whoever may read bookings sees the open requests; everyone else
// the open slots. A dormant facet gets its fallback's rows, never its own.
func (p *practice) today(w http.ResponseWriter, r *http.Request) {
	res := p.blueprint.resolve(p.callerOf(r))
	p.mu.Lock()
	defer p.mu.Unlock()
	var row todayRow
	if res.can("bookings", 'r') {
		open := 0
		for _, req := range p.records.Requests {
			if req.Receipt.Status == "open" {
				open++
			}
		}
		row = todayRow{ID: "requests", Title: plural(open, "open request", "open requests"), Count: open, Next: "bashy professional requests"}
	} else {
		n := len(p.openSlots())
		row = todayRow{ID: "slots", Title: plural(n, "open slot", "open slots") + " in the next 14 days", Count: n, Next: "bashy professional slots"}
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema": "dhnt.today.app/v1", "app": p.data.Professional.Name, "facet": res.Name, "rows": []todayRow{row}})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
