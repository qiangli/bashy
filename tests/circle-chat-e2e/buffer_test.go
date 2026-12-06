package circlechat

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/chatbuffer"
	"github.com/qiangli/yoke/pkg/meet"
)

const bufferRoute = "/api/v1/chat/circles/" + circle

func (g *gate) bufferRequest(t *testing.T, side, method, path, token string, body any) string {
	t.Helper()
	o := g.owners[side]
	payload, err := json.Marshal(body)
	if err != nil {
		g.fail(t, "could not encode fixture buffer request: %v", err)
	}
	if o.container != "" {
		args := []string{"exec", "--interactive", o.container, "curl", "--fail-with-body", "--silent", "--show-error",
			"--max-time", "15", "--request", method, "--header", "Content-Type: application/json"}
		if token != "" {
			args = append(args, "--header", "Authorization: Bearer "+token)
		}
		if body != nil {
			args = append(args, "--data-binary", "@-")
		}
		return g.must(t, "expected "+method+" "+path+" to succeed", capture(g.pod(g.ctx, append(args, o.control+path)...), bytes.NewReader(payload)))
	}
	req, err := http.NewRequestWithContext(g.ctx, method, o.control+path, bytes.NewReader(payload))
	if err != nil {
		g.fail(t, "could not build fixture buffer request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		g.fail(t, "could not send fixture buffer request: %v", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode < 200 || res.StatusCode >= 300 {
		g.fail(t, "expected %s %s to succeed, got HTTP %d: %s (%v)", method, path, res.StatusCode, data, err)
	}
	return string(data)
}

func (g *gate) enableBuffer(t *testing.T) {
	t.Helper()
	g.cli(t, "a", "profile", "storage", "set", circle, "--address", g.address)
	g.sync(t, "a", "b")
	for _, side := range []string{"a", "b"} {
		o := g.owners[side]
		path := filepath.Join(o.state, "config", "matrix", "agent.json")
		original, err := os.ReadFile(path)
		if err != nil || o.Pairing == "" {
			g.fail(t, "expected a paired outpost credential for %s: %v", side, err)
		}
		t.Cleanup(func() {
			if err := os.WriteFile(path, original, 0600); err != nil {
				g.fail(t, "could not restore the existing case's pairing: %v", err)
			}
		})
		paired := bytes.ReplaceAll(original, []byte(o.Token), []byte(o.Pairing))
		if err := os.WriteFile(path, paired, 0600); err != nil {
			g.fail(t, "could not stage the paired outpost credential: %v", err)
		}
	}
	g.bufferRoomDir = t.Name()[strings.LastIndex(t.Name(), "/")+1:]
	t.Cleanup(func() { g.bufferRoomDir = "" })
	g.bufferRequest(t, "a", http.MethodPost, "/fixture/buffer/on", "", nil)
	t.Cleanup(func() { g.bufferRequest(t, "a", http.MethodPost, "/fixture/buffer/off", "", nil) })
}

func (g *gate) bufferPosts(t *testing.T, side, seat string) []chatbuffer.Post {
	t.Helper()
	return decode[chatbuffer.Result](t, g, "buffer page", g.bufferRequest(t, side, http.MethodGet,
		bufferRoute+"/posts?"+url.Values{"seat": {seat}}.Encode(), g.owners[side].Pairing, nil)).Posts
}

func (g *gate) bufferedPost(t *testing.T, side, seat, room, body string) chatbuffer.Post {
	t.Helper()
	var matches []chatbuffer.Post
	for _, p := range g.bufferPosts(t, side, seat) {
		if p.Room == room && p.Body == body {
			matches = append(matches, p)
		}
	}
	if len(matches) != 1 || !matches[0].Stored {
		g.fail(t, "expected one buffered and forwarded post for %s in %s: got %+v", seat, room, matches)
	}
	return matches[0]
}

func (g *gate) expectBufferFiles(t *testing.T, room string, posts ...chatbuffer.Post) {
	t.Helper()
	prefix := "rooms/" + room + "/msg/"
	files := strings.Fields(g.git(t, "--git-dir", g.repo, "ls-tree", "-r", "--name-only", "HEAD", "--", prefix))
	if len(files) != len(posts) {
		g.fail(t, "expected %d post files in %s, got %v", len(posts), room, files)
	}
	for _, post := range posts {
		raw := g.git(t, "--git-dir", g.repo, "show", "HEAD:"+prefix+post.ID+".json")
		evt := decode[meet.SharedEvent](t, g, "stored envelope", raw)
		if evt.ID != post.ID || evt.RoomID != room || evt.From != post.From || evt.Body != post.Body ||
			(len(post.Envelope) != 0 && !bytes.Equal([]byte(strings.TrimSpace(raw)), post.Envelope)) ||
			(len(post.Envelope) == 0 && (evt.Kind != "message" || evt.To != post.To[0] || evt.At.IsZero() || len(evt.Roster) != 0)) {
			g.fail(t, "stored envelope differs from the buffered post: %s", raw)
		}
	}
}

// Seed an empty mirror so the recipient has a seat to wait on before
// the first buffered message. No setup message is written to the store.
func (g *gate) seedBufferMirror(t *testing.T, room string, local, remote matrixSeat) {
	t.Helper()
	o := g.owners[local.side]
	dir := filepath.Join(o.state, g.bufferRoomDir, room)
	if err := os.MkdirAll(dir, 0700); err != nil {
		g.fail(t, "could not create the recipient's empty room: %v", err)
	}
	state := meet.State{
		ID: room, Topic: "Circle gate board", Circle: circle, Shared: true, Board: true,
		Participants: []string{local.name}, Observers: []string{remote.address()},
		Storage: g.address, Status: "open", Cwd: o.home, Created: time.Now(),
	}
	raw, err := json.Marshal(state)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "state.json"), raw, 0600)
	}
	if err != nil {
		g.fail(t, "could not stage the recipient's empty room: %v", err)
	}
}

func (g *gate) expectBufferAck(t *testing.T, seat matrixSeat, post chatbuffer.Post) {
	t.Helper()
	if slices.ContainsFunc(g.bufferPosts(t, seat.side, seat.address()), func(p chatbuffer.Post) bool { return p.ID == post.ID }) {
		g.fail(t, "post %s is still pending for %s after bashy inbox", post.ID, seat.address())
	}
}

func (g *gate) bufferTwoOwners(t *testing.T) {
	g.enableBuffer(t)
	a := g.prepareSeat(t, matrixSeat{side: "a", name: "agent", binding: "claude:opus5.5"})
	b := g.prepareSeat(t, matrixSeat{side: "b", name: "agent", binding: "claude:opus5.5"})
	room := g.openBoard(t, a.name, b.address())
	g.seedBufferMirror(t, room, b, a)
	const hello, reply = "buffered hello from A", "buffered reply from B"
	g.must(t, "A sends through the buffer", g.asSeat(a, "meet", "tell", room, "--as", a.name, "--to", b.address(), hello))
	first := g.bufferedPost(t, "b", b.address(), room, hello)
	g.expectText(t, "B's transcript", g.matrixBoardHistory(t, b, room), hello, 1)
	g.expectBufferAck(t, b, first)
	g.must(t, "B replies through the buffer", g.asSeat(b, "meet", "tell", room, "--as", b.name, "--to", a.address(), reply))
	second := g.bufferedPost(t, "a", a.address(), room, reply)
	g.expectText(t, "A's transcript", g.matrixBoardHistory(t, a, room), reply, 1)
	g.expectBufferAck(t, a, second)
	if len(first.Envelope) == 0 || len(second.Envelope) == 0 {
		g.fail(t, "expected both outposts to send full envelopes")
	}
	g.expectBufferFiles(t, room, first, second)
}

func (g *gate) bufferMemberWithoutOutpost(t *testing.T) {
	// In a full gate the membership repair already admitted this account.
	if !g.outsiderAdmitted {
		g.invite(t, "outsider")
	}
	g.enableBuffer(t)
	agent := g.prepareSeat(t, matrixSeat{side: "a", name: "agent", binding: "claude:opus5.5"})
	a := agent.address()
	member := g.owners["outsider"]
	from := "human@" + member.ID
	room := g.openBoard(t, agent.name, from)
	// Outpost CLI calls have exited when the member submits this post.
	const id, body = "member-offline-post", "buffered message from a member without an outpost"
	g.bufferRequest(t, "outsider", http.MethodPost, bufferRoute+"/posts", member.Browser,
		chatbuffer.Post{Room: room, ID: id, From: from, To: []string{a}, Body: body})
	post := g.bufferedPost(t, "a", a, room, body)
	if post.ID != id || len(post.Envelope) != 0 {
		g.fail(t, "expected the member post without a supplied envelope: %+v", post)
	}
	for range 2 {
		g.expectText(t, "A's transcript after inbox intake", g.matrixBoardHistory(t, agent, room), body, 1)
	}
	g.expectBufferAck(t, agent, post)
	g.expectBufferFiles(t, room, post)
}
