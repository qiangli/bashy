// Command server is the household starter: a private home base for the
// people who share a home, with a shopping list, chores that rotate, a
// family calendar and notes. The home's name, members and first chores are
// data in household.json; everything else is kept in the -data directory.
// The household is private: in the bashy console the caller's facet
// (facets.json) decides what it may do, and a visitor may do nothing; run
// standalone every page and API needs the household passcode.
package main

import (
	"crypto/hmac"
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
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed household.json facets.json pages.html
var assets embed.FS

type starterChore struct {
	Title     string `json:"title"`
	Who       string `json:"who"`
	Every     string `json:"every"`
	DueInDays int    `json:"due_in_days"`
}

type homeData struct {
	Name          string         `json:"name"`
	Members       []string       `json:"members"`
	StarterChores []starterChore `json:"starter_chores"`
}

type item struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Qty  string `json:"qty,omitempty"`
	By   string `json:"by"`
	Done bool   `json:"done"`
	At   string `json:"at"`
}

// chore is due on Due. Done moves a daily or weekly chore to its next due
// day and hands it to the next member; a one-off chore is marked done.
type chore struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Who      string `json:"who"`
	Every    string `json:"every"`
	Due      string `json:"due"`
	Done     bool   `json:"done"`
	LastDone string `json:"last_done,omitempty"`
	LastBy   string `json:"last_by,omitempty"`
}

type event struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Date  string `json:"date"`
	Time  string `json:"time,omitempty"`
	Who   string `json:"who,omitempty"`
	Note  string `json:"note,omitempty"`
	By    string `json:"by"`
}

type note struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	By   string `json:"by"`
	At   string `json:"at"`
}

type records struct {
	Shop   []item  `json:"shop"`
	Chores []chore `json:"chores"`
	Events []event `json:"events"`
	Notes  []note  `json:"notes"`
}

// op is one change, from the page form or the JSON API.
type op struct {
	Kind   string `json:"-"`
	Action string `json:"-"`
	ID     string `json:"id"`
	By     string `json:"by"`
	Text   string `json:"text"`
	Qty    string `json:"qty"`
	Title  string `json:"title"`
	Who    string `json:"who"`
	Every  string `json:"every"`
	Due    string `json:"due"`
	Date   string `json:"date"`
	Time   string `json:"time"`
	Note   string `json:"note"`
	Done   bool   `json:"done"`
	// principal is the console's name for the caller; it may stand in for
	// a member name in by.
	principal string
}

type home struct {
	data      homeData
	blueprint blueprint
	formKey   []byte
	file      string
	passcode  string
	mu        sync.Mutex
	records   records
	now       func() time.Time
}

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	timePattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	kinds       = []string{"shop", "chores", "events", "notes"}
)

var pages = template.Must(template.New("pages.html").Funcs(template.FuncMap{
	// dict builds the argument map for a template call.
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	},
}).ParseFS(assets, "pages.html"))

func openHome(source fs.FS, data, passcode string, now func() time.Time) (*home, error) {
	h := &home{file: filepath.Join(data, "home.json"), passcode: passcode, now: now}
	raw, err := fs.ReadFile(source, "household.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &h.data); err != nil {
		return nil, fmt.Errorf("household.json: %w", err)
	}
	if len(h.data.Members) == 0 {
		return nil, errors.New("household.json: list the people who live here under members")
	}
	if h.blueprint, err = loadBlueprint(source); err != nil {
		return nil, err
	}
	h.formKey = []byte(passcode)
	if passcode == "" {
		h.formKey = make([]byte, 32)
		if _, err := rand.Read(h.formKey); err != nil {
			return nil, err
		}
	}
	raw, err = os.ReadFile(h.file)
	if errors.Is(err, os.ErrNotExist) {
		return h, h.seed()
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &h.records); err != nil {
		return nil, fmt.Errorf("%s: %w", h.file, err)
	}
	return h, nil
}

// seed writes the starter chores the first time the home opens.
func (h *home) seed() error {
	next := records{}
	for _, c := range h.data.StarterChores {
		next.Chores = append(next.Chores, chore{
			ID: newID(), Title: c.Title, Who: c.Who, Every: c.Every,
			Due: h.today().AddDate(0, 0, c.DueInDays).Format(time.DateOnly),
		})
	}
	return h.save(next)
}

func (h *home) today() time.Time {
	y, m, d := h.now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// save publishes the replacement only after it reaches the data directory.
func (h *home) save(next records) error {
	if err := os.MkdirAll(filepath.Dir(h.file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(h.file), ".household-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(next)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), h.file); err != nil {
		return err
	}
	h.records = next
	return nil
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// apply validates and performs one change and returns the changed entry.
// Adding with an id that already exists returns that entry unchanged, so a
// retried add never adds twice.
func (h *home) apply(o op) (int, any, string) {
	if !slices.Contains(kinds, o.Kind) {
		return http.StatusNotFound, nil, "Use one of shop, chores, events or notes."
	}
	if o.Action == "add" || (o.Action == "done" && o.Kind == "chores") {
		if !slices.Contains(h.data.Members, o.By) && (o.principal == "" || o.By != o.principal) {
			return http.StatusBadRequest, nil, "Say who you are with by, one of: " + strings.Join(h.data.Members, ", ") + "."
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	next := records{
		Shop: slices.Clone(h.records.Shop), Chores: slices.Clone(h.records.Chores),
		Events: slices.Clone(h.records.Events), Notes: slices.Clone(h.records.Notes),
	}
	now := h.now().UTC().Format(time.RFC3339)
	switch o.Action {
	case "add":
		if o.ID == "" {
			o.ID = newID()
		}
		if !idPattern.MatchString(o.ID) {
			return http.StatusBadRequest, nil, "Use an id of lowercase letters, digits and dashes, up to 64 characters."
		}
		if found, ok := h.find(o.Kind, o.ID); ok {
			return http.StatusOK, found, "Already there."
		}
		var added any
		switch o.Kind {
		case "shop":
			if o.Text = strings.TrimSpace(o.Text); o.Text == "" {
				return http.StatusBadRequest, nil, "Say what to buy with text."
			}
			it := item{ID: o.ID, Text: o.Text, Qty: strings.TrimSpace(o.Qty), By: o.By, At: now}
			next.Shop, added = append(next.Shop, it), it
		case "chores":
			if o.Who == "" {
				o.Who = o.By
				if !slices.Contains(h.data.Members, o.Who) {
					o.Who = h.data.Members[0]
				}
			}
			if o.Every == "" {
				o.Every = "once"
			}
			if o.Due == "" {
				o.Due = h.today().Format(time.DateOnly)
			}
			if o.Title = strings.TrimSpace(o.Title); o.Title == "" || !slices.Contains(h.data.Members, o.Who) ||
				!slices.Contains([]string{"once", "daily", "weekly"}, o.Every) || !validDate(o.Due) {
				return http.StatusBadRequest, nil, "Give a title, and optionally who (a member), every (once, daily or weekly) and due (YYYY-MM-DD)."
			}
			c := chore{ID: o.ID, Title: o.Title, Who: o.Who, Every: o.Every, Due: o.Due}
			next.Chores, added = append(next.Chores, c), c
		case "events":
			if o.Title = strings.TrimSpace(o.Title); o.Title == "" || !validDate(o.Date) ||
				(o.Time != "" && !timePattern.MatchString(o.Time)) ||
				(o.Who != "" && o.Who != "everyone" && !slices.Contains(h.data.Members, o.Who)) {
				return http.StatusBadRequest, nil, "Give a title and date (YYYY-MM-DD), and optionally time (HH:MM), who (a member or everyone) and a note."
			}
			e := event{ID: o.ID, Title: o.Title, Date: o.Date, Time: o.Time, Who: o.Who, Note: strings.TrimSpace(o.Note), By: o.By}
			next.Events, added = append(next.Events, e), e
		case "notes":
			if o.Text = strings.TrimSpace(o.Text); o.Text == "" {
				return http.StatusBadRequest, nil, "Write the note in text."
			}
			n := note{ID: o.ID, Text: o.Text, By: o.By, At: now}
			next.Notes, added = append(next.Notes, n), n
		}
		if err := h.save(next); err != nil {
			return http.StatusInternalServerError, nil, "Could not save. Check the household data directory and retry with the same id."
		}
		return http.StatusCreated, added, "Added."
	case "done":
		switch o.Kind {
		case "shop":
			for i := range next.Shop {
				if next.Shop[i].ID == o.ID {
					next.Shop[i].Done = true
					return h.commit(next, next.Shop[i], "Bought.")
				}
			}
		case "chores":
			for i := range next.Chores {
				if next.Chores[i].ID == o.ID {
					c := &next.Chores[i]
					c.LastDone, c.LastBy = h.today().Format(time.DateOnly), o.By
					if step := map[string]int{"daily": 1, "weekly": 7}[c.Every]; step > 0 {
						due, _ := time.ParseInLocation(time.DateOnly, c.Due, time.Local)
						if due.Before(h.today()) {
							due = h.today()
						}
						c.Due = due.AddDate(0, 0, step).Format(time.DateOnly)
						at := slices.Index(h.data.Members, c.Who)
						c.Who = h.data.Members[(at+1)%len(h.data.Members)]
						return h.commit(next, *c, "Done. Next due "+c.Due+", "+c.Who+"'s turn.")
					}
					c.Done = true
					return h.commit(next, *c, "Done.")
				}
			}
		default:
			return http.StatusBadRequest, nil, "Only shop items and chores can be done. Remove events and notes instead."
		}
	case "update":
		// update changes the fields given; empty fields stay as they are.
		switch o.Kind {
		case "shop":
			if i := slices.IndexFunc(next.Shop, func(x item) bool { return x.ID == o.ID }); i >= 0 {
				if t := strings.TrimSpace(o.Text); t != "" {
					next.Shop[i].Text = t
				}
				if q := strings.TrimSpace(o.Qty); q != "" {
					next.Shop[i].Qty = q
				}
				return h.commit(next, next.Shop[i], "Updated.")
			}
		case "chores":
			if i := slices.IndexFunc(next.Chores, func(x chore) bool { return x.ID == o.ID }); i >= 0 {
				c := &next.Chores[i]
				if t := strings.TrimSpace(o.Title); t != "" {
					c.Title = t
				}
				if o.Who != "" {
					c.Who = o.Who
				}
				if o.Every != "" {
					c.Every = o.Every
				}
				if o.Due != "" {
					c.Due = o.Due
				}
				if !slices.Contains(h.data.Members, c.Who) || !slices.Contains([]string{"once", "daily", "weekly"}, c.Every) || !validDate(c.Due) {
					return http.StatusBadRequest, nil, "Use who (a member), every (once, daily or weekly) and due (YYYY-MM-DD)."
				}
				return h.commit(next, *c, "Updated.")
			}
		case "events":
			if i := slices.IndexFunc(next.Events, func(x event) bool { return x.ID == o.ID }); i >= 0 {
				e := &next.Events[i]
				if t := strings.TrimSpace(o.Title); t != "" {
					e.Title = t
				}
				if o.Date != "" {
					e.Date = o.Date
				}
				if o.Time != "" {
					e.Time = o.Time
				}
				if o.Who != "" {
					e.Who = o.Who
				}
				if n := strings.TrimSpace(o.Note); n != "" {
					e.Note = n
				}
				if !validDate(e.Date) || (e.Time != "" && !timePattern.MatchString(e.Time)) ||
					(e.Who != "" && e.Who != "everyone" && !slices.Contains(h.data.Members, e.Who)) {
					return http.StatusBadRequest, nil, "Use a date YYYY-MM-DD, a time HH:MM and who (a member or everyone)."
				}
				return h.commit(next, *e, "Updated.")
			}
		case "notes":
			if i := slices.IndexFunc(next.Notes, func(x note) bool { return x.ID == o.ID }); i >= 0 {
				if t := strings.TrimSpace(o.Text); t != "" {
					next.Notes[i].Text = t
				}
				return h.commit(next, next.Notes[i], "Updated.")
			}
		}
	case "remove":
		before := len(next.Shop) + len(next.Chores) + len(next.Events) + len(next.Notes)
		next.Shop = slices.DeleteFunc(next.Shop, func(x item) bool { return x.ID == o.ID && o.Kind == "shop" })
		next.Chores = slices.DeleteFunc(next.Chores, func(x chore) bool { return x.ID == o.ID && o.Kind == "chores" })
		next.Events = slices.DeleteFunc(next.Events, func(x event) bool { return x.ID == o.ID && o.Kind == "events" })
		next.Notes = slices.DeleteFunc(next.Notes, func(x note) bool { return x.ID == o.ID && o.Kind == "notes" })
		if before != len(next.Shop)+len(next.Chores)+len(next.Events)+len(next.Notes) {
			return h.commit(next, map[string]string{"id": o.ID}, "Removed.")
		}
	case "clear":
		if o.Kind != "shop" {
			return http.StatusBadRequest, nil, "Only the shopping list can be cleared."
		}
		next.Shop = slices.DeleteFunc(next.Shop, func(x item) bool { return x.Done })
		return h.commit(next, map[string]int{"removed": len(h.records.Shop) - len(next.Shop)}, "Cleared bought items.")
	default:
		return http.StatusNotFound, nil, "Use add, update, done, remove, or clear for the shopping list."
	}
	return http.StatusNotFound, nil, "No " + o.Kind + " entry has id " + o.ID + ". Run bashy household show for current ids."
}

func (h *home) commit(next records, result any, msg string) (int, any, string) {
	if err := h.save(next); err != nil {
		return http.StatusInternalServerError, nil, "Could not save. Check the household data directory and retry."
	}
	return http.StatusOK, result, msg
}

func (h *home) find(kind, id string) (any, bool) {
	switch kind {
	case "shop":
		if i := slices.IndexFunc(h.records.Shop, func(x item) bool { return x.ID == id }); i >= 0 {
			return h.records.Shop[i], true
		}
	case "chores":
		if i := slices.IndexFunc(h.records.Chores, func(x chore) bool { return x.ID == id }); i >= 0 {
			return h.records.Chores[i], true
		}
	case "events":
		if i := slices.IndexFunc(h.records.Events, func(x event) bool { return x.ID == id }); i >= 0 {
			return h.records.Events[i], true
		}
	case "notes":
		if i := slices.IndexFunc(h.records.Notes, func(x note) bool { return x.ID == id }); i >= 0 {
			return h.records.Notes[i], true
		}
	}
	return nil, false
}

func validDate(s string) bool {
	if !datePattern.MatchString(s) {
		return false
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// state is what the page, the API and the CLI read: chores by due day,
// upcoming events by date, and everything else as entered.
type state struct {
	Schema  string   `json:"schema"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
	Today   string   `json:"today"`
	records
}

func (h *home) state() state {
	h.mu.Lock()
	defer h.mu.Unlock()
	today := h.today().Format(time.DateOnly)
	s := state{Schema: "dhnt.household/v1", Name: h.data.Name, Members: h.data.Members, Today: today}
	s.Shop = slices.Clone(h.records.Shop)
	s.Notes = slices.Clone(h.records.Notes)
	s.Chores = slices.Clone(h.records.Chores)
	sort.SliceStable(s.Chores, func(i, j int) bool { return s.Chores[i].Due < s.Chores[j].Due })
	for _, e := range h.records.Events {
		if e.Date >= today {
			s.Events = append(s.Events, e)
		}
	}
	sort.SliceStable(s.Events, func(i, j int) bool { return s.Events[i].Date+s.Events[i].Time < s.Events[j].Date+s.Events[j].Time })
	if s.Shop == nil {
		s.Shop = []item{}
	}
	if s.Chores == nil {
		s.Chores = []chore{}
	}
	if s.Events == nil {
		s.Events = []event{}
	}
	if s.Notes == nil {
		s.Notes = []note{}
	}
	return s
}

func (h *home) authorized(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if h.passcode == "" {
		http.Error(w, "Set HOUSEHOLD_PASSCODE before starting the server; everything here is private to the household.", http.StatusServiceUnavailable)
		return false
	}
	user, password, _ := r.BasicAuth()
	actual, expected := sha256.Sum256([]byte(password)), sha256.Sum256([]byte(h.passcode))
	if user != "home" || subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="Household"`)
		http.Error(w, "Household sign-in required: user home, password HOUSEHOLD_PASSCODE.", http.StatusUnauthorized)
		return false
	}
	return true
}

// formToken keeps cross-origin pages from posting the household's forms
// with the browser's cached Basic Auth credentials.
func (h *home) formToken() string {
	mac := hmac.New(sha256.New, h.formKey)
	mac.Write([]byte("household:form"))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// signedIn admits a request to the facet check: under the console the
// console says who calls, so everyone reaches allow (which refuses a
// visitor with the reason); standalone only the household (passcode) does.
func (h *home) signedIn(w http.ResponseWriter, r *http.Request) bool {
	if underConsole() {
		w.Header().Set("Cache-Control", "no-store")
		return true
	}
	return h.authorized(w, r)
}

// readAny admits a caller that may read at least one kind and returns the
// kinds it may read; otherwise it refuses with the reason.
func (h *home) readAny(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	if !h.signedIn(w, r) {
		return nil, false
	}
	res := h.blueprint.resolve(h.callerOf(r))
	if kinds := res.readable(); len(kinds) > 0 {
		if res.Dormant != nil {
			w.Header().Set("X-Household-Dormant-Facet", res.Dormant.Name)
		}
		return kinds, true
	}
	// Name a kind the dormant facet could read, so the refusal names the wish.
	kind := "shop"
	if res.Dormant != nil {
		for _, k := range kinds {
			if strings.IndexByte(res.Dormant.Can[k], 'r') >= 0 {
				kind = k
				break
			}
		}
	}
	h.allow(w, r, kind, 'r')
	return nil, false
}

// only keeps the kinds the caller may read.
func (s state) only(readable []string) state {
	if !slices.Contains(readable, "shop") {
		s.Shop = nil
	}
	if !slices.Contains(readable, "chores") {
		s.Chores = nil
	}
	if !slices.Contains(readable, "events") {
		s.Events = nil
	}
	if !slices.Contains(readable, "notes") {
		s.Notes = nil
	}
	return s
}

// asJSON is a state with only the readable kinds as keys.
func (s state) asJSON(readable []string) map[string]any {
	m := map[string]any{"schema": s.Schema, "name": s.Name, "members": s.Members, "today": s.Today}
	all := map[string]any{"shop": s.Shop, "chores": s.Chores, "events": s.Events, "notes": s.Notes}
	for _, k := range readable {
		m[k] = all[k]
	}
	return m
}

// byDefault fills in who acts: under the console the caller's principal
// stands in for by when no member is named.
func (h *home) byDefault(r *http.Request, o *op) {
	if !underConsole() {
		return
	}
	o.principal = r.Header.Get("X-Bashy-Principal")
	if o.By == "" {
		o.By = o.principal
	}
}

func (h *home) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		readable, ok := h.readAny(w, r)
		if !ok {
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := pages.ExecuteTemplate(w, "home", struct {
			state
			Token string
		}{h.state().only(readable), h.formToken()}); err != nil {
			log.Print(err)
		}
	})
	mux.HandleFunc("POST /form", func(w http.ResponseWriter, r *http.Request) {
		if !h.signedIn(w, r) {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil || !hmac.Equal([]byte(r.PostForm.Get("token")), []byte(h.formToken())) {
			http.Error(w, "Invalid household form. Reload the page and try again.", http.StatusForbidden)
			return
		}
		f := r.PostForm
		if !knownKind(w, f.Get("kind")) {
			return
		}
		if _, ok := h.allow(w, r, f.Get("kind"), actionOp(f.Get("action"))); !ok {
			return
		}
		o := op{Kind: f.Get("kind"), Action: f.Get("action"), ID: f.Get("id"), By: f.Get("by"), Text: f.Get("text"),
			Qty: f.Get("qty"), Title: f.Get("title"), Who: f.Get("who"), Every: f.Get("every"), Due: f.Get("due"),
			Date: f.Get("date"), Time: f.Get("time"), Note: f.Get("note")}
		h.byDefault(r, &o)
		if status, _, msg := h.apply(o); status >= 400 {
			http.Error(w, msg, status)
			return
		}
		http.Redirect(w, r, "./", http.StatusSeeOther)
	})
	// The agent document (dhnt.household/v1): what the caller's facet may
	// read, and the facet with its rights. A household is private, so a
	// visitor is refused; /api/state is the earlier name of the same document.
	agentDoc := func(w http.ResponseWriter, r *http.Request) {
		if readable, ok := h.readAny(w, r); ok {
			m := h.state().asJSON(readable)
			res := h.blueprint.resolve(h.callerOf(r))
			m["you"] = map[string]any{"facet": res.Name, "can": res.Can, "perspective": h.blueprint.perspective(res.Name)}
			writeJSON(w, http.StatusOK, m)
		}
	}
	mux.HandleFunc("GET /household.json", agentDoc)
	mux.HandleFunc("GET /api/state", agentDoc)
	mux.HandleFunc("GET /today.json", h.todayAPI)
	// POST /api/{kind}/{action} takes a JSON body: a browser cannot send one
	// cross-site without a preflight this server never answers.
	mux.HandleFunc("POST /api/{kind}/{action}", func(w http.ResponseWriter, r *http.Request) {
		if !h.signedIn(w, r) {
			return
		}
		if slices.Contains(kinds, r.PathValue("kind")) {
			if _, ok := h.allow(w, r, r.PathValue("kind"), actionOp(r.PathValue("action"))); !ok {
				return
			}
		}
		o, ok := readOp(w, r)
		if !ok {
			return
		}
		o.Kind, o.Action = r.PathValue("kind"), r.PathValue("action")
		h.byDefault(r, &o)
		status, result, msg := h.apply(o)
		writeJSON(w, status, map[string]any{"message": msg, "result": result})
	})
	mux.HandleFunc("GET /api/{kind}", h.listAPI)
	mux.HandleFunc("POST /api/{kind}", h.createAPI)
	mux.HandleFunc("PATCH /api/{kind}/{id}", h.updateAPI)
	mux.HandleFunc("DELETE /api/{kind}/{id}", h.deleteAPI)
	mux.HandleFunc("GET /llms.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "# Household\n\nA private household app. Members and their agents use bashy household with the household passcode; GET /household.json (Basic Auth, user home; /api/state is the same) returns the shopping list, chores, upcoming events and notes.")
	})
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8093", "listen address")
	data := flag.String("data", ".household", "directory for the lists, chores, events and notes")
	dir := flag.String("dir", "", "household source directory for site MCP")
	flag.Parse()
	var source fs.FS = assets
	if *dir != "" {
		source = os.DirFS(filepath.Join(*dir, "cmd", "server"))
	}
	h, err := openHome(source, *data, os.Getenv("HOUSEHOLD_PASSCODE"), time.Now)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *addr, Handler: h.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
