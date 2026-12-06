package circlechat

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/weave"
)

const relayRepo = "example.invalid/sandbox/circle-relay"

func registerRelayFixture(mux *http.ServeMux, token string) {
	// The pairing/invitation fixture does not serve the owned-peers board or
	// repo session feed. Keep the stand-in at the HTTP boundary so send,
	// admission, intake, and transcript persistence are all Bashy code.
	bearer := "Bearer " + token
	write := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(value)
	}
	authorized := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != bearer {
				http.Error(w, "fixture account does not own the relay session", http.StatusForbidden)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /api/v1/peers", func(w http.ResponseWriter, r *http.Request) {
		var peers []fleet.PeerEntry
		if r.Header.Get("Authorization") == bearer {
			for _, side := range []string{"b", "c"} {
				peers = append(peers, fleet.PeerEntry{Host: outpostName(side), Owned: true})
			}
		}
		write(w, map[string]any{"peers": peers})
	})
	task := weave.TaskSummary{ID: "fixture-relay", TargetRepo: relayRepo, Status: "open", Role: "owner"}
	path := "/api/v1/tasks/" + task.ID
	mux.HandleFunc("GET /api/v1/tasks", authorized(func(w http.ResponseWriter, r *http.Request) {
		if repo := r.URL.Query().Get("repo"); repo != "" {
			sessions := []weave.RepoSession{}
			if repo == relayRepo {
				sessions = append(sessions, weave.RepoSession{Task: task})
			}
			write(w, weave.RepoSessions{Repo: repo, Sessions: sessions})
			return
		}
		write(w, weave.ListTasksResponse{Tasks: []weave.TaskSummary{task}})
	}))
	var mu sync.Mutex
	var events []weave.Event
	appendEvent := func(kind, summary string, detail json.RawMessage) weave.Event {
		mu.Lock()
		defer mu.Unlock()
		ev := weave.Event{ID: strconv.Itoa(len(events) + 1), Kind: kind, Summary: summary, Detail: detail, Created: time.Now().UTC()}
		events = append(events, ev)
		return ev
	}
	mux.HandleFunc("POST "+path+"/join", authorized(func(w http.ResponseWriter, r *http.Request) {
		var req weave.JoinReq
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Participant == "" {
			http.Error(w, "expected a participant", http.StatusBadRequest)
			return
		}
		detail, _ := json.Marshal(req)
		appendEvent("join", req.Participant+" joined", detail)
		write(w, weave.JoinResponse{})
	}))
	mux.HandleFunc("POST "+path+"/events", authorized(func(w http.ResponseWriter, r *http.Request) {
		var req weave.AppendEventReq
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Kind != weave.MessageEventKind {
			http.Error(w, "expected a message relay event", http.StatusBadRequest)
			return
		}
		write(w, appendEvent(req.Kind, req.Summary, req.Detail))
	}))
	mux.HandleFunc("GET "+path+"/events", authorized(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		start, _ := strconv.Atoi(r.URL.Query().Get("since"))
		if start < 0 || start > len(events) {
			http.Error(w, "unknown relay cursor", http.StatusBadRequest)
			return
		}
		write(w, weave.EventsResponse{Events: events[start:], Cursor: strconv.Itoa(len(events))})
	}))
}

func (g *gate) twoHostRelay(t *testing.T) {
	sender := g.prepareSeat(t, matrixSeat{side: "b", name: "claude", binding: "claude:opus5.5"})
	reader := g.prepareSeat(t, matrixSeat{side: "c", name: "codex", binding: "codex:gpt5.6-sol"})
	for _, seat := range []matrixSeat{sender, reader} {
		o := g.owners[seat.side]
		repo := filepath.Join(o.state, "relay")
		g.git(t, "init", repo)
		g.git(t, "-C", repo, "remote", "add", "origin", "https://"+relayRepo+".git")
		o.workdir = filepath.Join(o.home, "relay")
		t.Cleanup(func() { o.workdir = "" })
		g.must(t, "expected a paired repo session for "+seat.address(), g.asSeat(seat, "inbox", "--peek"))
	}
	const mail = "paired hosts direct relay check"
	const post = "paired hosts shared board relay check"
	g.must(t, "expected bashy mb send to relay to "+reader.address(), g.asSeat(sender, "mb", "send", reader.address(), mail))
	for range 2 {
		out := g.must(t, "expected the second host to read relayed mail", g.asSeat(reader, "inbox", "--peek"))
		g.expectText(t, "second host's inbox", out, mail, 1)
	}
	out := g.must(t, "expected a shared board on the repo relay", g.asSeat(sender, "meet", "open",
		"--board", "--shared", "--topic", "Paired relay", "--participant", sender.name, "--participant", reader.address()))
	room := g.roomFromOpen(t, out)
	g.must(t, "expected meet tell to relay a shared board post", g.asSeat(sender, "meet", "tell", room, "--as", sender.name, post))
	for range 2 {
		out := g.matrixBoardHistory(t, reader, room)
		g.expectBoardSpeaker(t, reader, sender, out, post)
	}
}
