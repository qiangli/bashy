// Command server is the professional starter: a consultant's, freelancer's,
// tutor's or coach's home base. Their summary, credentials, case studies,
// services and hours are data in practice.json; bookings and inquiries are
// kept in the -data directory.
package main

import (
	"crypto/rand"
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
	"strings"
	"sync"
	"time"
)

//go:embed practice.json facets.json pages.html
var assets embed.FS

type link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type profile struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Links   []link `json:"links,omitempty"`
}

type credential struct {
	Title  string `json:"title"`
	Issuer string `json:"issuer"`
	Year   string `json:"year"`
}

type caseStudy struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Client  string `json:"client"`
	Year    string `json:"year"`
	Summary string `json:"summary"`
	URL     string `json:"url,omitempty"`
}

// service is something the professional is hired for. A bookable service
// takes one slot of the weekly hours; any service can be asked about with an
// inquiry, which the professional answers with a scope and a quote.
type service struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Rate        int64  `json:"rate_cents"`
	Unit        string `json:"unit"`
	Bookable    bool   `json:"bookable,omitempty"`
	Description string `json:"description"`
}

type practiceData struct {
	Professional profile           `json:"professional"`
	Credentials  []credential      `json:"credentials"`
	Work         []caseStudy       `json:"work"`
	Services     []service         `json:"services"`
	Hours        map[string]string `json:"hours"`
	SlotMinutes  int               `json:"slot_minutes"`
}

// request is a booking (a service at a slot) or an inquiry (a brief).
type request struct {
	Name, Contact, Brief string
	Receipt              *receipt
	RequestHash          string `json:",omitempty"`
}

type records struct {
	Requests []request
}

type practice struct {
	data      practiceData
	blueprint blueprint
	formKey   []byte
	file      string
	passcode  string
	mu        sync.Mutex
	records   records
	now       func() time.Time
}

var pages = template.Must(template.New("pages.html").Funcs(template.FuncMap{
	"money": money,
	"list":  func(s ...string) []string { return s },
}).ParseFS(assets, "pages.html"))

func money(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

func openPractice(source fs.FS, data, passcode string) (*practice, error) {
	p := &practice{file: filepath.Join(data, "professional.json"), passcode: passcode, now: time.Now}
	raw, err := fs.ReadFile(source, "practice.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &p.data); err != nil {
		return nil, fmt.Errorf("practice.json: %w", err)
	}
	if p.data.SlotMinutes <= 0 {
		return nil, errors.New("practice.json: set slot_minutes to the length of one booking, such as 60")
	}
	if p.blueprint, err = loadBlueprint(source); err != nil {
		return nil, err
	}
	p.formKey = []byte(passcode)
	if passcode == "" {
		p.formKey = make([]byte, 32)
		if _, err := rand.Read(p.formKey); err != nil {
			return nil, err
		}
	}
	raw, err = os.ReadFile(p.file)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &p.records); err != nil {
		return nil, fmt.Errorf("%s: %w", p.file, err)
	}
	return p, nil
}

// save publishes the replacement only after it reaches the data directory.
func (p *practice) save(next records) error {
	if err := os.MkdirAll(filepath.Dir(p.file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p.file), ".professional-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(next)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), p.file); err != nil {
		return err
	}
	p.records = next
	return nil
}

func (p *practice) service(id string) (service, bool) {
	for _, s := range p.data.Services {
		if s.ID == id {
			return s, true
		}
	}
	return service{}, false
}

// slotError says why DATE TIME is not an open slot, or "" when it is one.
func (p *practice) slotError(date, clock string) string {
	day, err := time.ParseInLocation(time.DateOnly, date, time.Local)
	if err != nil {
		return "Give the date as YYYY-MM-DD."
	}
	open, close, ok := strings.Cut(p.data.Hours[day.Weekday().String()], "-")
	if !ok {
		return "The professional does not take bookings on " + day.Weekday().String() + ". Read open_slots in /pro.json."
	}
	at, err1 := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, time.Local)
	from, err2 := time.ParseInLocation("2006-01-02 15:04", date+" "+open, time.Local)
	until, err3 := time.ParseInLocation("2006-01-02 15:04", date+" "+close, time.Local)
	slot := time.Duration(p.data.SlotMinutes) * time.Minute
	if err1 != nil || err2 != nil || err3 != nil || at.Before(from) || at.Add(slot).After(until) || at.Sub(from)%slot != 0 {
		return fmt.Sprintf("Choose a start time within %s on %s, on the %d-minute grid. Read open_slots in /pro.json.", p.data.Hours[day.Weekday().String()], day.Weekday(), p.data.SlotMinutes)
	}
	if !at.After(p.now()) {
		return "Choose a slot in the future. Read open_slots in /pro.json."
	}
	for _, r := range p.records.Requests {
		if r.Receipt.Slot == date+" "+clock && r.Receipt.Status != "declined" {
			return "That slot is taken. Read open_slots in /pro.json for free ones."
		}
	}
	return ""
}

// openSlots lists the free slots of the next 14 days.
func (p *practice) openSlots() []string {
	slots := []string{}
	today := p.now()
	for d := 0; d < 14; d++ {
		day := today.AddDate(0, 0, d)
		open, close, ok := strings.Cut(p.data.Hours[day.Weekday().String()], "-")
		if !ok {
			continue
		}
		date := day.Format(time.DateOnly)
		from, err1 := time.ParseInLocation("2006-01-02 15:04", date+" "+open, time.Local)
		until, err2 := time.ParseInLocation("2006-01-02 15:04", date+" "+close, time.Local)
		if err1 != nil || err2 != nil {
			continue
		}
		slot := time.Duration(p.data.SlotMinutes) * time.Minute
		for at := from; !at.Add(slot).After(until); at = at.Add(slot) {
			if p.slotError(date, at.Format("15:04")) == "" {
				slots = append(slots, date+" "+at.Format("15:04"))
			}
		}
	}
	return slots
}

func (p *practice) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		recent := p.data.Work
		if len(recent) > 3 {
			recent = recent[:3]
		}
		render(w, "home", struct {
			Professional profile
			Credentials  []credential
			Work         []caseStudy
		}{p.data.Professional, p.data.Credentials, recent})
	})
	mux.HandleFunc("GET /work", func(w http.ResponseWriter, r *http.Request) {
		render(w, "work", p.data.Work)
	})
	mux.HandleFunc("GET /services", func(w http.ResponseWriter, r *http.Request) {
		chosen := chosenOptions(r)
		services, err := p.applyOptions(p.data.Services, chosen)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		type option struct {
			visitorOption
			Chosen bool
		}
		var options []option
		for _, o := range p.blueprint.Options {
			options = append(options, option{o, slices.Contains(chosen, o.ID)})
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		render(w, "services", struct {
			Services []service
			Slots    []string
			Hours    map[string]string
			Options  []option
		}{services, p.openSlots(), p.data.Hours, options})
	})
	mux.HandleFunc("POST /book", func(w http.ResponseWriter, r *http.Request) { p.browser(w, r, "booking") })
	mux.HandleFunc("POST /inquire", func(w http.ResponseWriter, r *http.Request) { p.browser(w, r, "inquiry") })
	mux.HandleFunc("GET /pro.json", p.publicProfile)
	mux.HandleFunc("GET /today.json", p.today)
	mux.HandleFunc("GET /decisions.json", p.decisionsAPI)
	mux.HandleFunc("POST /decisions/{id}", p.decideAPI)
	mux.HandleFunc("GET /office", p.officeView)
	mux.HandleFunc("POST /office/requests/status", p.statusForm)
	mux.HandleFunc("GET /office/api/records", p.recordsAPI)
	mux.HandleFunc("POST /office/api/requests/status", p.statusAPI)
	mux.HandleFunc("GET /api/{kind}", p.listAPI)
	mux.HandleFunc("POST /api/{kind}", p.createAPI)
	mux.HandleFunc("PATCH /api/{kind}/{id}", p.updateAPI)
	mux.HandleFunc("DELETE /api/{kind}/{id}", p.deleteAPI)
	mux.HandleFunc("GET /llms.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "# %s\n\n%s\n\nCase studies at /work, services, booking and inquiries at /services. Agents can read /pro.json for services, rates, open slots, terms and the booking and inquiry tools.\n", p.data.Professional.Name, p.data.Professional.Title)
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

func newID() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// browser takes a booking or an inquiry from the services page.
func (p *practice) browser(w http.ResponseWriter, r *http.Request, kind string) {
	if _, ok := p.allow(w, r, recordKind(kind), 'c'); !ok {
		return
	}
	name, address := contact(w, r)
	if name == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	f := r.PostForm
	slot := strings.Fields(f.Get("slot"))
	date, clock := "", ""
	if len(slot) == 2 {
		date, clock = slot[0], slot[1]
	}
	req, status, msg := p.newRequest(kind, newID(), name, address, f.Get("service"), date, clock, strings.TrimSpace(f.Get("brief")))
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	if err := p.add(req); err != nil {
		http.Error(w, "Could not save your request. Try again.", http.StatusInternalServerError)
		return
	}
	render(w, "confirmation", msg)
}

func (p *practice) add(req request) error {
	next := p.records
	next.Requests = append(append([]request(nil), next.Requests...), req)
	return p.save(next)
}

// newRequest validates a booking or inquiry and builds it with its receipt.
// The caller holds p.mu.
func (p *practice) newRequest(kind, id, name, address, serviceID, date, clock, brief string) (request, int, string) {
	s, ok := p.service(serviceID)
	if !ok {
		return request{}, http.StatusBadRequest, "Choose a service from /pro.json."
	}
	rec := &receipt{
		Schema: "dhnt.order/v1", ID: id, Kind: kind, Status: "open", Currency: "USD",
		CreatedAt: p.now().UTC().Format(time.RFC3339Nano),
		Lines:     []receiptLine{{s.ID, s.Name, s.Kind, 1, s.Rate}},
	}
	switch kind {
	case "booking":
		if !s.Bookable {
			return request{}, http.StatusBadRequest, s.Name + " is not booked by the slot. Send an inquiry instead."
		}
		if msg := p.slotError(date, clock); msg != "" {
			return request{}, http.StatusConflict, msg
		}
		rec.Slot, rec.Total = date+" "+clock, s.Rate
		return request{Name: name, Contact: address, Brief: brief, Receipt: rec}, http.StatusOK,
			fmt.Sprintf("Booked %s for %s %s. %s will confirm.", s.Name, date, clock, p.data.Professional.Name)
	default:
		if brief == "" {
			return request{}, http.StatusBadRequest, "Describe what you need in the brief."
		}
		rec.Lines[0].Price = 0
		return request{Name: name, Contact: address, Brief: brief, Receipt: rec}, http.StatusOK,
			"Inquiry sent. " + p.data.Professional.Name + " will reply with a scope and a quote."
	}
}

// officeAllowed admits the office for operation op on kind: whoever the
// blueprint allows it (the owner, and an active facet the owner granted it).
// Standalone it asks for the PRO_PASSCODE sign-in, or says how to enable it.
func (p *practice) officeAllowed(w http.ResponseWriter, r *http.Request, kind string, op byte) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !underConsole() && p.passcode == "" {
		http.Error(w, "Set PRO_PASSCODE before starting the server to enable the office view, or run the professional in the bashy console (bashy professional install).", http.StatusServiceUnavailable)
		return false
	}
	if res := p.blueprint.resolve(p.callerOf(r)); !res.can(kind, op) && !underConsole() {
		w.Header().Set("WWW-Authenticate", `Basic realm="Professional office"`)
		http.Error(w, "Office sign-in required: user pro, password PRO_PASSCODE.", http.StatusUnauthorized)
		return false
	}
	_, ok := p.allow(w, r, kind, op)
	return ok
}

func (p *practice) officeView(w http.ResponseWriter, r *http.Request) {
	if !p.officeAllowed(w, r, "bookings", 'r') {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	render(w, "office", struct {
		records
		Token string
	}{p.records, p.statusToken()})
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8092", "listen address")
	data := flag.String("data", ".professional", "directory for bookings and inquiries")
	dir := flag.String("dir", "", "professional source directory for site MCP")
	flag.Parse()
	var source fs.FS = assets
	if *dir != "" {
		source = os.DirFS(filepath.Join(*dir, "cmd", "server"))
	}
	p, err := openPractice(source, *data, os.Getenv("PRO_PASSCODE"))
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *addr, Handler: p.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
