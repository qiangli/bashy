// Command server is the club starter: a running club, parents' group or
// small nonprofit. Anyone can see upcoming events and announcements and
// join; members RSVP within each event's capacity; the organizer manages
// events, announcements and members. The club's name, about text, dues note
// and first events are data in club.json; everything else is kept in the
// -data directory.
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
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
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed club.json facets.json pages.html
var assets embed.FS

type starterEvent struct {
	Title    string `json:"title"`
	InDays   int    `json:"in_days"`
	Time     string `json:"time"`
	Place    string `json:"place"`
	Capacity int    `json:"capacity"`
	Note     string `json:"note"`
}

type clubData struct {
	Name          string         `json:"name"`
	About         string         `json:"about"`
	Contact       string         `json:"contact"`
	DuesNote      string         `json:"dues_note"`
	StarterEvents []starterEvent `json:"starter_events"`
}

type member struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Joined  string `json:"joined"`
}

// event has a capacity; zero means no limit.
type event struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Date     string `json:"date"`
	Time     string `json:"time,omitempty"`
	Place    string `json:"place,omitempty"`
	Capacity int    `json:"capacity"`
	Note     string `json:"note,omitempty"`
}

type rsvp struct {
	Event   string   `json:"event"`
	Member  string   `json:"member"`
	Receipt *receipt `json:"receipt"`
}

type announcement struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	At   string `json:"at"`
}

type records struct {
	Members       []member       `json:"members"`
	Events        []event        `json:"events"`
	RSVPs         []rsvp         `json:"rsvps"`
	Announcements []announcement `json:"announcements"`
}

type club struct {
	store     recordsStore
	data      clubData
	blueprint blueprint
	formKey   []byte
	file      string
	passcode  string
	mu        sync.Mutex
	records   records
	now       func() time.Time
}

type publicRecords struct {
	Members       int            `json:"members"`
	Events        []eventView    `json:"events"`
	Announcements []announcement `json:"announcements"`
}

// recordsStore supplies the snapshots the copy renders. The file-backed club
// builds them under its lock. The HTTP store reads them through the relay.
type recordsStore interface {
	readPublic(http.ResponseWriter, *http.Request) (publicRecords, bool)
	readOrganizer(http.ResponseWriter, *http.Request) (organizerState, bool)
}

func (c *club) readOrganizer(w http.ResponseWriter, r *http.Request) (organizerState, bool) {
	view, ok := c.store.readOrganizer(w, r)
	view.Name = c.data.Name
	view.Token = c.formToken()
	return view, ok
}

type fileRecords struct{ club *club }

func (f fileRecords) readPublic(http.ResponseWriter, *http.Request) (publicRecords, bool) {
	c := f.club
	c.mu.Lock()
	defer c.mu.Unlock()
	return publicRecords{Members: len(c.records.Members), Events: c.upcoming(), Announcements: c.announcements()}, true
}

func (f fileRecords) readOrganizer(http.ResponseWriter, *http.Request) (organizerState, bool) {
	f.club.mu.Lock()
	defer f.club.mu.Unlock()
	return f.club.organizerView(), true
}

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	timePattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

var pages = template.Must(template.New("pages.html").Funcs(template.FuncMap{
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	},
}).ParseFS(assets, "pages.html"))

func openClub(source fs.FS, data, passcode string, now func() time.Time) (*club, error) {
	c := &club{passcode: passcode, now: now}
	raw, err := fs.ReadFile(source, "club.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &c.data); err != nil {
		return nil, fmt.Errorf("club.json: %w", err)
	}
	if c.blueprint, err = loadBlueprint(source); err != nil {
		return nil, err
	}
	c.formKey = []byte(passcode)
	if passcode == "" {
		c.formKey = make([]byte, 32)
		if _, err := rand.Read(c.formKey); err != nil {
			return nil, err
		}
	}
	if os.Getenv("BASHY_APP_DATA_MODE") == "upstream" {
		c.store = newUpstreamRecords(os.Getenv("BASHY_APP_UPSTREAM"))
		return c, nil
	}
	c.store = fileRecords{club: c}
	c.file = filepath.Join(data, "club-data.json")
	raw, err = os.ReadFile(c.file)
	if errors.Is(err, os.ErrNotExist) {
		next := records{}
		for _, e := range c.data.StarterEvents {
			next.Events = append(next.Events, event{ID: newID(), Title: e.Title, Date: c.day(e.InDays),
				Time: e.Time, Place: e.Place, Capacity: e.Capacity, Note: e.Note})
		}
		return c, c.save(next)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &c.records); err != nil {
		return nil, fmt.Errorf("%s: %w", c.file, err)
	}
	return c, nil
}

func (c *club) day(offset int) string { return c.now().AddDate(0, 0, offset).Format(time.DateOnly) }

// save publishes the replacement only after it reaches the data directory.
func (c *club) save(next records) error {
	if err := os.MkdirAll(filepath.Dir(c.file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(c.file), ".club-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(next)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), c.file); err != nil {
		return err
	}
	c.records = next
	return nil
}

func (c *club) clone() records {
	return records{
		Members: slices.Clone(c.records.Members), Events: slices.Clone(c.records.Events),
		RSVPs: slices.Clone(c.records.RSVPs), Announcements: slices.Clone(c.records.Announcements),
	}
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func validDate(s string) bool {
	if !datePattern.MatchString(s) {
		return false
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// join adds a member; joining again with the same contact returns the
// existing membership.
func (c *club) join(name, contact string) (int, member, string) {
	name, contact = strings.TrimSpace(name), strings.TrimSpace(contact)
	if name == "" || contact == "" {
		return http.StatusBadRequest, member{}, "Give a name and a contact (email or phone)."
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if i := slices.IndexFunc(c.records.Members, func(m member) bool { return strings.EqualFold(m.Contact, contact) }); i >= 0 {
		return http.StatusOK, c.records.Members[i], "You are already a member of " + c.data.Name + "."
	}
	m := member{ID: newID(), Name: name, Contact: contact, Joined: c.day(0)}
	next := c.clone()
	next.Members = append(next.Members, m)
	if err := c.save(next); err != nil {
		return http.StatusInternalServerError, member{}, "Could not save. Try again."
	}
	return http.StatusCreated, m, "Welcome to " + c.data.Name + ", " + name + "."
}

// going counts the members going to an event.
func (c *club) going(eventID string) int {
	n := 0
	for _, r := range c.records.RSVPs {
		if r.Event == eventID && r.Receipt.Status == "going" {
			n++
		}
	}
	return n
}

// respond records a member's RSVP (going or cancelled) for an upcoming
// event. The receipt id is derived from the event and member, so answering
// again updates the same RSVP rather than adding one.
func (c *club) respond(eventID, contact, status string) (int, *receipt, string) {
	if status != "going" && status != "cancelled" {
		return http.StatusBadRequest, nil, "Answer going or cancelled."
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	mi := slices.IndexFunc(c.records.Members, func(m member) bool { return strings.EqualFold(m.Contact, strings.TrimSpace(contact)) })
	if mi < 0 {
		return http.StatusForbidden, nil, "Only members can RSVP. Join first with the contact you will use."
	}
	ei := slices.IndexFunc(c.records.Events, func(e event) bool { return e.ID == eventID })
	if ei < 0 || c.records.Events[ei].Date < c.day(0) {
		return http.StatusNotFound, nil, "No upcoming event has that id. Read events in /club.json."
	}
	e, m := c.records.Events[ei], c.records.Members[mi]
	ri := slices.IndexFunc(c.records.RSVPs, func(r rsvp) bool { return r.Event == e.ID && r.Member == m.ID })
	if ri >= 0 && c.records.RSVPs[ri].Receipt.Status == status {
		return http.StatusOK, c.records.RSVPs[ri].Receipt, "Unchanged."
	}
	if status == "going" && e.Capacity > 0 && c.going(e.ID) >= e.Capacity {
		return http.StatusConflict, nil, "This event is full. Read spots_left in /club.json for other events."
	}
	sum := sha256.Sum256([]byte(e.ID + "\x00" + m.ID))
	rec := &receipt{
		Schema: "dhnt.order/v1", ID: hex.EncodeToString(sum[:]), Kind: "rsvp", Status: status,
		CreatedAt: c.now().UTC().Format(time.RFC3339), Slot: strings.TrimSpace(e.Date + " " + e.Time),
		Lines: []receiptLine{{e.ID, e.Title, "event", 1, 0}}, Currency: "USD",
	}
	next := c.clone()
	if ri >= 0 {
		next.RSVPs[ri] = rsvp{e.ID, m.ID, rec}
	} else {
		next.RSVPs = append(next.RSVPs, rsvp{e.ID, m.ID, rec})
	}
	if err := c.save(next); err != nil {
		return http.StatusInternalServerError, nil, "Could not save. Try again."
	}
	if status == "going" {
		return http.StatusCreated, rec, m.Name + " is going to " + e.Title + " on " + rec.Slot + "."
	}
	return http.StatusOK, rec, m.Name + " is not going to " + e.Title + "."
}

// eventView is an upcoming event as visitors see it: counts, no contacts.
type eventView struct {
	event
	Going     int  `json:"going"`
	SpotsLeft *int `json:"spots_left,omitempty"`
}

func (c *club) upcoming() []eventView {
	today := c.day(0)
	views := []eventView{}
	for _, e := range c.records.Events {
		if e.Date < today {
			continue
		}
		v := eventView{event: e, Going: c.going(e.ID)}
		if e.Capacity > 0 {
			left := max(0, e.Capacity-v.Going)
			v.SpotsLeft = &left
		}
		views = append(views, v)
	}
	sort.SliceStable(views, func(i, j int) bool { return views[i].Date+views[i].Time < views[j].Date+views[j].Time })
	return views
}

func (c *club) announcements() []announcement {
	out := slices.Clone(c.records.Announcements)
	slices.Reverse(out)
	if out == nil {
		out = []announcement{}
	}
	return out
}

// organizerAllowed admits the organizer view: whoever may read members
// (their contacts) — the owner, and an active facet the owner granted it.
// Standalone without a passcode it says how to enable the view.
func (c *club) organizerAllowed(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !underConsole() && c.passcode == "" {
		http.Error(w, "Set CLUB_PASSCODE before starting the server to enable the organizer view, or run the club in the bashy console (bashy club install).", http.StatusServiceUnavailable)
		return false
	}
	if res := c.blueprint.resolve(c.callerOf(r)); !res.can("members", 'r') && !underConsole() {
		w.Header().Set("WWW-Authenticate", `Basic realm="Club organizer"`)
		http.Error(w, "Organizer sign-in required: user organizer, password CLUB_PASSCODE.", http.StatusUnauthorized)
		return false
	}
	_, ok := c.allow(w, r, "members", 'r')
	return ok
}

// formToken keeps cross-origin pages from posting organizer forms with the
// browser's cached Basic Auth credentials.
func (c *club) formToken() string {
	mac := hmac.New(sha256.New, c.formKey)
	mac.Write([]byte("club:organizer-form"))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		log.Print(err)
	}
}

func (c *club) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		view, ok := c.store.readPublic(w, r)
		if !ok {
			return
		}
		chosen := chosenOptions(r)
		events, err := c.applyOptions(view.Events, chosen)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		type option struct {
			visitorOption
			Chosen bool
		}
		var options []option
		for _, o := range c.blueprint.Options {
			options = append(options, option{o, slices.Contains(chosen, o.ID)})
		}
		render(w, "home", struct {
			Club          clubData
			Events        []eventView
			Announcements []announcement
			Members       int
			Options       []option
		}{c.data, events, view.Announcements, view.Members, options})
	})
	mux.HandleFunc("POST /join", c.joinRequest(true))
	mux.HandleFunc("POST /rsvp", c.rsvpRequest(true))
	mux.HandleFunc("GET /club.json", c.publicClub)
	mux.HandleFunc("GET /today.json", c.today)
	mux.HandleFunc("POST /api/join", c.joinRequest(false))
	mux.HandleFunc("POST /api/rsvp", c.rsvpRequest(false))
	mux.HandleFunc("GET /organizer", func(w http.ResponseWriter, r *http.Request) {
		if !c.organizerAllowed(w, r) {
			return
		}
		if view, ok := c.readOrganizer(w, r); ok {
			render(w, "organizer", view)
		}
	})
	mux.HandleFunc("POST /organizer/form", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil || !hmac.Equal([]byte(r.PostForm.Get("token")), []byte(c.formToken())) {
			http.Error(w, "Invalid organizer form. Reload /organizer and try again.", http.StatusForbidden)
			return
		}
		f := r.PostForm
		if _, ok := c.allow(w, r, f.Get("kind"), actionOp(f.Get("action"))); !ok {
			return
		}
		o := organizerOp{ID: f.Get("id"), Title: f.Get("title"), Date: f.Get("date"), Time: f.Get("time"),
			Place: f.Get("place"), Note: f.Get("note"), Text: f.Get("text")}
		fmt.Sscan(f.Get("capacity"), &o.Capacity)
		if upstream, ok := c.store.(*upstreamRecords); ok {
			body, err := json.Marshal(o)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			path := "/organizer/api/" + url.PathEscape(f.Get("kind")) + "/" + url.PathEscape(f.Get("action"))
			if _, ok := upstream.request(w, r, path, "application/json", bytes.NewReader(body)); !ok {
				return
			}
		} else if status, _, msg := c.organize(f.Get("kind"), f.Get("action"), o); status >= 400 {
			http.Error(w, msg, status)
			return
		}
		http.Redirect(w, r, "/organizer", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /organizer/api/records", func(w http.ResponseWriter, r *http.Request) {
		if !c.organizerAllowed(w, r) {
			return
		}
		if view, ok := c.readOrganizer(w, r); ok {
			writeJSON(w, http.StatusOK, view)
		}
	})
	mux.HandleFunc("POST /organizer/api/{kind}/{action}", c.organizerAPI)
	mux.HandleFunc("GET /api/{kind}", c.listAPI)
	mux.HandleFunc("POST /api/{kind}", c.createAPI)
	mux.HandleFunc("PATCH /api/{kind}/{id}", c.updateAPI)
	mux.HandleFunc("DELETE /api/{kind}/{id}", c.deleteAPI)
	mux.HandleFunc("GET /llms.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "# %s\n\n%s\n\nAgents can read /club.json for upcoming events with spots left, announcements, and the join and RSVP tools.\n", c.data.Name, c.data.About)
	})
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8094", "listen address")
	data := flag.String("data", ".club", "directory for members, events, RSVPs and announcements")
	dir := flag.String("dir", "", "club source directory for site MCP")
	flag.Parse()
	var source fs.FS = assets
	if *dir != "" {
		source = os.DirFS(filepath.Join(*dir, "cmd", "server"))
	}
	c, err := openClub(source, *data, os.Getenv("CLUB_PASSCODE"), time.Now)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *addr, Handler: c.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
