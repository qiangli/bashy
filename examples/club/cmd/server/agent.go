package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

type receiptLine struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Quantity int    `json:"quantity"`
	Price    int64  `json:"price_cents"`
}

// receipt is a dhnt.order/v1 receipt, the schema the other starters return,
// with kind "rsvp", the event's slot, a zero total, and status going or
// cancelled.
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

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// publicClub is what a visitor's agent reads: the club, upcoming events with
// spots left, announcements and the join and RSVP tools. No member contact
// is ever published.
func (c *club) publicClub(w http.ResponseWriter, r *http.Request) {
	res := c.blueprint.resolve(c.callerOf(r))
	c.mu.Lock()
	defer c.mu.Unlock()
	events, err := c.applyOptions(c.upcoming(), chosenOptions(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"schema": "dhnt.club/v1", "name": c.data.Name, "about": c.data.About, "contact": c.data.Contact,
		"dues_note": c.data.DuesNote, "members": len(c.records.Members), "events": events,
		"announcements": c.announcements(), "join_url": "/api/join", "rsvp_url": "/api/rsvp",
		"records_url": "/api/{kind}", "options": c.blueprint.Options,
		"you":   map[string]any{"facet": res.Name, "can": res.Can, "perspective": c.blueprint.perspective(res.Name)},
		"terms": "Join with a name and contact, then RSVP to events with the same contact. Dues, if any, are paid in person.",
	})
}

func (c *club) joinAPI(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	_ = r.ParseForm()
	if _, ok := c.allow(w, r, "members", 'c'); !ok {
		return
	}
	status, m, msg := c.join(r.PostForm.Get("name"), r.PostForm.Get("contact"))
	if status >= 400 {
		http.Error(w, msg, status)
		return
	}
	writeJSON(w, status, map[string]string{"id": m.ID, "name": m.Name, "joined": m.Joined, "message": msg})
}

// rsvpAPI takes form fields event, contact (the member's) and status
// (going or cancelled) and returns the RSVP's receipt.
func (c *club) rsvpAPI(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	_ = r.ParseForm()
	if _, ok := c.allow(w, r, "rsvps", rsvpOp(r.PostForm.Get("status"))); !ok {
		return
	}
	status, rec, msg := c.respond(r.PostForm.Get("event"), r.PostForm.Get("contact"), r.PostForm.Get("status"))
	if status >= 400 {
		http.Error(w, msg, status)
		return
	}
	writeJSON(w, status, rec)
}

type organizerOp struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Date     string `json:"date"`
	Time     string `json:"time"`
	Place    string `json:"place"`
	Capacity int    `json:"capacity"`
	Note     string `json:"note"`
	Text     string `json:"text"`
	Name     string `json:"name"`
	Contact  string `json:"contact"`
	Event    string `json:"event"`
	Status   string `json:"status"`
}

// organize adds or removes events, announcements and members. Adding with an
// id that already exists returns that entry, so a retry never adds twice.
func (c *club) organize(kind, action string, o organizerOp) (int, any, string) {
	if kind == "members" && action == "add" {
		status, m, msg := c.join(o.Name, o.Contact)
		if status >= 400 {
			return status, nil, msg
		}
		return status, m, msg
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.clone()
	switch kind + "/" + action {
	case "events/add":
		if o.ID == "" {
			o.ID = newID()
		}
		if i := slices.IndexFunc(next.Events, func(e event) bool { return e.ID == o.ID }); i >= 0 {
			return http.StatusOK, next.Events[i], "Already there."
		}
		if o.Title = strings.TrimSpace(o.Title); o.Title == "" || !idPattern.MatchString(o.ID) || !validDate(o.Date) ||
			(o.Time != "" && !timePattern.MatchString(o.Time)) || o.Capacity < 0 {
			return http.StatusBadRequest, nil, "Give a title and date (YYYY-MM-DD), and optionally time (HH:MM), place, capacity (0 for no limit), note and id."
		}
		e := event{ID: o.ID, Title: o.Title, Date: o.Date, Time: o.Time, Place: strings.TrimSpace(o.Place), Capacity: o.Capacity, Note: strings.TrimSpace(o.Note)}
		next.Events = append(next.Events, e)
		return c.commit(next, http.StatusCreated, e, "Event added.")
	case "announcements/add":
		if o.ID == "" {
			o.ID = newID()
		}
		if i := slices.IndexFunc(next.Announcements, func(a announcement) bool { return a.ID == o.ID }); i >= 0 {
			return http.StatusOK, next.Announcements[i], "Already there."
		}
		if o.Text = strings.TrimSpace(o.Text); o.Text == "" || !idPattern.MatchString(o.ID) {
			return http.StatusBadRequest, nil, "Write the announcement in text."
		}
		a := announcement{ID: o.ID, Text: o.Text, At: c.day(0)}
		next.Announcements = append(next.Announcements, a)
		return c.commit(next, http.StatusCreated, a, "Announced.")
	case "events/update":
		i := slices.IndexFunc(next.Events, func(e event) bool { return e.ID == o.ID })
		if i < 0 {
			break
		}
		e := next.Events[i]
		if t := strings.TrimSpace(o.Title); t != "" {
			e.Title = t
		}
		if o.Date != "" {
			e.Date = o.Date
		}
		if o.Time != "" {
			e.Time = o.Time
		}
		if o.Place != "" {
			e.Place = strings.TrimSpace(o.Place)
		}
		if o.Note != "" {
			e.Note = strings.TrimSpace(o.Note)
		}
		if o.Capacity != 0 {
			e.Capacity = max(0, o.Capacity)
		}
		if !validDate(e.Date) || (e.Time != "" && !timePattern.MatchString(e.Time)) {
			return http.StatusBadRequest, nil, "Use a date YYYY-MM-DD and a time HH:MM."
		}
		next.Events[i] = e
		return c.commit(next, http.StatusOK, e, "Event updated.")
	case "announcements/update":
		i := slices.IndexFunc(next.Announcements, func(a announcement) bool { return a.ID == o.ID })
		if i < 0 {
			break
		}
		if o.Text = strings.TrimSpace(o.Text); o.Text == "" {
			return http.StatusBadRequest, nil, "Write the announcement in text."
		}
		next.Announcements[i].Text = o.Text
		return c.commit(next, http.StatusOK, next.Announcements[i], "Announcement updated.")
	case "members/update":
		i := slices.IndexFunc(next.Members, func(m member) bool { return m.ID == o.ID })
		if i < 0 {
			break
		}
		if n := strings.TrimSpace(o.Name); n != "" {
			next.Members[i].Name = n
		}
		if ct := strings.TrimSpace(o.Contact); ct != "" {
			next.Members[i].Contact = ct
		}
		return c.commit(next, http.StatusOK, next.Members[i], "Member updated.")
	case "events/remove":
		n := len(next.Events)
		next.Events = slices.DeleteFunc(next.Events, func(e event) bool { return e.ID == o.ID })
		next.RSVPs = slices.DeleteFunc(next.RSVPs, func(r rsvp) bool { return r.Event == o.ID })
		if n != len(next.Events) {
			return c.commit(next, http.StatusOK, map[string]string{"id": o.ID}, "Event removed with its RSVPs.")
		}
	case "announcements/remove":
		n := len(next.Announcements)
		next.Announcements = slices.DeleteFunc(next.Announcements, func(a announcement) bool { return a.ID == o.ID })
		if n != len(next.Announcements) {
			return c.commit(next, http.StatusOK, map[string]string{"id": o.ID}, "Announcement removed.")
		}
	case "members/remove":
		n := len(next.Members)
		next.Members = slices.DeleteFunc(next.Members, func(m member) bool { return m.ID == o.ID })
		next.RSVPs = slices.DeleteFunc(next.RSVPs, func(r rsvp) bool { return r.Member == o.ID })
		if n != len(next.Members) {
			return c.commit(next, http.StatusOK, map[string]string{"id": o.ID}, "Member removed with their RSVPs.")
		}
	default:
		return http.StatusNotFound, nil, "Use events, announcements or members with add, update or remove."
	}
	return http.StatusNotFound, nil, "No " + kind + " entry has id " + o.ID + ". Run bashy club organizer for current ids."
}

func (c *club) commit(next records, status int, result any, msg string) (int, any, string) {
	if err := c.save(next); err != nil {
		return http.StatusInternalServerError, nil, "Could not save. Check the club data directory and retry."
	}
	return status, result, msg
}

type attendee struct {
	Name    string `json:"name"`
	Contact string `json:"contact"`
}

type organizerEvent struct {
	eventView
	Attendees []attendee `json:"attendees"`
}

type organizerState struct {
	Schema        string           `json:"schema"`
	Name          string           `json:"name"`
	Members       []member         `json:"members"`
	Events        []organizerEvent `json:"events"`
	Announcements []announcement   `json:"announcements"`
	Token         string           `json:"-"`
}

// organizerView is the organizer's whole picture, contacts included. The
// caller holds c.mu.
func (c *club) organizerView() organizerState {
	byID := map[string]member{}
	for _, m := range c.records.Members {
		byID[m.ID] = m
	}
	s := organizerState{Schema: "dhnt.club.organizer/v1", Name: c.data.Name, Members: slices.Clone(c.records.Members),
		Announcements: c.announcements(), Token: c.formToken()}
	if s.Members == nil {
		s.Members = []member{}
	}
	for _, v := range c.upcoming() {
		e := organizerEvent{eventView: v, Attendees: []attendee{}}
		for _, r := range c.records.RSVPs {
			if r.Event == v.ID && r.Receipt.Status == "going" {
				e.Attendees = append(e.Attendees, attendee{byID[r.Member].Name, byID[r.Member].Contact})
			}
		}
		s.Events = append(s.Events, e)
	}
	if s.Events == nil {
		s.Events = []organizerEvent{}
	}
	return s
}

// organizerAPI is the organizer's CLI route. It takes a JSON body: a browser
// cannot send one cross-site without a preflight this server never answers.
func (c *club) organizerAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.allow(w, r, r.PathValue("kind"), actionOp(r.PathValue("action"))); !ok {
		return
	}
	var o organizerOp
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&o) != nil {
		http.Error(w, "Send Content-Type: application/json with a JSON object body, as bashy club does.", http.StatusUnsupportedMediaType)
		return
	}
	status, result, msg := c.organize(r.PathValue("kind"), r.PathValue("action"), o)
	writeJSON(w, status, map[string]any{"message": msg, "result": result})
}

// rsvpOp is the operation an RSVP answer is: going creates, cancelled deletes.
func rsvpOp(status string) byte {
	if status == "cancelled" {
		return 'd'
	}
	return 'c'
}

// actionOp maps an organizer action to its operation.
func actionOp(action string) byte {
	switch action {
	case "add":
		return 'c'
	case "update":
		return 'u'
	case "remove":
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

func readOp(w http.ResponseWriter, r *http.Request) (organizerOp, bool) {
	var o organizerOp
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&o) != nil {
		http.Error(w, "Send Content-Type: application/json with a JSON object body, as bashy club does.", http.StatusUnsupportedMediaType)
		return o, false
	}
	return o, true
}

func (c *club) listAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := c.allow(w, r, kind, 'r'); !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch kind {
	case "events":
		events, err := c.applyOptions(c.upcoming(), chosenOptions(r))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, events)
	case "announcements":
		writeJSON(w, http.StatusOK, c.announcements())
	case "members":
		writeJSON(w, http.StatusOK, append([]member{}, c.records.Members...))
	case "rsvps":
		writeJSON(w, http.StatusOK, append([]rsvp{}, c.records.RSVPs...))
	}
}

func (c *club) createAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := c.allow(w, r, kind, 'c'); !ok {
		return
	}
	o, ok := readOp(w, r)
	if !ok {
		return
	}
	if kind == "rsvps" {
		status, rec, msg := c.respond(o.Event, o.Contact, "going")
		if status >= 400 {
			http.Error(w, msg, status)
			return
		}
		writeJSON(w, status, rec)
		return
	}
	status, result, msg := c.organize(kind, "add", o)
	writeJSON(w, status, map[string]any{"message": msg, "result": result})
}

func (c *club) updateAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := c.allow(w, r, kind, 'u'); !ok {
		return
	}
	o, ok := readOp(w, r)
	if !ok {
		return
	}
	o.ID = r.PathValue("id")
	if kind == "rsvps" {
		status, rec, msg := c.respond(o.ID, o.Contact, o.Status)
		if status >= 400 {
			http.Error(w, msg, status)
			return
		}
		writeJSON(w, status, rec)
		return
	}
	status, result, msg := c.organize(kind, "update", o)
	writeJSON(w, status, map[string]any{"message": msg, "result": result})
}

func (c *club) deleteAPI(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !knownKind(w, kind) {
		return
	}
	if _, ok := c.allow(w, r, kind, 'd'); !ok {
		return
	}
	if kind == "rsvps" {
		status, rec, msg := c.respond(r.PathValue("id"), r.URL.Query().Get("contact"), "cancelled")
		if status >= 400 {
			http.Error(w, msg, status)
			return
		}
		writeJSON(w, status, rec)
		return
	}
	status, result, msg := c.organize(kind, "remove", organizerOp{ID: r.PathValue("id")})
	writeJSON(w, status, map[string]any{"message": msg, "result": result})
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
// facet. A dormant facet gets its fallback's rows, never its own.
func (c *club) today(w http.ResponseWriter, r *http.Request) {
	res := c.blueprint.resolve(c.callerOf(r))
	c.mu.Lock()
	defer c.mu.Unlock()
	events := c.upcoming()
	going := 0
	for _, e := range events {
		going += e.Going
	}
	rows := []todayRow{}
	if len(events) > 0 {
		row := todayRow{ID: "events", Title: plural(len(events), "upcoming event", "upcoming events"), Count: len(events), Next: "bashy club events"}
		if res.can("members", 'r') {
			row.Title += fmt.Sprintf(", %d going", going)
			row.Next = "bashy club organizer"
		}
		rows = append(rows, row)
	}
	if res.can("members", 'r') {
		rows = append(rows, todayRow{ID: "members", Title: plural(len(c.records.Members), "member", "members"), Count: len(c.records.Members), Next: "bashy club list members"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema": "dhnt.today.app/v1", "app": c.data.Name, "facet": res.Name, "rows": rows})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
