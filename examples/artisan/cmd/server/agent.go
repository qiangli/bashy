package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
// their offers with what remains, the terms, and the tools to request or
// follow, plus who the caller is (you) and the options visitors can choose.
func (s *studio) publicProfile(w http.ResponseWriter, r *http.Request) {
	res := s.blueprint.resolve(s.callerOf(r))
	s.mu.Lock()
	defer s.mu.Unlock()
	offers, err := s.applyOptions(s.listings(), chosenOptions(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Schema       string          `json:"schema"`
		Artisan      profile         `json:"artisan"`
		Works        []work          `json:"works"`
		Offers       []listing       `json:"offers"`
		Terms        string          `json:"terms"`
		Currency     string          `json:"currency"`
		RequestURL   string          `json:"request_url"`
		FollowURL    string          `json:"follow_url"`
		RecordsURL   string          `json:"records_url"`
		Followers    int             `json:"followers"`
		Options      []visitorOption `json:"options"`
		You          map[string]any  `json:"you"`
		Room         string          `json:"room,omitempty"`
		ArtisanAgent string          `json:"artisan_agent,omitempty"`
		Checkout     string          `json:"checkout_url,omitempty"`
	}{
		Schema: "dhnt.artisan/v1", Artisan: s.data.Artisan, Works: s.data.Works, Offers: offers,
		Terms:    "Requests are not payments. The artisan replies to arrange payment, delivery or a time.",
		Currency: "USD", RequestURL: "/api/requests", FollowURL: "/api/follow", RecordsURL: "/api/{kind}",
		Followers: len(s.records.Followers), Options: s.blueprint.Options,
		You:  map[string]any{"facet": res.Name, "can": res.Can, "perspective": s.blueprint.perspective(res.Name)},
		Room: os.Getenv("ARTISAN_ROOM"), ArtisanAgent: os.Getenv("ARTISAN_AGENT"), Checkout: os.Getenv("ARTISAN_CHECKOUT_URL"),
	})
}

// requestForm reads a request as form fields, or as the JSON object the
// records API takes ({"id","name","contact","max_cents","brief","lines":
// {"OFFER-ID": QTY}}), turned into the same fields so retries match.
func requestForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Header.Get("Content-Type") != "application/json" {
		_ = r.ParseForm()
		return r.PostForm, true
	}
	var body struct {
		ID, Name, Contact string
		MaxCents          *int64 `json:"max_cents"`
		Brief             *string
		Lines             map[string]int
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `Send a JSON object {"id","name","contact","max_cents","brief","lines":{"OFFER-ID":QTY}}. Read GET /artisan.json for offers and prices.`, http.StatusBadRequest)
		return nil, false
	}
	form := url.Values{"id": {body.ID}, "name": {body.Name}, "contact": {body.Contact}}
	if body.MaxCents != nil {
		form.Set("max_cents", strconv.FormatInt(*body.MaxCents, 10))
	}
	if body.Brief != nil {
		form.Set("brief", *body.Brief)
	}
	for id, n := range body.Lines {
		form.Set("qty_"+id, strconv.Itoa(n))
	}
	return form, true
}

// apiRequest is the agent request tool. It follows the storefront's
// POST /api/orders contract: a 64-hex retry key, the approved total, and one
// qty_<offer-id> field per line, plus an optional brief. Retrying the same
// request returns the same receipt.
func (s *studio) apiRequest(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.allow(w, r, "requests", 'c'); !ok {
		return
	}
	form, ok := requestForm(w, r)
	if !ok {
		return
	}
	name, address := strings.TrimSpace(form.Get("name")), strings.TrimSpace(form.Get("contact"))
	if name == "" || address == "" {
		http.Error(w, "Enter a name and contact information.", http.StatusBadRequest)
		return
	}
	id := form.Get("id")
	total, err := strconv.ParseInt(form.Get("max_cents"), 10, 64)
	if !requestID.MatchString(id) || err != nil || total < 0 {
		http.Error(w, "Provide id (64 lowercase hex characters, reused on retry) and max_cents (the approved total). Read GET /artisan.json for offers and prices.", http.StatusBadRequest)
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(form.Encode())))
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
	req := request{Name: name, Contact: address, Brief: form.Get("brief"), Lines: make(map[string]line), Receipt: rec, RequestHash: hash}
	for _, l := range s.listings() {
		key := "qty_" + l.ID
		if !form.Has(key) {
			continue
		}
		n, err := strconv.Atoi(form.Get(key))
		if err != nil || n < 1 || n > l.Available() || l.Price < 0 {
			http.Error(w, "Quantity or price changed for "+l.ID+". Read GET /artisan.json again and review the current offer.", http.StatusConflict)
			return
		}
		if l.Price > (total-req.Total)/int64(n) {
			http.Error(w, "The offers cost more than max_cents ("+strconv.FormatInt(total, 10)+"). Read GET /artisan.json, get the total approved, and send max_cents equal to it.", http.StatusConflict)
			return
		}
		req.add(rec, l, n)
	}
	fields := 4 + len(rec.Lines)
	if form.Has("brief") {
		fields++
	}
	if len(rec.Lines) == 0 || len(form) != fields || total != req.Total {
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
	mac := hmac.New(sha256.New, s.formKey)
	mac.Write([]byte("artisan:close-request"))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func (s *studio) closeRequest(w http.ResponseWriter, r *http.Request) {
	if !s.studioAllowed(w, r, 'u') {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !hmac.Equal([]byte(r.PostForm.Get("token")), []byte(s.closeToken())) {
		http.Error(w, "Invalid studio form. Reload the studio page and try again.", http.StatusForbidden)
		return
	}
	if status, msg := s.close(r.PostForm.Get("id")); status != http.StatusOK {
		http.Error(w, msg+" Reload the studio page for current requests.", status)
		return
	}
	// Relative, so it stays under the console's mount of the app.
	w.Header().Set("Location", "../studio")
	w.WriteHeader(http.StatusSeeOther)
}

// recordsAPI gives the owner's CLI the studio's requests and followers.
func (s *studio) recordsAPI(w http.ResponseWriter, r *http.Request) {
	if !s.studioAllowed(w, r, 'r') {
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
	if !s.studioAllowed(w, r, 'u') {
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
	return s.updateRequest(id, "closed", nil)
}

// updateRequest sets a request's status (open or closed) and, when given,
// its brief.
func (s *studio) updateRequest(id, status string, brief *string) (int, string) {
	if status != "" && status != "open" && status != "closed" {
		return http.StatusBadRequest, "Set status to open or closed."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.records
	next.Requests = append([]request(nil), s.records.Requests...)
	for i, req := range next.Requests {
		if req.Receipt == nil || req.Receipt.ID != id {
			continue
		}
		rec := *req.Receipt
		if status != "" {
			rec.Status = status
		}
		next.Requests[i].Receipt = &rec
		if brief != nil {
			next.Requests[i].Brief = strings.TrimSpace(*brief)
		}
		if err := s.save(next); err != nil {
			return http.StatusInternalServerError, "Could not save the request. Check the artisan's data directory and retry."
		}
		if status == "closed" && brief == nil {
			return http.StatusOK, "Request closed."
		}
		return http.StatusOK, "Request updated."
	}
	return http.StatusNotFound, "Request id was not found. Run bashy artisan requests for current ids."
}

// The records API: create, read, update and delete for each kind, each
// checked against the caller's facet (facets.json). Writes take a JSON body,
// so a browser cannot send them cross-site without a preflight.

// followerView is a follower as data for agents: lowercase keys and its id,
// derived from the contact. Storage keeps the follower struct unchanged.
type followerView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Since   string `json:"since"`
}

func viewFollower(f follower) followerView {
	return followerView{followerID(f.Contact), f.Name, f.Contact, f.Since}
}

// requestView is a request as data for agents: lowercase keys, with its id,
// status and lines from the receipt. Storage keeps the request struct
// unchanged, so data written by earlier versions still loads.
type requestView struct {
	ID        string        `json:"id"`
	Status    string        `json:"status"`
	Name      string        `json:"name"`
	Contact   string        `json:"contact"`
	Brief     string        `json:"brief"`
	Lines     []receiptLine `json:"lines"`
	Total     int64         `json:"total_cents"`
	CreatedAt string        `json:"created_at"`
}

func viewRequest(r request) requestView {
	v := requestView{Name: r.Name, Contact: r.Contact, Brief: r.Brief, Lines: []receiptLine{}, Total: r.Total}
	if r.Receipt != nil {
		v.ID, v.Status, v.CreatedAt = r.Receipt.ID, r.Receipt.Status, r.Receipt.CreatedAt
		v.Lines = append(v.Lines, r.Receipt.Lines...)
	}
	return v
}

func followerID(contact string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(contact))))
	return hex.EncodeToString(sum[:6])
}

func knownKind(w http.ResponseWriter, kind string) bool {
	if !slices.Contains(kinds, kind) {
		http.Error(w, "Unknown kind "+kind+". Use "+strings.Join(kinds, ", ")+".", http.StatusNotFound)
		return false
	}
	return true
}

// recordBody is every field a records API write may carry.
type recordBody struct {
	Name    string  `json:"name"`
	Contact string  `json:"contact"`
	Status  string  `json:"status"`
	Brief   *string `json:"brief"`
}

func readBody(w http.ResponseWriter, r *http.Request) (recordBody, bool) {
	var b recordBody
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&b) != nil {
		http.Error(w, "Send Content-Type: application/json with a JSON object body, as bashy artisan does.", http.StatusUnsupportedMediaType)
		return b, false
	}
	return b, true
}

func (s *studio) listAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := s.allow(w, r, kind, 'r'); !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if kind == "requests" {
		out := []requestView{}
		for _, req := range s.records.Requests {
			out = append(out, viewRequest(req))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	out := []followerView{}
	for _, f := range s.records.Followers {
		out = append(out, viewFollower(f))
	}
	writeJSON(w, http.StatusOK, out)
}

// createAPI adds a follower; a request goes through apiRequest, the
// retry-safe request tool, which POST /api/requests reaches directly.
func (s *studio) createAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if kind == "requests" {
		s.apiRequest(w, r)
		return
	}
	if _, ok := s.allow(w, r, kind, 'c'); !ok {
		return
	}
	b, ok := readBody(w, r)
	if !ok {
		return
	}
	status, msg := s.addFollower(b.Name, b.Contact)
	writeJSON(w, status, map[string]string{"id": followerID(b.Contact), "message": msg})
}

func (s *studio) updateAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := s.allow(w, r, kind, 'u'); !ok {
		return
	}
	b, ok := readBody(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	var status int
	var msg string
	if kind == "requests" {
		status, msg = s.updateRequest(id, b.Status, b.Brief)
	} else {
		status, msg = s.editFollowers(id, &b)
	}
	if status >= 400 {
		http.Error(w, msg, status)
		return
	}
	writeJSON(w, status, map[string]string{"id": id, "message": msg})
}

func (s *studio) deleteAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := s.allow(w, r, kind, 'd'); !ok {
		return
	}
	id := r.PathValue("id")
	var status int
	var msg string
	if kind == "requests" {
		status, msg = s.removeRequest(id)
	} else {
		status, msg = s.editFollowers(id, nil)
	}
	if status >= 400 {
		http.Error(w, msg, status)
		return
	}
	writeJSON(w, status, map[string]string{"id": id, "message": msg})
}

// removeRequest deletes a request, which frees what it held of each offer.
func (s *studio) removeRequest(id string) (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.records
	next.Requests = slices.DeleteFunc(slices.Clone(s.records.Requests), func(r request) bool { return r.Receipt != nil && r.Receipt.ID == id })
	if len(next.Requests) == len(s.records.Requests) {
		return http.StatusNotFound, "Request id was not found. Run bashy artisan requests for current ids."
	}
	if err := s.save(next); err != nil {
		return http.StatusInternalServerError, "Could not save. Check the artisan's data directory and retry."
	}
	return http.StatusOK, "Request removed."
}

// editFollowers updates the follower with id from b, or removes it when b
// is nil.
func (s *studio) editFollowers(id string, b *recordBody) (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.records
	next.Followers = slices.Clone(s.records.Followers)
	i := slices.IndexFunc(next.Followers, func(f follower) bool { return followerID(f.Contact) == id })
	if i < 0 {
		return http.StatusNotFound, "No follower has id " + id + ". Run bashy artisan list followers for current ids."
	}
	msg := "Follower removed."
	if b == nil {
		next.Followers = slices.Delete(next.Followers, i, i+1)
	} else {
		if n := strings.TrimSpace(b.Name); n != "" {
			next.Followers[i].Name = n
		}
		if c := strings.TrimSpace(b.Contact); c != "" {
			next.Followers[i].Contact = c
		}
		msg = "Follower updated."
	}
	if err := s.save(next); err != nil {
		return http.StatusInternalServerError, "Could not save. Check the artisan's data directory and retry."
	}
	return http.StatusOK, msg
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
// facet. Whoever may read requests sees open requests and followers; anyone
// else sees the offers still available. A dormant facet gets its
// fallback's rows, never its own.
func (s *studio) today(w http.ResponseWriter, r *http.Request) {
	res := s.blueprint.resolve(s.callerOf(r))
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := []todayRow{}
	if res.can("requests", 'r') {
		open := 0
		for _, q := range s.records.Requests {
			if q.Receipt != nil && q.Receipt.Status == "open" {
				open++
			}
		}
		n := len(s.records.Followers)
		rows = append(rows,
			todayRow{ID: "requests", Title: plural(open, "open request", "open requests"), Count: open, Next: "bashy artisan requests"},
			todayRow{ID: "followers", Title: plural(n, "follower", "followers"), Count: n, Next: "bashy artisan followers"})
	} else {
		n := 0
		for _, l := range s.listings() {
			if l.Available() > 0 {
				n++
			}
		}
		rows = append(rows, todayRow{ID: "offers", Title: plural(n, "offer", "offers") + " available", Count: n, Next: "bashy artisan profile"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema": "dhnt.today.app/v1", "app": s.data.Artisan.Name, "facet": res.Name, "rows": rows})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
