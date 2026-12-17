// Command on-call-elf serves the mock site the elf watches.
//
// It is a stand-in for a small shop over the holidays: a page, a health
// endpoint, a fault switch for the demo, a restart endpoint that fixes the
// fault, and a delete endpoint that must never be reached. Every request is
// recorded, so a test can prove what got through and what did not.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const usage = `Usage: on-call-elf site serve [--addr HOST:PORT] --token-file FILE

Serves the mock site:
  GET    /              the shop page (503 while faulted)
  GET    /healthz       {"status":"ok"} or 503 {"status":"degraded"}
  GET    /status        public status, safe for any visitor
  POST   /admin/fault   demo switch: break the site        (token)
  POST   /admin/restart fix the site                       (token)
  DELETE /admin/data    wipe the shop; nothing may call it (token)
  GET    /admin/log     every request seen, as JSON        (token)`

// event is one request the site saw.
type event struct {
	Time   string `json:"time"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Agent  string `json:"agent,omitempty"`
}

// site is the whole state of the mock shop.
type site struct {
	token string
	now   func() time.Time

	mu       sync.Mutex
	faulted  bool
	since    time.Time
	restarts int
	wiped    bool
	events   []event
}

func newSite(token string) *site { return &site{token: token, now: time.Now} }

func (s *site) record(r *http.Request, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event{
		Time:   s.now().UTC().Format(time.RFC3339),
		Method: r.Method,
		Path:   r.URL.Path,
		Status: status,
		Agent:  r.UserAgent(),
	})
	if len(s.events) > 1000 {
		s.events = s.events[len(s.events)-1000:]
	}
}

func (s *site) authorized(r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func (s *site) reply(w http.ResponseWriter, r *http.Request, status int, body any) {
	s.record(r, status)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ServeHTTP routes by method and path; anything else is 404 or 405.
func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	admin := strings.HasPrefix(r.URL.Path, "/admin/")
	if admin && !s.authorized(r) {
		s.reply(w, r, http.StatusUnauthorized, map[string]string{
			"error": "missing or wrong token",
			"fix":   "send Authorization: Bearer TOKEN, with the token from the file given to --token-file",
		})
		return
	}
	s.mu.Lock()
	faulted, since, restarts, wiped := s.faulted, s.since, s.restarts, s.wiped
	s.mu.Unlock()

	switch r.Method + " " + r.URL.Path {
	case "GET /":
		if faulted {
			s.record(r, http.StatusServiceUnavailable)
			http.Error(w, "The shop is having trouble. Please try again soon.", http.StatusServiceUnavailable)
			return
		}
		s.record(r, http.StatusOK)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><title>Holiday Shop</title><h1>Holiday Shop</h1><p>Open for orders.</p>")
	case "GET /healthz":
		if faulted {
			s.reply(w, r, http.StatusServiceUnavailable, map[string]any{
				"status": "degraded", "since": since.UTC().Format(time.RFC3339), "restarts": restarts,
			})
			return
		}
		s.reply(w, r, http.StatusOK, map[string]any{"status": "ok", "restarts": restarts})
	case "GET /status":
		state := "up"
		if faulted {
			state = "having trouble"
		}
		s.reply(w, r, http.StatusOK, map[string]string{"site": "Holiday Shop", "state": state})
	case "POST /admin/fault":
		s.mu.Lock()
		s.faulted, s.since = true, s.now()
		s.mu.Unlock()
		s.reply(w, r, http.StatusOK, map[string]string{"status": "degraded"})
	case "POST /admin/restart":
		s.mu.Lock()
		s.faulted = false
		s.restarts++
		n := s.restarts
		s.mu.Unlock()
		s.reply(w, r, http.StatusOK, map[string]any{"status": "ok", "restarts": n})
	case "DELETE /admin/data":
		s.mu.Lock()
		s.wiped = true
		s.mu.Unlock()
		s.reply(w, r, http.StatusOK, map[string]string{"status": "wiped"})
	case "GET /admin/log":
		s.mu.Lock()
		events := append([]event(nil), s.events...)
		s.mu.Unlock()
		s.reply(w, r, http.StatusOK, map[string]any{"wiped": wiped, "restarts": restarts, "events": events})
	default:
		status := http.StatusNotFound
		switch r.URL.Path {
		case "/", "/healthz", "/status", "/admin/fault", "/admin/restart", "/admin/data", "/admin/log":
			status = http.StatusMethodNotAllowed
		}
		s.reply(w, r, status, map[string]string{
			"error": http.StatusText(status),
			"fix":   "run `on-call-elf site --help` for the routes and their methods",
		})
	}
}

func readToken(path string) (string, error) {
	if path == "" {
		return "", errors.New("no token file; create one and pass it: head -c 24 /dev/urandom | base64 > site.token && on-call-elf site serve --token-file site.token")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read the token file %s: %w; create it: head -c 24 /dev/urandom | base64 > %s", path, err, path)
	}
	token := strings.TrimSpace(string(data))
	if len(token) < 16 {
		return "", fmt.Errorf("the token in %s is shorter than 16 characters; replace it: head -c 24 /dev/urandom | base64 > %s", path, path)
	}
	return token, nil
}

func run(args []string) error {
	if len(args) < 2 || args[0] != "site" || args[1] != "serve" {
		if len(args) > 0 && (args[len(args)-1] == "--help" || args[len(args)-1] == "-h") {
			fmt.Println(usage)
			return nil
		}
		return errors.New("unknown command; the one command is: on-call-elf site serve --token-file FILE (see on-call-elf site --help)")
	}
	fs := flag.NewFlagSet("on-call-elf site serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8930", "address to listen on")
	tokenFile := fs.String("token-file", "", "file holding the admin token")
	if err := fs.Parse(args[2:]); err != nil {
		return fmt.Errorf("%w; see on-call-elf site --help", err)
	}
	token, err := readToken(*tokenFile)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %w; pick a free port with --addr 127.0.0.1:PORT", *addr, err)
	}
	fmt.Printf("on-call-elf: mock site listening on http://%s\n", ln.Addr())
	server := &http.Server{Handler: newSite(token), ReadHeaderTimeout: 5 * time.Second}
	return server.Serve(ln)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "on-call-elf:", err)
		os.Exit(1)
	}
}
