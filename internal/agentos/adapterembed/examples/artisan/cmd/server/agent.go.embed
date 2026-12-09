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
	"time"
)

type receiptLine struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Quantity int    `json:"quantity"`
	Price    int64  `json:"price_cents"`
}

// receipt is a dhnt.order/v1 receipt, the same schema the storefront starter
// returns, with kind "request".
type receipt struct {
	Schema    string        `json:"schema"`
	ID        string        `json:"id"`
	Kind      string        `json:"kind"`
	Status    string        `json:"status"`
	CreatedAt string        `json:"created_at"`
	Lines     []receiptLine `json:"lines"`
	Currency  string        `json:"currency"`
	Total     int64         `json:"total_cents"`
}

func newReceipt(id string) *receipt {
	return &receipt{
		Schema: "dhnt.order/v1", ID: id, Kind: "request", Status: "open", Currency: "USD",
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
}

var requestID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// publicProfile is what an agent reads first: who the artisan is, their work,
// their offers with what remains, the terms, and the tools to request or follow.
func (s *studio) publicProfile(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, struct {
		Schema       string    `json:"schema"`
		Artisan      profile   `json:"artisan"`
		Works        []work    `json:"works"`
		Offers       []listing `json:"offers"`
		Terms        string    `json:"terms"`
		Currency     string    `json:"currency"`
		RequestURL   string    `json:"request_url"`
		FollowURL    string    `json:"follow_url"`
		Followers    int       `json:"followers"`
		Room         string    `json:"room,omitempty"`
		ArtisanAgent string    `json:"artisan_agent,omitempty"`
		Checkout     string    `json:"checkout_url,omitempty"`
	}{
		Schema: "dhnt.artisan/v1", Artisan: s.data.Artisan, Works: s.data.Works, Offers: s.listings(),
		Terms:    "Requests are not payments. The artisan replies to arrange payment, delivery or a time.",
		Currency: "USD", RequestURL: "/api/requests", FollowURL: "/api/follow", Followers: len(s.records.Followers),
		Room: os.Getenv("ARTISAN_ROOM"), ArtisanAgent: os.Getenv("ARTISAN_AGENT"), Checkout: os.Getenv("ARTISAN_CHECKOUT_URL"),
	})
}

// apiRequest is the agent request tool. It follows the storefront's
// POST /api/orders contract: a 64-hex retry key, the approved total, and one
// qty_<offer-id> field per line, plus an optional brief. Retrying the same
// request returns the same receipt.
func (s *studio) apiRequest(w http.ResponseWriter, r *http.Request) {
	name, address := contact(w, r)
	if name == "" {
		return
	}
	id := r.PostForm.Get("id")
	total, err := strconv.ParseInt(r.PostForm.Get("max_cents"), 10, 64)
	if !requestID.MatchString(id) || err != nil || total < 0 {
		http.Error(w, "Provide id (64 lowercase hex characters, reused on retry) and max_cents (the approved total). Read GET /artisan.json for offers and prices.", http.StatusBadRequest)
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(r.PostForm.Encode())))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.records.Requests {
		if existing.Receipt == nil || existing.Receipt.ID != id {
			continue
		}
		if existing.RequestHash != hash {
			http.Error(w, "This id belongs to a different request. Retry the original request, or send a new id.", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, existing.Receipt)
		return
	}
	rec := newReceipt(id)
	req := request{Name: name, Contact: address, Brief: r.PostForm.Get("brief"), Lines: make(map[string]line), Receipt: rec, RequestHash: hash}
	for _, l := range s.listings() {
		key := "qty_" + l.ID
		if !r.PostForm.Has(key) {
			continue
		}
		n, err := strconv.Atoi(r.PostForm.Get(key))
		if err != nil || n < 1 || n > l.Available() || l.Price < 0 || l.Price > (total-req.Total)/int64(n) {
			http.Error(w, "Quantity or price changed for "+l.ID+". Read GET /artisan.json again and review the current offer.", http.StatusConflict)
			return
		}
		req.add(rec, l, n)
	}
	fields := 4 + len(rec.Lines)
	if r.PostForm.Has("brief") {
		fields++
	}
	if len(rec.Lines) == 0 || len(r.PostForm) != fields || total != req.Total {
		http.Error(w, "Offers or total do not match the reviewed request. Read GET /artisan.json and send only id, name, contact, max_cents, brief and qty_<offer-id> fields.", http.StatusConflict)
		return
	}
	rec.Total = req.Total
	next := s.records
	next.Requests = append(append([]request(nil), next.Requests...), req)
	if err := s.save(next); err != nil {
		http.Error(w, "Could not save the request. Check the artisan's data directory and retry with the same id.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

// The studio form token prevents cross-origin pages from closing requests
// using the browser's cached Basic Auth credentials.
func (s *studio) closeToken() string {
	mac := hmac.New(sha256.New, []byte(s.passcode))
	mac.Write([]byte("artisan:close-request"))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func (s *studio) closeRequest(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !hmac.Equal([]byte(r.PostForm.Get("token")), []byte(s.closeToken())) {
		http.Error(w, "Invalid studio form. Reload /studio and try again.", http.StatusForbidden)
		return
	}
	if status, msg := s.close(r.PostForm.Get("id")); status != http.StatusOK {
		http.Error(w, msg+" Reload /studio for current requests.", status)
		return
	}
	http.Redirect(w, r, "/studio", http.StatusSeeOther)
}

// recordsAPI gives the owner's CLI the studio's requests and followers.
func (s *studio) recordsAPI(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.records)
}

// closeRequestAPI is the owner's CLI route to mark a request done. It takes
// a JSON body: a browser cannot send one cross-site without a preflight this
// server never answers, so cached Basic Auth credentials cannot be replayed.
func (s *studio) closeRequestAPI(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `Send Content-Type: application/json and a body {"id":"REQUEST-ID"}, as bashy artisan close ID does.`, http.StatusUnsupportedMediaType)
		return
	}
	status, msg := s.close(body.ID)
	writeJSON(w, status, map[string]string{"id": body.ID, "message": msg})
}

func (s *studio) close(id string) (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.records
	next.Requests = append([]request(nil), s.records.Requests...)
	for i, req := range next.Requests {
		if req.Receipt == nil || req.Receipt.ID != id {
			continue
		}
		rec := *req.Receipt
		rec.Status = "closed"
		next.Requests[i].Receipt = &rec
		if err := s.save(next); err != nil {
			return http.StatusInternalServerError, "Could not close the request. Check the artisan's data directory and retry."
		}
		return http.StatusOK, "Request closed."
	}
	return http.StatusNotFound, "Request id was not found. Run bashy artisan requests for current ids."
}
