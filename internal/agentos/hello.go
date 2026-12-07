package agentos

// Hello as data (Sprint 809, story 5d3c2a66): a fixed greeting between two
// agents. A hello is a bashy-hello-v1 envelope, never prose: the reply has
// one fixed shape (identity, tool and model, capabilities, reach). It rides
// the existing channels — the host board (bashy mb send) on one host, peer
// chat (bashy chat send) elsewhere. Receiving a hello creates or refreshes
// the sender's contact record; sending one to a tool that is not running
// fails with the one-shot form instead of leaving a message nobody answers.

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

const HelloSchema = "bashy-hello-v1"

// ReachEntry is one way to reach an agent: a method and its address, as in
// the bashy-whois-v1 contact ladder.
type ReachEntry struct {
	Method  string `json:"method"`
	Address string `json:"address"`
}

// Card is the fixed hello/reply shape. Every field is data an agent can act
// on without reading prose.
type Card struct {
	Identity     string       `json:"identity"`
	Tool         string       `json:"tool"`
	Model        string       `json:"model"`
	Capabilities []string     `json:"capabilities"`
	Reach        []ReachEntry `json:"reach"`
}

// Envelope is one hello (Kind "hello") or its answer (Kind "hello-reply").
type Envelope struct {
	SchemaVersion string `json:"schema_version"`
	Kind          string `json:"kind"`
	From          Card   `json:"from"`
	To            string `json:"to"`
	Via           string `json:"via,omitempty"` // board | chat
}

func (c Card) validate() error {
	if strings.TrimSpace(c.Identity) == "" || strings.TrimSpace(c.Tool) == "" {
		return fmt.Errorf("hello: identity and tool are required")
	}
	return nil
}

func (e Envelope) validate() error {
	if e.SchemaVersion != HelloSchema {
		return fmt.Errorf("hello: unsupported schema %q", e.SchemaVersion)
	}
	if e.Kind != "hello" && e.Kind != "hello-reply" {
		return fmt.Errorf("hello: unknown kind %q", e.Kind)
	}
	if strings.TrimSpace(e.To) == "" {
		return fmt.Errorf("hello: recipient is required")
	}
	return e.From.validate()
}

// Marshal renders the envelope as the single-line JSON body carried by the
// board and by peer chat.
func (e Envelope) Marshal() (string, error) {
	if err := e.validate(); err != nil {
		return "", err
	}
	b, err := json.Marshal(e)
	return string(b), err
}

// ParseHello reads a channel body back into an envelope. A body that is not
// a hello returns ok=false so ordinary messages pass through untouched.
func ParseHello(body string) (Envelope, bool, error) {
	body = strings.TrimSpace(body)
	if !strings.Contains(body, HelloSchema) {
		return Envelope{}, false, nil
	}
	var e Envelope
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		return Envelope{}, false, fmt.Errorf("hello: malformed envelope: %w", err)
	}
	if err := e.validate(); err != nil {
		return Envelope{}, false, err
	}
	return e, true, nil
}

// Reply builds the fixed answer to a hello: the receiver's own card,
// addressed back to the sender.
func (e Envelope) Reply(self Card) (Envelope, error) {
	r := Envelope{SchemaVersion: HelloSchema, Kind: "hello-reply", From: self, To: e.From.Identity, Via: e.Via}
	if err := r.validate(); err != nil {
		return Envelope{}, err
	}
	return r, nil
}

// NotRunning reports that the other tool cannot answer. OneShot is the
// command that reaches it once, without a live session.
type NotRunning struct {
	Name    string
	OneShot string
}

func (e *NotRunning) Error() string {
	return fmt.Sprintf("hello: %s is not running, so it cannot answer; reach it once with: %s", e.Name, e.OneShot)
}

// OneShotForm is the one-shot command offered when a tool is not running.
func OneShotForm(name string) string {
	tool := name
	if i := strings.Index(name, ":"); i > 0 {
		tool = name[:i]
	}
	return fmt.Sprintf("bashy chat --agent %s -m %q", tool, "hello")
}

// Transport carries one envelope body to a named agent. The board and peer
// chat are the two implementations; tests substitute fakes.
type Transport interface {
	Deliver(to, body string) error
}

// Presence reports whether a named tool can answer right now.
type Presence interface {
	Running(name string) bool
}

// ContactBook stores one record per identity. Apply creates the record on
// first hello and refreshes it on every later one.
type ContactBook struct {
	mu      sync.Mutex
	path    string
	Records map[string]Card `json:"records"`
	Seen    map[string]int  `json:"seen,omitempty"`
}

// OpenContactBook loads (or starts) the book at path. An empty path keeps
// the book in memory only.
func OpenContactBook(path string) (*ContactBook, error) {
	b := &ContactBook{path: path, Records: map[string]Card{}, Seen: map[string]int{}}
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
			return nil, fmt.Errorf("hello: contact book: %w", err)
		}
	}
	if b.Records == nil {
		b.Records = map[string]Card{}
	}
	if b.Seen == nil {
		b.Seen = map[string]int{}
	}
	return b, nil
}

// DefaultContactBookPath is the per-agent contact record file.
func DefaultContactBookPath() string {
	home := os.Getenv("BASHY_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".bashy")
		}
	}
	return filepath.Join(home, "hello-contacts.json")
}

// Apply creates or refreshes the record for card.Identity and reports
// whether it was new.
func (b *ContactBook) Apply(card Card) (created bool, err error) {
	if err := card.validate(); err != nil {
		return false, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, existed := b.Records[card.Identity]
	b.Records[card.Identity] = card
	b.Seen[card.Identity]++
	return !existed, b.saveLocked()
}

func (b *ContactBook) Get(identity string) (Card, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, ok := b.Records[identity]
	return c, ok
}

// Identities lists the recorded identities, sorted.
func (b *ContactBook) Identities() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.Records))
	for k := range b.Records {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (b *ContactBook) saveLocked() error {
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

// Agent is one participant: its card, its book, and how it is reached.
type Agent struct {
	Card      Card
	Book      *ContactBook
	Transport Transport
	Presence  Presence
}

// SendHello delivers a hello to name and returns the envelope sent. When the
// other tool is not running it sends nothing and returns *NotRunning.
func (a *Agent) SendHello(name, via string) (Envelope, error) {
	if a.Presence != nil && !a.Presence.Running(name) {
		return Envelope{}, &NotRunning{Name: name, OneShot: OneShotForm(name)}
	}
	env := Envelope{SchemaVersion: HelloSchema, Kind: "hello", From: a.Card, To: name, Via: via}
	body, err := env.Marshal()
	if err != nil {
		return Envelope{}, err
	}
	if a.Transport == nil {
		return Envelope{}, fmt.Errorf("hello: no transport configured")
	}
	if err := a.Transport.Deliver(name, body); err != nil {
		return Envelope{}, err
	}
	return env, nil
}

// ReceiveHello handles one incoming body: a hello refreshes the sender's
// contact record and is answered with the fixed reply shape; a hello-reply
// refreshes the replier's record and is not answered again.
func (a *Agent) ReceiveHello(body string) (reply string, handled bool, err error) {
	env, ok, err := ParseHello(body)
	if !ok || err != nil {
		return "", ok, err
	}
	if _, err := a.Book.Apply(env.From); err != nil {
		return "", true, err
	}
	if env.Kind == "hello-reply" {
		return "", true, nil
	}
	r, err := env.Reply(a.Card)
	if err != nil {
		return "", true, err
	}
	b, err := r.Marshal()
	if err != nil {
		return "", true, err
	}
	if a.Transport != nil {
		if err := a.Transport.Deliver(env.From.Identity, b); err != nil {
			return "", true, err
		}
	}
	return b, true, nil
}
