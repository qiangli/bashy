// Command server is the artisan starter: a craft-led creator's home base with
// their body of work, their own offers and a follow list. All content is data
// in studio.json; requests and followers are kept in the -data directory.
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
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed studio.json facets.json pages.html
var assets embed.FS

type link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type profile struct {
	Name  string `json:"name"`
	Craft string `json:"craft"`
	Bio   string `json:"bio"`
	Links []link `json:"links,omitempty"`
}

type work struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Date    string `json:"date"`
	Summary string `json:"summary"`
	URL     string `json:"url,omitempty"`
}

// offer is something the artisan sells: a product, a commission or a session.
// Capacity is the stock or open slots; nil means unlimited (a digital product).
type offer struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Price       int64  `json:"price_cents"`
	Capacity    *int   `json:"capacity,omitempty"`
	Description string `json:"description"`
}

// listing is an offer with what remains of its capacity.
type listing struct {
	offer
	Remaining *int `json:"remaining,omitempty"`
}

func (l listing) Available() int {
	if l.Remaining == nil {
		return maxQuantity
	}
	return *l.Remaining
}

type studioData struct {
	Artisan profile `json:"artisan"`
	Works   []work  `json:"works"`
	Offers  []offer `json:"offers"`
}

type line struct {
	Name     string
	Quantity int
	Price    int64
}

type request struct {
	Name, Contact, Brief string
	Lines                map[string]line
	Total                int64
	Receipt              *receipt `json:",omitempty"`
	RequestHash          string   `json:",omitempty"`
}

type follower struct {
	Name, Contact, Since string
}

type records struct {
	Requests  []request
	Followers []follower
}

type studio struct {
	data      studioData
	blueprint blueprint
	formKey   []byte
	file      string
	passcode  string
	mu        sync.Mutex
	records   records
}

const maxQuantity = 100

var pages = template.Must(template.New("pages.html").Funcs(template.FuncMap{
	"money": func(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) },
}).ParseFS(assets, "pages.html"))

func openStudio(source fs.FS, data, passcode string) (*studio, error) {
	s := &studio{file: filepath.Join(data, "artisan.json"), passcode: passcode}
	raw, err := fs.ReadFile(source, "studio.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, fmt.Errorf("studio.json: %w", err)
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
		return nil, fmt.Errorf("%s: %w", s.file, err)
	}
	return s, nil
}

// save publishes the replacement only after it reaches the data directory.
func (s *studio) save(next records) error {
	if err := os.MkdirAll(filepath.Dir(s.file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.file), ".artisan-*")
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

// listings returns the offers with their remaining capacity.
func (s *studio) listings() []listing {
	out := make([]listing, len(s.data.Offers))
	for i, o := range s.data.Offers {
		out[i].offer = o
		if o.Capacity == nil {
			continue
		}
		left := *o.Capacity
		for _, r := range s.records.Requests {
			left -= r.Lines[o.ID].Quantity
		}
		left = max(0, left)
		out[i].Remaining = &left
	}
	return out
}

func (s *studio) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		recent := s.data.Works
		if len(recent) > 3 {
			recent = recent[:3]
		}
		render(w, "home", struct {
			Artisan profile
			Works   []work
		}{s.data.Artisan, recent})
	})
	mux.HandleFunc("GET /work", func(w http.ResponseWriter, r *http.Request) {
		render(w, "work", s.data.Works)
	})
	mux.HandleFunc("GET /offers", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		chosen := chosenOptions(r)
		offers, err := s.applyOptions(s.listings(), chosen)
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
		render(w, "offers", struct {
			Offers  []listing
			Options []option
		}{offers, options})
	})
	mux.HandleFunc("POST /request", s.placeRequest)
	mux.HandleFunc("GET /follow", func(w http.ResponseWriter, r *http.Request) {
		render(w, "follow", s.data.Artisan)
	})
	mux.HandleFunc("POST /follow", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.allow(w, r, "followers", 'c'); !ok {
			return
		}
		if msg, ok := s.follow(w, r); ok {
			render(w, "confirmation", msg)
		}
	})
	mux.HandleFunc("GET /artisan.json", s.publicProfile)
	mux.HandleFunc("POST /api/requests", s.apiRequest)
	mux.HandleFunc("POST /api/follow", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.allow(w, r, "followers", 'c'); !ok {
			return
		}
		if msg, ok := s.follow(w, r); ok {
			writeJSON(w, http.StatusOK, map[string]string{"status": "following", "message": msg})
		}
	})
	mux.HandleFunc("GET /studio", s.studioView)
	mux.HandleFunc("POST /studio/requests/close", s.closeRequest)
	mux.HandleFunc("GET /studio/api/records", s.recordsAPI)
	mux.HandleFunc("POST /studio/api/requests/close", s.closeRequestAPI)
	mux.HandleFunc("GET /today.json", s.today)
	mux.HandleFunc("GET /api/{kind}", s.listAPI)
	mux.HandleFunc("POST /api/{kind}", s.createAPI)
	mux.HandleFunc("PATCH /api/{kind}/{id}", s.updateAPI)
	mux.HandleFunc("DELETE /api/{kind}/{id}", s.deleteAPI)
	mux.HandleFunc("GET /llms.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "# %s\n\n%s\n\n[Work](work), [offers](offers), [follow](follow). Read the [agent document](artisan.json) for the work, offers, terms and the request and follow tools. Resolve paths such as /artisan.json relative to the studio home.\n", s.data.Artisan.Name, s.data.Artisan.Craft)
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

// placeRequest accepts home questions and offers. Every request gets a
// receipt, so the studio can close browser and agent requests alike.
func (s *studio) placeRequest(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.allow(w, r, "requests", 'c'); !ok {
		return
	}
	name, contact := contact(w, r)
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	req := request{Name: name, Contact: contact, Brief: strings.TrimSpace(r.PostForm.Get("brief")), Lines: make(map[string]line)}
	rec := newReceipt(newID())
	for _, l := range s.listings() {
		raw := r.PostForm.Get("qty_" + l.ID)
		if raw == "" || raw == "0" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > l.Available() {
			http.Error(w, "Check what is still available for "+l.Name+" on /offers.", http.StatusBadRequest)
			return
		}
		req.add(rec, l, n)
	}
	if r.PostForm.Has("question") {
		req.Brief = strings.TrimSpace(r.PostForm.Get("question"))
		if req.Brief == "" || len(req.Lines) != 0 {
			http.Error(w, "Enter a question and send any offer requests separately.", http.StatusBadRequest)
			return
		}
		rec.Lines = []receiptLine{}
	} else if len(req.Lines) == 0 {
		http.Error(w, "Choose at least one offer.", http.StatusBadRequest)
		return
	}
	rec.Total = req.Total
	req.Receipt = rec
	next := s.records
	next.Requests = append(append([]request(nil), next.Requests...), req)
	if err := s.save(next); err != nil {
		log.Print(err)
		http.Error(w, "Could not save your request. Try again.", http.StatusInternalServerError)
		return
	}
	if len(req.Lines) == 0 {
		render(w, "confirmation", "Question sent to "+s.data.Artisan.Name+".")
		return
	}
	render(w, "confirmation", "Request sent. "+s.data.Artisan.Name+" will reply to arrange payment and timing.")
}

func (req *request) add(rec *receipt, l listing, n int) {
	req.Lines[l.ID] = line{l.Name, n, l.Price}
	rec.Lines = append(rec.Lines, receiptLine{l.ID, l.Name, l.Kind, n, l.Price})
	req.Total += int64(n) * l.Price
}

// follow adds a follower from a form; following again with the same contact
// is a no-op.
func (s *studio) follow(w http.ResponseWriter, r *http.Request) (string, bool) {
	name, contact := contact(w, r)
	if name == "" {
		return "", false
	}
	status, msg := s.addFollower(name, contact)
	if status >= 400 {
		http.Error(w, msg, status)
		return "", false
	}
	return msg, true
}

func (s *studio) addFollower(name, contact string) (int, string) {
	name, contact = strings.TrimSpace(name), strings.TrimSpace(contact)
	if name == "" || contact == "" {
		return http.StatusBadRequest, "Enter a name and contact information."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.records.Followers {
		if strings.EqualFold(f.Contact, contact) {
			return http.StatusOK, "You already follow " + s.data.Artisan.Name + "."
		}
	}
	next := s.records
	next.Followers = append(append([]follower(nil), next.Followers...), follower{name, contact, time.Now().UTC().Format(time.DateOnly)})
	if err := s.save(next); err != nil {
		log.Print(err)
		return http.StatusInternalServerError, "Could not save your follow. Try again."
	}
	return http.StatusCreated, "You now follow " + s.data.Artisan.Name + "."
}

// studioAllowed admits the studio (requests and followers with contacts):
// whoever may do op on requests — the owner, and an active facet the owner
// granted it. Standalone without a passcode it says how to enable the view.
func (s *studio) studioAllowed(w http.ResponseWriter, r *http.Request, op byte) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !underConsole() && s.passcode == "" {
		http.Error(w, "Set ARTISAN_PASSCODE before starting the server to enable the studio view, or run the artisan in the bashy console (bashy artisan install).", http.StatusServiceUnavailable)
		return false
	}
	if res := s.blueprint.resolve(s.callerOf(r)); !res.can("requests", op) && !underConsole() {
		w.Header().Set("WWW-Authenticate", `Basic realm="Artisan studio"`)
		http.Error(w, "Studio sign-in required: user artisan, password ARTISAN_PASSCODE.", http.StatusUnauthorized)
		return false
	}
	_, ok := s.allow(w, r, "requests", op)
	return ok
}

func (s *studio) studioView(w http.ResponseWriter, r *http.Request) {
	if !s.studioAllowed(w, r, 'r') {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	render(w, "studio", struct {
		records
		CloseToken string
	}{s.records, s.closeToken()})
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8091", "listen address")
	data := flag.String("data", ".artisan", "directory for requests and followers")
	dir := flag.String("dir", "", "artisan source directory for site MCP")
	flag.Parse()
	var source fs.FS = assets
	if *dir != "" {
		source = os.DirFS(filepath.Join(*dir, "cmd", "server"))
	}
	s, err := openStudio(source, *data, os.Getenv("ARTISAN_PASSCODE"))
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *addr, Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
