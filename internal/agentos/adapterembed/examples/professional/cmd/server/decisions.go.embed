// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// The decisions contract (dhnt.decisions/v1): each open booking or inquiry
// is a decision the owner makes. The server runs contained and cannot reach
// the owner's chain of command; the bashy console reads GET /decisions.json
// as the owner, raises each decision as an approval request (starting at the
// owner, or at the chain link facets.json names in decisions.at), and posts
// the answer to POST /decisions/{id}. The owner can still decide directly
// with bashy professional confirm|decline ID.

type decisionOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type decision struct {
	ID        string           `json:"id"`
	Title     string           `json:"title"`
	Options   []decisionOption `json:"options"`
	Recommend string           `json:"recommend"`
	At        string           `json:"at,omitempty"`
	Fields    []string         `json:"fields,omitempty"`
}

func (p *practice) decisionsAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.allow(w, r, "bookings", 'u'); !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []decision{}
	for _, req := range p.records.Requests {
		if req.Receipt == nil || req.Receipt.Status != "open" {
			continue
		}
		what := "a request"
		if len(req.Receipt.Lines) > 0 {
			what = req.Receipt.Lines[0].Name
		}
		title := fmt.Sprintf("%s sent an inquiry (%s). Accept it?", req.Name, what)
		if req.Receipt.Kind == "booking" {
			title = fmt.Sprintf("%s books %s at %s. Confirm it?", req.Name, what, req.Receipt.Slot)
		}
		out = append(out, decision{
			ID: req.Receipt.ID, Title: title, Recommend: "confirm", At: p.blueprint.Decisions.At,
			Options: []decisionOption{{ID: "confirm", Label: "Confirm"}, {ID: "decline", Label: "Decline"}},
			Fields:  []string{fmt.Sprintf("total_cents=%d:cents", req.Receipt.Total)},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema": "dhnt.decisions/v1", "decisions": out})
}

// decideAPI applies the owner's answer: confirm (or a plain allow) confirms
// the request, decline (or deny) declines it.
func (p *practice) decideAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.allow(w, r, "bookings", 'u'); !ok {
		return
	}
	var body struct {
		Option string `json:"option"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `Send Content-Type: application/json with {"option":"confirm|decline"}.`, http.StatusUnsupportedMediaType)
		return
	}
	status := map[string]string{"confirm": "confirmed", "allow": "confirmed", "decline": "declined", "deny": "declined"}[strings.ToLower(body.Option)]
	if status == "" {
		http.Error(w, `Answer with option confirm or decline.`, http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	code, msg := p.setStatus(id, status)
	if code != http.StatusOK {
		http.Error(w, msg, code)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": status, "message": msg})
}
