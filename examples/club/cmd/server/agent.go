package main

import (
	"encoding/json"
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
func (c *club) publicClub(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"schema": "dhnt.club/v1", "name": c.data.Name, "about": c.data.About, "contact": c.data.Contact,
		"dues_note": c.data.DuesNote, "members": len(c.records.Members), "events": c.upcoming(),
		"announcements": c.announcements(), "join_url": "/api/join", "rsvp_url": "/api/rsvp",
		"terms": "Join with a name and contact, then RSVP to events with the same contact. Dues, if any, are paid in person.",
	})
}

func (c *club) joinAPI(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	_ = r.ParseForm()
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
		return http.StatusNotFound, nil, "Use events, announcements or members with add or remove."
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
	if !c.authorized(w, r) {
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
