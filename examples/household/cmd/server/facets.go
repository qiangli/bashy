package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

// The facet blueprint. Every caller is one facet of the household (owner, a
// member's group such as sitter, member, visitor); each facet may create,
// read, update or delete each kind of record as facets.json says. A facet
// marked dormant answers as its fallback until a wish sets it active;
// nothing else has to change. The household is private: a visitor may do
// nothing, and visitor_options stays empty.

type facetSpec struct {
	Name     string            `json:"name"`
	When     string            `json:"when"` // owner, member, member:GROUP, or * (anyone)
	Status   string            `json:"status"`
	Fallback string            `json:"fallback,omitempty"`
	Can      map[string]string `json:"can"` // kind -> letters from "crud"
	Activate string            `json:"activate,omitempty"`
}

type visitorOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type blueprint struct {
	Facets      []facetSpec         `json:"facets"`
	Perspective map[string][]string `json:"perspective"`
	Options     []visitorOption     `json:"visitor_options"`
}

// perspective is the side of the service a facet acts on: "producer" (the
// owner and the roles acting for the owner, who shape and offer it) or
// "consumer" (those it serves), as facets.json declares. A facet the file
// does not place is a consumer.
func (b blueprint) perspective(facet string) string {
	for side, facets := range b.Perspective {
		if slices.Contains(facets, facet) {
			return side
		}
	}
	return "consumer"
}

func loadBlueprint(source fs.FS) (blueprint, error) {
	var b blueprint
	raw, err := fs.ReadFile(source, "facets.json")
	if err != nil {
		return b, err
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return b, fmt.Errorf("facets.json: %w", err)
	}
	names := map[string]bool{}
	for _, f := range b.Facets {
		if f.Name == "" || names[f.Name] || (f.Status != "active" && f.Status != "dormant") {
			return b, fmt.Errorf("facets.json: facet %q needs a unique name and status active or dormant", f.Name)
		}
		names[f.Name] = true
		for k, ops := range f.Can {
			if !slices.Contains(kinds, k) || strings.Trim(ops, "crud") != "" {
				return b, fmt.Errorf("facets.json: facet %s: can.%s=%q must use kinds %s and letters from crud", f.Name, k, ops, strings.Join(kinds, ", "))
			}
		}
	}
	for _, f := range b.Facets {
		if f.Status == "dormant" && !names[f.Fallback] {
			return b, fmt.Errorf("facets.json: dormant facet %s needs a fallback that names another facet", f.Name)
		}
	}
	if len(b.Facets) == 0 || b.Facets[len(b.Facets)-1].When != "*" {
		return b, fmt.Errorf("facets.json: the last facet must match anyone (\"when\": \"*\")")
	}
	return b, nil
}

// caller is who a request comes from, as the console told the app.
type caller struct {
	Facet     string // owner, member, account, visitor, anonymous
	Principal string
	Groups    []string
}

// underConsole reports a server the bashy console started: only then are
// the facet headers set by the console (which drops inbound copies).
func underConsole() bool { return os.Getenv("BASHY_APP_ADDR") != "" }

// callerOf trusts the console's facet headers under the console. Run
// standalone, the household passcode (user home) makes the caller the owner
// and anyone else is a visitor; facet headers are ignored there.
func (h *home) callerOf(r *http.Request) caller {
	if underConsole() {
		k := caller{Facet: r.Header.Get("X-Bashy-Facet"), Principal: r.Header.Get("X-Bashy-Principal")}
		if g := r.Header.Get("X-Bashy-Groups"); g != "" {
			k.Groups = strings.Split(g, ",")
		}
		if k.Facet == "" {
			k.Facet = "anonymous"
		}
		return k
	}
	if h.passcode != "" {
		if user, password, ok := r.BasicAuth(); ok {
			actual, expected := sha256.Sum256([]byte(password)), sha256.Sum256([]byte(h.passcode))
			if user == "home" && subtle.ConstantTimeCompare(actual[:], expected[:]) == 1 {
				return caller{Facet: "owner", Principal: "home"}
			}
		}
	}
	return caller{Facet: "visitor"}
}

func (s facetSpec) matches(k caller) bool {
	switch {
	case s.When == "*":
		return true
	case s.When == "owner" || s.When == "member":
		return k.Facet == s.When
	case strings.HasPrefix(s.When, "member:"):
		return k.Facet == "member" && slices.Contains(k.Groups, strings.TrimPrefix(s.When, "member:"))
	}
	return false
}

// resolved is the facet a caller acts as, and the dormant facet it would
// be if that facet were active.
type resolved struct {
	facetSpec
	Dormant *facetSpec
}

func (b blueprint) resolve(k caller) resolved {
	for _, f := range b.Facets {
		if !f.matches(k) {
			continue
		}
		if f.Status == "active" {
			return resolved{facetSpec: f}
		}
		dormant := f
		for _, g := range b.Facets {
			if g.Name == f.Fallback {
				r := b.resolveNamed(g)
				r.Dormant = &dormant
				return r
			}
		}
	}
	return resolved{facetSpec: b.Facets[len(b.Facets)-1]}
}

// resolveNamed follows a fallback chain to an active facet.
func (b blueprint) resolveNamed(f facetSpec) resolved {
	for range b.Facets {
		if f.Status == "active" {
			return resolved{facetSpec: f}
		}
		for _, g := range b.Facets {
			if g.Name == f.Fallback {
				f = g
				break
			}
		}
	}
	return resolved{facetSpec: b.Facets[len(b.Facets)-1]}
}

func (r resolved) can(kind string, op byte) bool { return strings.IndexByte(r.Can[kind], op) >= 0 }

// readable lists the kinds the facet may read, in the usual order.
func (r resolved) readable() []string {
	var out []string
	for _, k := range kinds {
		if r.can(k, 'r') {
			out = append(out, k)
		}
	}
	return out
}

var opNames = map[byte]string{'c': "create", 'r': "read", 'u': "update", 'd': "delete"}

// allow checks one operation for the request's caller. A refusal says who
// the caller is and how the operation becomes possible: by signing in, by
// the owner, or by a wish that activates the dormant facet.
func (h *home) allow(w http.ResponseWriter, r *http.Request, kind string, op byte) (resolved, bool) {
	res := h.blueprint.resolve(h.callerOf(r))
	if res.Dormant != nil {
		w.Header().Set("X-Household-Dormant-Facet", res.Dormant.Name)
	}
	if res.can(kind, op) {
		return res, true
	}
	msg := fmt.Sprintf("As %s you cannot %s %s.", res.Name, opNames[op], kind)
	switch {
	case res.Dormant != nil && strings.IndexByte(res.Dormant.Can[kind], op) >= 0:
		msg += fmt.Sprintf(" Your %s facet would allow it but is dormant; the owner activates it with: bashy shape wish household %q", res.Dormant.Name, res.Dormant.Activate)
	case !underConsole():
		msg += " The household is private: sign in with user home and HOUSEHOLD_PASSCODE (bashy household --passcode-stdin)."
	case res.Name == "visitor":
		msg += " The household is private to its members: ask the owner to add you to the household's circle."
	default:
		msg += " Ask the owner, or the owner grants it by a wish that changes cmd/server/facets.json."
	}
	http.Error(w, msg, http.StatusForbidden)
	return res, false
}

// actionOp maps a household action to its operation.
func actionOp(action string) byte {
	switch action {
	case "add":
		return 'c'
	case "done", "update":
		return 'u'
	case "remove", "clear":
		return 'd'
	}
	return 'r'
}

// The records API: create, read, update and delete for every kind, each
// checked against the caller's facet (facets.json). Writes take a JSON body,
// so a browser cannot send them cross-site without a preflight.

func knownKind(w http.ResponseWriter, kind string) bool {
	if !slices.Contains(kinds, kind) {
		http.Error(w, "Unknown kind "+kind+". Use "+strings.Join(kinds, ", ")+".", http.StatusNotFound)
		return false
	}
	return true
}

func readOp(w http.ResponseWriter, r *http.Request) (op, bool) {
	var o op
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&o) != nil {
		http.Error(w, "Send Content-Type: application/json with a JSON object body, as bashy household does.", http.StatusUnsupportedMediaType)
		return o, false
	}
	return o, true
}

// checked admits one operation on the request's kind.
func (h *home) checked(w http.ResponseWriter, r *http.Request, op byte) (string, bool) {
	kind := r.PathValue("kind")
	if !h.signedIn(w, r) || !knownKind(w, kind) {
		return kind, false
	}
	_, ok := h.allow(w, r, kind, op)
	return kind, ok
}

func (h *home) listAPI(w http.ResponseWriter, r *http.Request) {
	kind, ok := h.checked(w, r, 'r')
	if !ok {
		return
	}
	s := h.state()
	writeJSON(w, http.StatusOK, map[string]any{"shop": s.Shop, "chores": s.Chores, "events": s.Events, "notes": s.Notes}[kind])
}

// change performs one action for a records-API request and answers with
// {"message", "result"}.
func (h *home) change(w http.ResponseWriter, r *http.Request, o op) {
	h.byDefault(r, &o)
	status, result, msg := h.apply(o)
	writeJSON(w, status, map[string]any{"message": msg, "result": result})
}

func (h *home) createAPI(w http.ResponseWriter, r *http.Request) {
	kind, ok := h.checked(w, r, 'c')
	if !ok {
		return
	}
	o, ok := readOp(w, r)
	if !ok {
		return
	}
	o.Kind, o.Action = kind, "add"
	h.change(w, r, o)
}

// updateAPI changes the fields given; {"done": true} marks a shop item
// bought or a chore done.
func (h *home) updateAPI(w http.ResponseWriter, r *http.Request) {
	kind, ok := h.checked(w, r, 'u')
	if !ok {
		return
	}
	o, ok := readOp(w, r)
	if !ok {
		return
	}
	o.Kind, o.ID, o.Action = kind, r.PathValue("id"), "update"
	if o.Done {
		o.Action = "done"
	}
	h.change(w, r, o)
}

func (h *home) deleteAPI(w http.ResponseWriter, r *http.Request) {
	kind, ok := h.checked(w, r, 'd')
	if !ok {
		return
	}
	h.change(w, r, op{Kind: kind, Action: "remove", ID: r.PathValue("id")})
}

// todayRow is one line an app gives the caller's Today: a count, its
// title, and the command that opens the details.
type todayRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
	Next  string `json:"next"`
}

// todayAPI is the Today contract (GET /today.json): rows for the kinds the
// caller's facet may read. A dormant facet gets its fallback's rows (for a
// sitter, the visitor's: none), never its own.
func (h *home) todayAPI(w http.ResponseWriter, r *http.Request) {
	res := h.blueprint.resolve(h.callerOf(r))
	s := h.state()
	week := h.today().AddDate(0, 0, 7).Format(time.DateOnly)
	toBuy, due, soon := 0, 0, 0
	for _, it := range s.Shop {
		if !it.Done {
			toBuy++
		}
	}
	for _, c := range s.Chores {
		if !c.Done && c.Due <= s.Today {
			due++
		}
	}
	for _, e := range s.Events {
		if e.Date < week {
			soon++
		}
	}
	rows := []todayRow{}
	add := func(kind string, n int, title string) {
		if n > 0 && res.can(kind, 'r') {
			rows = append(rows, todayRow{ID: kind, Title: title, Count: n, Next: "bashy household " + kind})
		}
	}
	add("shop", toBuy, fmt.Sprintf("%d to buy", toBuy))
	add("chores", due, plural(due, "chore due", "chores due"))
	add("events", soon, plural(soon, "event this week", "events this week"))
	writeJSON(w, http.StatusOK, map[string]any{"schema": "dhnt.today.app/v1", "app": h.data.Name, "facet": res.Name, "rows": rows})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
