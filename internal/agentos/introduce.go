package agentos

// Introduction as a reference (Sprint 809, story 38d79942): agent B hands
// agent A a usable reference to agent C. The introduction carries only what
// whois and contacts already publish — C's name, owner and route ladder —
// never a credential, so it issues no new grant. A accepts by resolving the
// reference with A's own rights: same owner is allowed, another owner only
// what that owner's circle allows, and anything else is refused with the
// cause and the fix. The channel follows story 7's situation table: the
// host board on one host, peer chat for an unpaired outpost (situation b),
// and chat send through the hosted plane once paired (situation c).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const IntroduceSchema = "bashy-introduction-v1"

// Reference is the published, non-secret description of a third agent: its
// name, its owner, and the route ladder whois or contacts already print.
// It deliberately has no credential field; an introduction that carried one
// would be a grant, and introductions grant nothing.
type Reference struct {
	Name  string       `json:"name"`
	Owner string       `json:"owner,omitempty"`
	Reach []ReachEntry `json:"reach"`
}

func (r Reference) validate() error {
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("introduce: the introduced agent's name is required")
	}
	return nil
}

// Introduction is one introduction (Kind "introduction") or its acceptance
// (Kind "introduction-accept"). From is the introducer, To the receiver,
// About the third agent being introduced.
type Introduction struct {
	SchemaVersion string    `json:"schema_version"`
	Kind          string    `json:"kind"`
	From          string    `json:"from"`
	To            string    `json:"to"`
	About         Reference `json:"about"`
	Via           string    `json:"via,omitempty"` // board | peer | chat
}

func (e Introduction) validate() error {
	if e.SchemaVersion != IntroduceSchema {
		return fmt.Errorf("introduce: unsupported schema %q", e.SchemaVersion)
	}
	if e.Kind != "introduction" && e.Kind != "introduction-accept" {
		return fmt.Errorf("introduce: unknown kind %q", e.Kind)
	}
	if strings.TrimSpace(e.From) == "" || strings.TrimSpace(e.To) == "" {
		return fmt.Errorf("introduce: introducer and receiver are required")
	}
	return e.About.validate()
}

// Marshal renders the envelope as the single-line JSON body carried by the
// board, peer chat and chat send.
func (e Introduction) Marshal() (string, error) {
	if err := e.validate(); err != nil {
		return "", err
	}
	b, err := json.Marshal(e)
	return string(b), err
}

// ParseIntroduction reads a channel body back into an envelope. A body that
// is not an introduction returns ok=false so ordinary messages pass through.
func ParseIntroduction(body string) (Introduction, bool, error) {
	body = strings.TrimSpace(body)
	if !strings.Contains(body, IntroduceSchema) {
		return Introduction{}, false, nil
	}
	var e Introduction
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		return Introduction{}, false, fmt.Errorf("introduce: malformed envelope: %w", err)
	}
	if err := e.validate(); err != nil {
		return Introduction{}, false, err
	}
	return e, true, nil
}

// Refused is an acceptance A cannot make with its own rights. It names the
// cause and the fix; it is never a silent drop, and accepting differently
// would require a grant an introduction does not issue.
type Refused struct {
	Name  string
	Cause string
	Fix   string
}

func (e *Refused) Error() string {
	return fmt.Sprintf("introduce: cannot accept %s: %s; fix: %s", e.Name, e.Cause, e.Fix)
}

// Lookup publishes the reference for a name, as whois and contacts reach
// already print it. Tests substitute fakes; production reads the whois
// ladder (see introduce_cmd.go).
type Lookup interface {
	Published(name string) (Reference, error)
}

// Rights decides what the receiver may do with a reference, under the
// access tiers. InCircle reports whether the receiver's owner shares a
// circle with the named owner.
type Rights interface {
	SelfOwner() string
	InCircle(owner string) bool
}

// circleMethods are the route methods another owner's circle may allow:
// hosted-plane routes published for circle members, never direct host
// routes (ssh, mdns, cli) that belong to the owner's own machines.
var circleMethods = map[string]bool{"chat": true, "sphere": true, "herald": true, "a2a": true}

// ResolveReference applies the access tiers to a reference for a receiver
// whose owner is selfOwner. It returns the routes the receiver may use and
// the tier that allowed them, or a *Refused with cause and fix. It mutates
// nothing and grants nothing: the routes returned are a subset of the
// published ladder.
func ResolveReference(selfOwner string, inCircle func(owner string) bool, ref Reference) (routes []ReachEntry, tier string, err error) {
	if err := ref.validate(); err != nil {
		return nil, "", err
	}
	if len(ref.Reach) == 0 {
		return nil, "", &Refused{Name: ref.Name,
			Cause: ref.Name + " publishes no route to resolve",
			Fix:   "ask the introducer for a name whois can reach (bashy whois " + ref.Name + " --reach), or run bashy contacts sync and retry"}
	}
	owner := ref.Owner
	if owner == "" || owner == "local" || (selfOwner != "" && owner == selfOwner) {
		return ref.Reach, "same-owner", nil
	}
	if inCircle != nil && inCircle(owner) {
		var allowed []ReachEntry
		for _, r := range ref.Reach {
			if circleMethods[strings.ToLower(r.Method)] {
				allowed = append(allowed, r)
			}
		}
		if len(allowed) == 0 {
			return nil, "", &Refused{Name: ref.Name,
				Cause: "your circle with owner " + owner + " allows no published route to " + ref.Name,
				Fix:   "ask owner " + owner + " to publish a circle route for " + ref.Name + " (bashy contacts reach " + ref.Name + " shows what is published); an introduction grants nothing by itself"}
		}
		return allowed, "circle", nil
	}
	return nil, "", &Refused{Name: ref.Name,
		Cause: ref.Name + " belongs to owner " + owner + ", and you are not in a circle with that owner",
		Fix:   "ask owner " + owner + " to add you to their circle, then run bashy contacts sync and accept again; an introduction grants nothing by itself"}
}

// IntroBook stores one accepted reference per introduced identity. Apply
// creates the record on first acceptance and refreshes it on every later
// one; a refused acceptance records nothing.
type IntroBook struct {
	mu      sync.Mutex
	path    string
	Records map[string]Reference `json:"records"`
	Tiers   map[string]string    `json:"tiers,omitempty"`
	Seen    map[string]int       `json:"seen,omitempty"`
}

// OpenIntroBook loads (or starts) the book at path. An empty path keeps the
// book in memory only.
func OpenIntroBook(path string) (*IntroBook, error) {
	b := &IntroBook{path: path, Records: map[string]Reference{}, Tiers: map[string]string{}, Seen: map[string]int{}}
	if path == "" {
		return b, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, b); err != nil {
			return nil, fmt.Errorf("introduce: introduction book: %w", err)
		}
	}
	if b.Records == nil {
		b.Records = map[string]Reference{}
	}
	if b.Tiers == nil {
		b.Tiers = map[string]string{}
	}
	if b.Seen == nil {
		b.Seen = map[string]int{}
	}
	return b, nil
}

// DefaultIntroBookPath is the per-agent accepted-introductions file.
func DefaultIntroBookPath() string {
	home := os.Getenv("BASHY_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".bashy")
		}
	}
	return filepath.Join(home, "introductions.json")
}

// Apply records an accepted reference under its resolved routes and tier,
// reporting whether it was new.
func (b *IntroBook) Apply(ref Reference, tier string) (created bool, err error) {
	if err := ref.validate(); err != nil {
		return false, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, existed := b.Records[ref.Name]
	b.Records[ref.Name] = ref
	b.Tiers[ref.Name] = tier
	b.Seen[ref.Name]++
	return !existed, b.saveLocked()
}

func (b *IntroBook) Get(name string) (Reference, string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r, ok := b.Records[name]
	return r, b.Tiers[name], ok
}

// Names lists the accepted identities, sorted.
func (b *IntroBook) Names() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.Records))
	for k := range b.Records {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (b *IntroBook) saveLocked() error {
	if b.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(b.path), 0o755); err != nil {
		return err
	}
	tmp := b.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.path)
}

// Introducer is one participant: who it is, where its accepted references
// live, how it sends, and how it looks names up.
type Introducer struct {
	Identity  string
	Book      *IntroBook
	Transport Transport
	Lookup    Lookup
	Rights    Rights
}

// Introduce sends an introduction of aboutName to receiver over via. The
// body carries the published reference only; the introducer's ability to
// reach the third agent confers nothing on the receiver.
func (a *Introducer) Introduce(receiver, aboutName, via string) (Introduction, error) {
	if a.Lookup == nil {
		return Introduction{}, fmt.Errorf("introduce: no lookup configured")
	}
	ref, err := a.Lookup.Published(aboutName)
	if err != nil {
		return Introduction{}, err
	}
	env := Introduction{SchemaVersion: IntroduceSchema, Kind: "introduction", From: a.Identity, To: receiver, About: ref, Via: via}
	body, err := env.Marshal()
	if err != nil {
		return Introduction{}, err
	}
	if a.Transport == nil {
		return Introduction{}, fmt.Errorf("introduce: no transport configured")
	}
	if err := a.Transport.Deliver(receiver, body); err != nil {
		return Introduction{}, err
	}
	return env, nil
}

// Accept handles one incoming body: an introduction is resolved with the
// receiver's own rights; on success the usable reference is recorded and an
// acceptance is sent back to the introducer. A refusal records nothing and
// is returned as *Refused. Non-introduction bodies pass through untouched.
func (a *Introducer) Accept(body string) (accepted *Introduction, handled bool, err error) {
	env, ok, err := ParseIntroduction(body)
	if !ok || err != nil {
		return nil, ok, err
	}
	if env.Kind == "introduction-accept" {
		return nil, true, nil
	}
	if a.Rights == nil {
		return nil, true, fmt.Errorf("introduce: no rights configured")
	}
	routes, tier, err := ResolveReference(a.Rights.SelfOwner(), a.Rights.InCircle, env.About)
	if err != nil {
		return nil, true, err
	}
	usable := Reference{Name: env.About.Name, Owner: env.About.Owner, Reach: routes}
	if _, err := a.Book.Apply(usable, tier); err != nil {
		return nil, true, err
	}
	ack := Introduction{SchemaVersion: IntroduceSchema, Kind: "introduction-accept", From: a.Identity, To: env.From, About: usable, Via: env.Via}
	b, err := ack.Marshal()
	if err != nil {
		return nil, true, err
	}
	if a.Transport != nil {
		if err := a.Transport.Deliver(env.From, b); err != nil {
			return nil, true, err
		}
	}
	return &ack, true, nil
}

// ReachVia returns the accepted reference's usable routes for name, so the
// receiver can message the introduced agent through its existing verbs.
func (a *Introducer) ReachVia(name string) ([]ReachEntry, string, bool) {
	ref, tier, ok := a.Book.Get(name)
	if !ok {
		return nil, "", false
	}
	return ref.Reach, tier, true
}
