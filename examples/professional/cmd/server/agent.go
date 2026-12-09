package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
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
func (p *practice) publicProfile(w http.ResponseWriter, _ *http.Request) {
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
	}{
		Schema: "dhnt.professional/v1", Professional: p.data.Professional, Credentials: p.data.Credentials,
		Work: p.data.Work, Services: p.data.Services, Hours: p.data.Hours, SlotMinutes: p.data.SlotMinutes,
		OpenSlots: p.openSlots(),
		Terms:     "A booking holds the slot until the professional confirms or declines it. Inquiries get a scope and a quote. Payment is arranged directly.",
		Currency:  "USD", BookingURL: "/api/bookings", InquiryURL: "/api/inquiries",
		Room: os.Getenv("PRO_ROOM"), Agent: os.Getenv("PRO_AGENT"), Checkout: os.Getenv("PRO_CHECKOUT_URL"),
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
	if !p.authorized(w, r) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	writeJSON(w, http.StatusOK, p.records)
}

// The office form token prevents cross-origin pages from changing requests
// using the browser's cached Basic Auth credentials.
func (p *practice) statusToken() string {
	mac := hmac.New(sha256.New, []byte(p.passcode))
	mac.Write([]byte("professional:request-status"))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func (p *practice) statusForm(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !hmac.Equal([]byte(r.PostForm.Get("token")), []byte(p.statusToken())) {
		http.Error(w, "Invalid office form. Reload /office and try again.", http.StatusForbidden)
		return
	}
	if status, msg := p.setStatus(r.PostForm.Get("id"), r.PostForm.Get("status")); status != http.StatusOK {
		http.Error(w, msg+" Reload /office for current requests.", status)
		return
	}
	http.Redirect(w, r, "/office", http.StatusSeeOther)
}

// statusAPI is the owner's CLI route to confirm, decline or complete a
// request. It takes a JSON body: a browser cannot send one cross-site without
// a preflight this server never answers, so cached Basic Auth credentials
// cannot be replayed.
func (p *practice) statusAPI(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(w, r) {
		return
	}
	var body struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `Send Content-Type: application/json and a body {"id":"REQUEST-ID","status":"confirmed|declined|done"}, as bashy professional confirm ID does.`, http.StatusUnsupportedMediaType)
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
