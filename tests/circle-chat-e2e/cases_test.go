package circlechat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/boundary"
	"github.com/qiangli/yoke/pkg/meet"
)

func (g *gate) expectText(t *testing.T, source, output, text string, count int) {
	t.Helper()
	if got := strings.Count(output, text); got != count {
		g.fail(t, "expected %s to contain %q %d time(s), got %d\n%s", source, text, count, got,
			(result{stdout: output}).detail())
	}
}

func (g *gate) refused(t *testing.T, expectation string, r result, code, fix string) {
	t.Helper()
	var exit *exec.ExitError
	if !errors.As(r.err, &exit) || exit.ExitCode() <= 0 || !strings.Contains(r.stderr, code) || !strings.Contains(r.stderr, fix) {
		g.fail(t, "expected %s to exit non-zero with %s and %q: %v\n%s", expectation, code, fix, r.err, r.detail())
	}
}

func (g *gate) invite(t *testing.T, side string) {
	t.Helper()
	g.cli(t, "a", "member", "add", g.owners[side].Email, "--circle", circle)
	g.accept(t, side)
}

func (g *gate) accept(t *testing.T, side string) {
	t.Helper()
	invitations := decode[struct{ Invitations []boundary.Invitation }](t, g, "pending invitations",
		g.cli(t, side, "member", "invitations", "--json"))
	for _, in := range invitations.Invitations {
		if in.FromEmail == g.owners["a"].Email && in.ID != "" {
			g.cli(t, side, "member", "accept", in.ID)
			return
		}
	}
	g.fail(t, "expected owner %s to have an invitation from owner a", side)
}

func (g *gate) sync(t *testing.T, sides ...string) {
	t.Helper()
	for _, side := range sides {
		g.cli(t, side, "contacts", "sync")
	}
}

func (g *gate) verifyOverride(t *testing.T, stdout, stderr string, write bool) {
	t.Helper()
	report := decode[struct {
		Address  string
		Override string `json:"test_override"`
		Pull     bool   `json:"pull_verified"`
		Push     bool   `json:"push_verified"`
	}](t, g, "storage verification report", stdout)
	if report.Address != g.address || report.Override != override || !report.Pull || write && !report.Push ||
		!strings.Contains(stderr, "test override active "+override) {
		g.fail(t, "expected local store verification and the logged %s: %s\n%s", override, stdout, stderr)
	}
	g.evidence.StorageOverride = report.Override
}

func (g *gate) storageRepair(t *testing.T) {
	b := g.owners["b"]
	const text = "circle storage repaired message"
	send := []string{"chat", "send", b.ID, text}
	g.refused(t, "send with no circle repository", g.verb("a", send...),
		"[hub-storage-not-configured]", "bashy fix-hub-storage 'team'")
	g.expectText(t, "B's inbox before storage repair", g.cli(t, "b", "inbox", "--peek"), text, 0)

	ctx, cancel := context.WithTimeout(g.ctx, 90*time.Second)
	defer cancel()
	repaired := make(chan result, 1)
	go func() {
		repaired <- capture(g.command(ctx, "a", false, []string{"BASHY_PRINCIPAL=agent:storage-requester"},
			"fix-hub-storage", circle), nil)
	}()
	// Always join the repair process before the next case can touch its state.
	defer func() {
		cancel()
		if repaired != nil {
			<-repaired
		}
	}()
	answered := false
	for !answered {
		select {
		case r := <-repaired:
			repaired = nil
			g.fail(t, "expected fix-hub-storage to open an ask before it finished: %v\n%s", r.err, r.detail())
		case <-ctx.Done():
			g.fail(t, "expected a circle-storage-address ask that the answering agent could complete: %v", ctx.Err())
		case <-time.After(200 * time.Millisecond):
			r := capture(g.command(ctx, "a", false, nil, "ask", "ls", "--json"), nil)
			raw := g.must(t, "expected the ask CLI to list its pending requests", r)
			requests := decode[struct{ Requests []ask.Request }](t, g, "pending asks", raw)
			for _, req := range requests.Requests {
				if req.Name != "circle-storage-address" {
					continue
				}
				if req.ID == "" || req.Secret || req.Requester.Principal != "agent:storage-requester" ||
					!strings.Contains(req.Prompt, "circle "+circle) {
					g.fail(t, "expected a text address question for %s from the storage requester: %+v", circle, req)
				}
				reply := capture(g.command(ctx, "a", true, []string{"BASHY_PRINCIPAL=agent:storage-approver"},
					"ask", "answer", req.ID), strings.NewReader(g.address+"\n"))
				if reply.err != nil && strings.Contains(reply.stderr, "not ready for an answer") {
					continue
				}
				g.must(t, "expected the answering agent to deliver the fake address through bashy ask answer", reply)
				answered = true
				break
			}
		}
	}
	r := <-repaired
	repaired = nil
	g.must(t, "expected fix-hub-storage to set the store using the answer", r)
	verified := g.verb("a", "profile", "storage", "verify", circle, "--json")
	g.verifyOverride(t, g.must(t, "expected the repaired storage to verify", verified), verified.stderr, false)
	g.sync(t, "a", "b")
	g.cli(t, "a", send...)
	g.expectChat(t, "b", "a", text, 1)
}

func (g *gate) expectChat(t *testing.T, side, peer, text string, count int) {
	t.Helper()
	g.expectText(t, "owner "+side+"'s chat read", g.cli(t, side, "chat", "read", g.owners[peer].ID), text, count)
}

func (g *gate) directChat(t *testing.T) {
	const text = "circle direct hello"
	const reply = "circle direct reply"
	ctx, cancel := context.WithTimeout(g.ctx, 70*time.Second)
	defer cancel()
	r := capture(g.command(ctx, "a", false, []string{"BASHY_AGENT=fixture-sender"}, "chat", "send", g.owners["b"].ID, text), nil)
	g.must(t, "expected A's agent to send a message to B", r)
	for range 2 {
		g.expectText(t, "B's inbox", g.cli(t, "b", "inbox", "--peek"), text, 1)
	}
	g.expectChat(t, "b", "a", text, 1)
	g.cli(t, "b", "chat", "send", g.owners["a"].ID, reply)
	g.expectChat(t, "a", "b", reply, 1)
}

var roomIDLine = regexp.MustCompile(`(?m)^  id[ \t]+([^\s]+)`)

func (g *gate) openBoard(t *testing.T, local string, remote ...string) string {
	t.Helper()
	args := []string{"meet", "open", "--board", "--shared", "--circle", circle, "--topic", "Circle gate board"}
	if local != "" {
		args = append(args, "--participant", local)
	}
	for _, seat := range remote {
		args = append(args, "--participant", seat)
	}
	// stdin is EOF, so open creates the board and exits the REPL without
	// closing the board or starting a turn.
	return g.roomFromOpen(t, g.cli(t, "a", args...))
}

func (g *gate) roomFromOpen(t *testing.T, out string) string {
	t.Helper()
	match := roomIDLine.FindStringSubmatch(out)
	if len(match) != 2 {
		g.fail(t, "expected meet open to announce the new shared room ID: %s", out)
	}
	return match[1]
}

func (g *gate) boardHistory(t *testing.T, side, room string) string {
	t.Helper()
	intake := g.verb(side, "inbox", "--peek")
	g.must(t, "expected "+side+"'s inbox to pull the shared board", intake)
	return g.cli(t, side, "meet", "observe", room, "--follow=false", "--json")
}

func (g *gate) sharedMeet(t *testing.T) {
	const body = "circle board first line"
	room := g.openBoard(t, "", g.owners["b"].name+"@"+g.owners["b"].name)
	g.sharedRoom = room
	g.cli(t, "a", "meet", "tell", room, "--as", g.owners["a"].name, body)
	for range 2 {
		g.expectText(t, "B's shared board transcript", g.boardHistory(t, "b", room), body, 1)
	}
}

// The third account is admitted to the circle by recipient_membership_repair,
// after shared_meet_once opened this room for A and B. The room is then opened
// to a group, and the third account joins that group, so it seats itself on
// its first post with no per-seat invite.
func (g *gate) lateJoiner(t *testing.T) {
	if g.sharedRoom == "" || !g.outsiderAdmitted {
		g.fail(t, "late joiner fixture requires an A/B room opened before the third account joined the circle")
	}
	c := g.owners["outsider"]
	if c.ID == g.owners["a"].ID || c.ID == g.owners["b"].ID {
		g.fail(t, "late joiner fixture requires three distinct accounts")
	}
	const joinGroup = "late-joiners"
	// A opens the already-open shared room to the group.
	g.cli(t, "a", "meet", "invite", g.sharedRoom, "--group", joinGroup)
	const body = "circle board line before third account joined"
	// A can still write to the existing room after C joins the circle.
	g.cli(t, "a", "meet", "tell", g.sharedRoom, "--as", g.owners["a"].name, body)
	g.must(t, "expected the third account's inbox to pull the shared board", g.verb("outsider", "inbox", "--peek"))
	observed := g.verb("outsider", "meet", "observe", g.sharedRoom, "--follow=false", "--json")
	if observed.err != nil || !strings.Contains(observed.stdout, body) {
		g.fail(t, "Step 2 item 1: third account %s joined the circle after room %s opened but cannot observe it; the room has a fixed name@outpost roster and meet has no join verb: %v\n%s", c.ID, g.sharedRoom, observed.err, observed.detail())
	}
	// C is in the circle but not yet in the room's group. Only the circle
	// owner can check the group, so C's post is queued pending admission and
	// the owner's host holds it with the group-named cause and fix.
	const knock = "circle board outsider knock"
	queued := g.verb("outsider", "meet", "tell", g.sharedRoom, "--as", c.name, knock)
	if queued.err != nil || !strings.Contains(queued.stdout+queued.stderr, "pending admission by the circle owner for group "+joinGroup) {
		g.fail(t, "expected the outsider's post to be queued pending admission for group %s: %v\n%s", joinGroup, queued.err, queued.detail())
	}
	held := g.verb("a", "inbox", "--peek")
	if !strings.Contains(held.stdout+held.stderr, "not an active member of group "+joinGroup) ||
		!strings.Contains(held.stdout+held.stderr, "bashy group add "+joinGroup) {
		g.fail(t, "expected the owner's intake to hold the outsider's post with the group-named cause and fix:\n%s", held.detail())
	}
	for _, side := range []string{"a", "b"} {
		g.expectText(t, side+"'s shared board transcript before admission", g.boardHistory(t, side, g.sharedRoom), knock, 0)
	}
	// The circle owner makes C an active member of the group through the
	// same hub group verb a real owner uses.
	g.cli(t, "a", "group", "add", joinGroup, c.Email)
	const reply = "circle board third account reply"
	posted := g.verb("outsider", "meet", "tell", g.sharedRoom, "--as", c.name, reply)
	if posted.err != nil {
		g.fail(t, "Step 2 item 1: third account %s joined the circle after room %s opened but cannot post; the room has a fixed name@outpost roster and meet has no join verb: %v\n%s", c.ID, g.sharedRoom, posted.err, posted.detail())
	}
	g.expectText(t, "A's shared board transcript after late join", g.boardHistory(t, "a", g.sharedRoom), reply, 1)
	for _, side := range []string{"b", "outsider"} {
		g.expectText(t, side+"'s shared board transcript after late join", g.boardHistory(t, side, g.sharedRoom), reply, 1)
	}
}

func (g *gate) retry(t *testing.T) {
	const body = "circle retry unique line"
	send := []string{"chat", "send", g.owners["b"].ID, body}
	g.expectChat(t, "b", "a", body, 0)
	offline := g.repo + ".offline"
	if err := os.Rename(g.repo, offline); err != nil {
		g.fail(t, "expected to take the fixture store offline: %v", err)
	}
	restore := func() {
		if err := os.Rename(offline, g.repo); err != nil {
			g.fail(t, "expected to restore the fixture store: %v", err)
		}
	}
	func() {
		defer restore()
		g.refused(t, "send while the store is offline", g.verb("a", send...),
			"[hub-storage-unreachable]", "bashy profile storage verify")
	}()
	g.expectChat(t, "b", "a", body, 0)
	g.cli(t, "a", send...)
	g.expectChat(t, "b", "a", body, 1)
	g.cli(t, "a", send...)
	g.expectChat(t, "b", "a", body, 2)
	g.expectText(t, "B's inbox after another pull", g.cli(t, "b", "inbox", "--peek"), body, 2)
}

func (g *gate) membership(t *testing.T) {
	c := g.owners["outsider"]
	const body = "circle membership repaired line"
	send := []string{"chat", "send", c.ID, body}
	g.refused(t, "send to an unknown contact", g.verb("a", send...),
		"[recipient-unknown]", "bashy contacts add -- "+c.ID)
	g.cli(t, "a", "contacts", "add", c.ID)
	g.refused(t, "send to a known contact outside the circle", g.verb("a", send...),
		"[recipient-not-in-circle]", "bashy member invite -- "+c.Email)
	g.expectText(t, "C's inbox before membership repair", g.cli(t, "outsider", "inbox", "--peek"), body, 0)
	// The repair invites and immediately checks membership. The second
	// owner still has to accept the invitation through the fake plane.
	repair := g.verb("a", "fix-recipient-membership", c.ID, c.Email, circle)
	if repair.err != nil {
		g.refused(t, "repair's check before the invitation is accepted", repair,
			"[recipient-not-in-circle]", "bashy member invite")
	}
	g.accept(t, "outsider")
	g.sync(t, "a", "outsider")
	g.cli(t, "a", "fix-recipient-membership", c.ID)
	g.cli(t, "a", send...)
	g.expectChat(t, "outsider", "a", body, 1)
}

func (g *gate) refuseUnseated(t *testing.T) {
	const room = "fixture-unseated-room"
	const id = "fixture-unseated-post"
	const body = "circle unseated text must stay out"
	before := g.cli(t, "b", "meet", "list")
	g.expectText(t, "B's room list before intake", before, room, 0)
	clone := filepath.Join(g.scratch, "unseated-injector")
	g.git(t, "clone", g.repo, clone)
	path := "rooms/" + room + "/msg/" + id + ".json"
	file := filepath.Join(clone, filepath.FromSlash(path))
	data, err := json.Marshal(meet.SharedEvent{
		ID: id, RoomID: room, Topic: room, Kind: "message", Body: body, At: time.Now().UTC(),
		Roster: []string{g.owners["b"].name + "@" + g.owners["b"].name},
		From:   g.owners["a"].name + "@" + g.owners["a"].name,
	})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(file), 0755)
	}
	if err == nil {
		err = os.WriteFile(file, data, 0644)
	}
	if err != nil {
		g.fail(t, "expected to write an otherwise valid unseated-sender envelope: %v", err)
	}
	g.git(t, "-C", clone, "add", "--", path)
	g.git(t, "-C", clone, "commit", "-m", "Inject an unseated sender fixture")
	g.git(t, "-C", clone, "push", "origin", "HEAD:main")
	r := g.verb("b", "inbox", "--peek")
	if !strings.Contains(r.stderr, "meet-storage-sender-not-seated") ||
		!strings.Contains(r.stderr, path) || !strings.Contains(r.stderr, "bashy profile storage verify") {
		g.fail(t, "expected B's inbox to report the unseated sender, stored file, and verify command: %v\n%s", r.err, r.detail())
	}
	g.expectText(t, "B's inbox after refusal", r.stdout, body, 0)
	g.expectText(t, "B's room list after refusal", g.cli(t, "b", "meet", "list"), room, 0)
}
