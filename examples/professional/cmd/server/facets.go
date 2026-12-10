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
)

// The facet blueprint. Every caller is one facet of the practice (owner, a
// member's group, member, visitor); each facet may create, read, update or
// delete each kind of record as facets.json says. A facet marked dormant
// answers as its fallback until a wish sets it active; nothing else has to
// change. The blueprint is data, so the owner shapes it like any content.

// kinds are the record kinds an agent can operate on.
var kinds = []string{"bookings", "inquiries"}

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
	// Decisions configures who decides a request (decisions.go): the owner,
	// unless "at" names a chain link the owner delegates to.
	Decisions struct {
		At string `json:"at"`
	} `json:"decisions"`
	Options []visitorOption `json:"visitor_options"`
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
// standalone, the PRO_PASSCODE sign-in (user pro) makes the caller the owner
// and anyone else is a visitor; facet headers are ignored there.
func (p *practice) callerOf(r *http.Request) caller {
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
	if p.passcode != "" {
		if user, password, ok := r.BasicAuth(); ok {
			actual, expected := sha256.Sum256([]byte(password)), sha256.Sum256([]byte(p.passcode))
			if user == "pro" && subtle.ConstantTimeCompare(actual[:], expected[:]) == 1 {
				return caller{Facet: "owner", Principal: "pro"}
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
		r := b.resolveNamed(f)
		r.Dormant = &dormant
		return r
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

var opNames = map[byte]string{'c': "create", 'r': "read", 'u': "update", 'd': "delete"}

// allow checks one operation for the request's caller. A refusal says who
// the caller is and how the operation becomes possible: by signing in, by
// the owner, or by a wish that activates the dormant facet or changes
// facets.json.
func (p *practice) allow(w http.ResponseWriter, r *http.Request, kind string, op byte) (resolved, bool) {
	res := p.blueprint.resolve(p.callerOf(r))
	if res.Dormant != nil {
		w.Header().Set("X-Professional-Dormant-Facet", res.Dormant.Name)
	}
	if res.can(kind, op) {
		return res, true
	}
	msg := fmt.Sprintf("As %s you cannot %s %s.", res.Name, opNames[op], kind)
	switch {
	case res.Dormant != nil && strings.IndexByte(res.Dormant.Can[kind], op) >= 0:
		msg += fmt.Sprintf(" Your %s facet would allow it but is dormant; the owner activates it with: bashy shape wish professional %q", res.Dormant.Name, res.Dormant.Activate)
	case !underConsole() && p.passcode != "":
		msg += " The professional signs in with user pro and PRO_PASSCODE (bashy professional --passcode-stdin)."
	default:
		msg += " Ask the owner, or the owner grants it by a wish that changes cmd/server/facets.json."
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, msg, http.StatusForbidden)
	return res, false
}

// applyOptions filters services by the visitor's chosen options; unknown
// ids are refused so a typo does not silently show everything.
func (p *practice) applyOptions(services []service, chosen []string) ([]service, error) {
	for _, id := range chosen {
		if !slices.ContainsFunc(p.blueprint.Options, func(o visitorOption) bool { return o.ID == id }) {
			return nil, fmt.Errorf("unknown option %q; the owner offers %s (see options in /pro.json)", id, p.optionIDs())
		}
	}
	out := []service{}
	for _, s := range services {
		if slices.Contains(chosen, "bookable") && !s.Bookable {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

func (p *practice) optionIDs() string {
	var ids []string
	for _, o := range p.blueprint.Options {
		ids = append(ids, o.ID)
	}
	return strings.Join(ids, ", ")
}

func chosenOptions(r *http.Request) []string {
	var out []string
	for _, v := range r.URL.Query()["options"] {
		for _, id := range strings.Split(v, ",") {
			if id = strings.TrimSpace(id); id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}
