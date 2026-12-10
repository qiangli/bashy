// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Each open request is a decision for the owner: the console reads them as
// the owner and posts the answer back (Sprint 824 S7). Visitors see none.
func TestDecisionsContract(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	p := proWith(t, "")
	h := p.handler()
	id := bookingID("d")
	if w := as(h, "visitor", "", "POST", "/api/bookings", strings.Replace(booking, "%s", id, 1)); w.Code != http.StatusCreated {
		t.Fatalf("visitor booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "GET", "/decisions.json", ""); w.Code != http.StatusForbidden {
		t.Fatalf("visitor read decisions: %d %s", w.Code, w.Body)
	}
	w := as(h, "owner", "", "GET", "/decisions.json", "")
	var doc struct {
		Schema    string     `json:"schema"`
		Decisions []decision `json:"decisions"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Schema != "dhnt.decisions/v1" ||
		len(doc.Decisions) != 1 || doc.Decisions[0].ID != id || doc.Decisions[0].Recommend != "confirm" ||
		doc.Decisions[0].At != "" || !strings.Contains(doc.Decisions[0].Title, "Confirm it?") ||
		len(doc.Decisions[0].Fields) != 1 || doc.Decisions[0].Fields[0] != "total_cents=25000:cents" {
		t.Fatalf("owner decisions: %d %s", w.Code, w.Body)
	}
	if w := as(h, "visitor", "", "POST", "/decisions/"+id, `{"option":"confirm"}`); w.Code != http.StatusForbidden {
		t.Fatalf("visitor answered a decision: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "POST", "/decisions/"+id, `{"option":"maybe"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown option: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "POST", "/decisions/"+id, `{"option":"deny"}`); w.Code != http.StatusOK || p.records.Requests[0].Receipt.Status != "declined" {
		t.Fatalf("deny declines: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/decisions.json", ""); !strings.Contains(w.Body.String(), `"decisions":[]`) {
		t.Fatalf("a decided request is still pending: %s", w.Body)
	}
	// A refused status move leaves the brief unchanged too.
	if w := as(h, "owner", "", "PATCH", "/api/bookings/"+id, `{"status":"confirmed","brief":"changed"}`); w.Code != http.StatusConflict || p.records.Requests[0].Brief == "changed" {
		t.Fatalf("refused update changed the brief: %d %s %q", w.Code, w.Body, p.records.Requests[0].Brief)
	}
}

// facets.json may delegate decisions to a chain link.
func TestDecisionsDelegateLink(t *testing.T) {
	t.Setenv("BASHY_APP_ADDR", "127.0.0.1:1")
	p := proWith(t, "")
	p.blueprint.Decisions.At = "contractor"
	h := p.handler()
	if w := as(h, "visitor", "", "POST", "/api/bookings", strings.Replace(booking, "%s", bookingID("e"), 1)); w.Code != http.StatusCreated {
		t.Fatalf("visitor booking: %d %s", w.Code, w.Body)
	}
	if w := as(h, "owner", "", "GET", "/decisions.json", ""); !strings.Contains(w.Body.String(), `"at":"contractor"`) {
		t.Fatalf("delegate link missing: %s", w.Body)
	}
}
