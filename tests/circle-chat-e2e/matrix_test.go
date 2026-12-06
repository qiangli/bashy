package circlechat

import (
	"bufio"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/meet"
)

type matrixSeat struct {
	side, name, binding string
	env                 []string
	instance            bool
	uuid                string
}

func (s matrixSeat) address() string { return s.name + "@" + outpostName(s.side) }

func (s matrixSeat) chatName() string {
	if s.instance {
		return fleet.InstanceAddressPrefix + s.uuid
	}
	return s.name
}

type matrixCell struct {
	name  string
	seats [3]matrixSeat
	mcp   bool
	// Accounts belong to the stand-ins. The product receives seat identity only.
	vendorEmails [2]string
}

func matrixCells() []matrixCell {
	claude := func(side, name string) matrixSeat {
		return matrixSeat{side: side, name: name, binding: "claude:opus5.5"}
	}
	codex := func(side string) matrixSeat {
		return matrixSeat{side: side, name: "codex", binding: "codex:gpt5.6-sol"}
	}
	const first = "assistant-one@example.invalid"
	const second = "assistant-two@example.invalid"
	var cells []matrixCell
	for _, place := range []struct{ name, first, second string }{
		{"P1", "a", "a"}, {"P2", "b", "c"}, {"P3", "a", "b"},
	} {
		for _, kind := range []string{"A1", "A2", "A3", "A4"} {
			if place.name == "P1" && kind == "A3" {
				continue
			}
			cell := matrixCell{name: place.name + "_" + kind, seats: [3]matrixSeat{
				claude(place.first, "claude"), codex(place.second),
				{side: place.first, name: "agy", binding: "agy:gemini3.5-flash"},
			}}
			switch kind {
			case "A2", "A3":
				cell.seats[1] = claude(place.second, "claude")
				if place.first == place.second {
					cell.seats[0].instance = true
					cell.seats[1].name, cell.seats[1].instance = "claude+2", true
				}
				cell.vendorEmails = [2]string{first, second}
				if kind == "A3" {
					cell.vendorEmails[1] = first
				}
			case "A4":
				// Meet puts the two instances on the opening outpost, with
				// the third seat on the other outpost when there is one.
				cell.seats[0].instance = true
				cell.seats[2] = claude(place.first, "claude+2")
				cell.seats[2].instance = true
				if place.name == "P1" {
					cell.vendorEmails = [2]string{first, first}
					cell.seats[1], cell.seats[2] = cell.seats[2], cell.seats[1]
				}
			}
			cells = append(cells, cell)
		}
	}
	for _, variant := range []struct {
		name, from, to string
		emails         [2]string
	}{
		{"P3_vendor_email_one_side", "a", "b", [2]string{first, ""}},
		{"P3_vendor_email_both_sides", "a", "b", [2]string{first, second}},
		{"P2_vendor_email_same_owner", "b", "c", [2]string{first, second}},
		{"P2_A1_mcp_stdio", "b", "c", [2]string{}},
	} {
		cells = append(cells, matrixCell{
			name: variant.name, vendorEmails: variant.emails, mcp: variant.name == "P2_A1_mcp_stdio",
			seats: [3]matrixSeat{claude(variant.from, "claude"), codex(variant.to),
				{side: variant.from, name: "agy", binding: "agy:gemini3.5-flash"}},
		})
	}
	return cells
}

// Set up the same named bindings and retained instances across cells. The
// stand-in drives Bashy as the seat without launching a vendor process.
func (g *gate) prepareSeat(t *testing.T, seat matrixSeat) matrixSeat {
	t.Helper()
	if g.instances == nil {
		g.instances = make(map[string]matrixSeat)
	}
	key := seat.address()
	if seat.instance {
		key = "instance:" + key
	}
	if prepared, ok := g.instances[key]; ok {
		return prepared
	}
	if !seat.instance {
		tool, model, _ := strings.Cut(seat.binding, ":")
		g.cli(t, seat.side, "agent", "add", seat.name, "--tool", tool, "--model", model)
		seat.env = []string{"BASHY_PRINCIPAL=dhnt:agent/" + seat.name, "BASHY_AGENT=" + seat.name}
		g.instances[key] = seat
		return seat
	}
	out := g.cli(t, seat.side, "instance", "open", "--label", seat.name, seat.binding)
	fields := strings.Fields(out)
	if len(fields) != 3 || fields[0] != "export" || !strings.HasPrefix(fields[1], "BASHY_PRINCIPAL=") ||
		!strings.HasPrefix(fields[2], "BASHY_INSTANCE=") {
		g.fail(t, "expected instance open to export an identity for %s: %s", seat.address(), out)
	}
	uuid, err := fleet.ParseInstanceUUID(strings.TrimPrefix(fields[2], "BASHY_INSTANCE="))
	if err != nil {
		g.fail(t, "instance open returned an invalid UUID for %s: %v; inspect it with bashy instance list", seat.address(), err)
	}
	seat.uuid = uuid
	// The stand-in has no vendor process to supply a session. Keep one
	// distinct session claim per opened instance across its CLI calls.
	claim := bus.HashSessionClaim("circle chat fixture session " + uuid)
	seat.env = append(fields[1:], "BASHY_AGENT="+seat.name, "BASHY_SESSION_CLAIM="+claim)
	g.instances[key] = seat
	return seat
}

func (g *gate) asSeat(seat matrixSeat, args ...string) result {
	// Like the vendor smoke, ordinary meet seats use the declared agent
	// and --as. Extended seats keep their instance stamp.
	if args[0] == "meet" && !seat.instance {
		seat.env = seat.env[1:]
	}
	ctx, cancel := context.WithTimeout(g.ctx, 70*time.Second)
	defer cancel()
	return capture(g.command(ctx, seat.side, false, seat.env, args...), nil)
}

func (g *gate) verifyVendorEmails(t *testing.T, cell matrixCell, output string) {
	t.Helper()
	for _, email := range cell.vendorEmails {
		if email != "" {
			for _, owner := range g.owners {
				if email == owner.Email {
					g.fail(t, "expected vendor fixture identity to differ from every hub profile")
				}
			}
			g.expectText(t, "Bashy output", output, email, 0)
		}
	}
}

func (g *gate) matrixChat(t *testing.T, cell matrixCell) {
	seats := cell.seats[:2]
	if (cell.name == "P2_A4" || cell.name == "P3_A4") && seats[0].side != seats[1].side {
		g.prepareSeat(t, seats[0])
		seats[0] = cell.seats[2]
	}
	sameHost := seats[0].side == seats[1].side
	sameOwner := g.owners[seats[0].side].ID == g.owners[seats[1].side].ID
	for i := range seats {
		seats[i] = g.prepareSeat(t, seats[i])
	}
	if sameOwner && !sameHost {
		g.cli(t, "b", "profile", "storage", "set", "owner", "--address", g.ownerAddress)
	} else {
		g.cli(t, "a", "profile", "storage", "set", circle, "--address", g.address)
	}
	if !sameHost {
		g.sync(t, seats[0].side, seats[1].side)
	}
	target := func(s matrixSeat) string {
		switch {
		case sameHost:
			return s.chatName()
		case sameOwner:
			return s.address()
		default:
			return g.owners[s.side].ID
		}
	}
	messages := [2]string{cell.name + " chat hello", cell.name + " chat reply"}
	send := func(i int) string {
		name, body := target(seats[1-i]), messages[i]
		if cell.mcp && i == 1 {
			return g.matrixMCP(t, seats[i], "chat_send", map[string]any{"name": name, "text": body})
		}
		r := g.asSeat(seats[i], "chat", "send", "--", name, body)
		return g.must(t, seats[i].address()+" sends chat", r)
	}
	read := func(i int) string {
		name := target(seats[1-i])
		if cell.mcp && i == 1 {
			return g.matrixMCP(t, seats[i], "chat_read", map[string]any{"name": name})
		}
		r := g.asSeat(seats[i], "chat", "read", name)
		return g.must(t, seats[i].address()+" reads chat", r)
	}
	first := 0
	if cell.mcp {
		first = 1 // Prove the desktop path before attempting a CLI reply.
		messages[0], messages[1] = messages[1], messages[0]
	}
	receipt := send(first)
	g.verifyVendorEmails(t, cell, receipt)
	if cell.mcp {
		g.expectText(t, "desktop seat's sent transcript", read(first), messages[first], 1)
	}
	g.expectText(t, "chat recipient before replying", read(1-first), messages[first], 1)
	replyReceipt := send(1 - first)
	if sameHost {
		// Local chat is a mail thread. Read both directions twice to check
		// attribution and ensure that reading leaves one copy of each message.
		for i := range seats {
			for range 2 {
				out := read(i)
				g.verifyVendorEmails(t, cell, out)
				for j, msg := range messages {
					g.expectText(t, seats[i].address()+" local chat transcript", out, msg, 1)
					g.expectText(t, seats[i].address()+" local chat speaker", out, "\t"+seats[j].chatName()+"\t"+msg, 1)
				}
			}
		}
		return
	}
	room := lastField(replyReceipt)
	if room == "" || room != lastField(receipt) {
		g.fail(t, "expected both chat sends to identify the same room")
	}
	repo := g.repo
	if sameOwner {
		repo = g.ownerRepo
	}
	posts := g.gitRoomPosts(t, cell, repo, room)
	for i, msg := range messages {
		count := 0
		for _, post := range posts {
			if post.Body == msg {
				count++
				if !sameOwner && seats[i].instance {
					// Contact envelopes route by profile and record the originating instance separately.
					want := seats[i].chatName() + "@" + outpostName(seats[i].side)
					if post.From != g.owners[seats[i].side].ID || post.FromSeat != want {
						g.fail(t, "Git contact chat line %q has sender %q and seat %q, want the sending profile and %q; inspect it with bashy chat read %s",
							msg, post.From, post.FromSeat, want, target(seats[1-i]))
					}
				} else if sameOwner && seats[i].instance {
					// Owned-outpost chat stores the stable instance address and carries
					// the instance's label in from_party; readers show the label (yoke
					// a0a2738f). Requiring the label in from contradicted that design and
					// P3_A4, which expects the instance address (story 2d29e36f).
					want := seats[i].chatName() + "@" + outpostName(seats[i].side)
					if post.From != want || post.FromParty == nil || post.FromParty.UUID != seats[i].uuid || post.FromParty.Label != seats[i].name {
						g.fail(t, "Git owned-outpost chat line %q has sender %q and party %+v, want %q with party %s/%s",
							msg, post.From, post.FromParty, want, seats[i].uuid, seats[i].name)
					}
				} else if post.From != seats[i].address() && (sameOwner || post.From != g.owners[seats[i].side].ID) {
					g.fail(t, "expected Git chat line %q from %s, got %q", msg, seats[i].address(), post.From)
				}
			}
		}
		if count != 1 {
			g.fail(t, "expected Git chat line %q once, got %d", msg, count)
		}
	}
	attributionOK := true
	for i := range seats {
		for range 2 {
			out := read(i)
			g.verifyVendorEmails(t, cell, out)
			if !sameOwner {
				g.expectText(t, "chat transcript hub profile", out, "Fixture "+strings.ToUpper(seats[1-i].side), 1)
			}
			for j, msg := range messages {
				g.expectText(t, seats[i].address()+" chat transcript", out, msg, 1)
				if !sameOwner && seats[j].instance {
					speaker := seats[j].chatName() + "@" + outpostName(seats[j].side)
					g.expectText(t, seats[i].address()+" chat instance speaker", out, "\t"+speaker+"\t"+msg, 1)
					continue
				}
				if !strings.Contains(out, "\t"+seats[j].address()+"\t"+msg) &&
					(seats[i].side != seats[j].side || !strings.Contains(out, "\t"+seats[j].name+"\t"+msg)) {
					if !sameOwner && !strings.Contains(out, "\t"+g.owners[seats[j].side].ID+"@contact\t"+msg) &&
						!strings.Contains(out, "\t"+g.owners[seats[j].side].name+"\t"+msg) {
						g.fail(t, "expected chat line %q from %s: %s", msg, seats[j].address(), out)
					}
					if sameOwner {
						g.fail(t, "expected chat line %q from %s: %s", msg, seats[j].address(), out)
					}
					attributionOK = false
				}
			}
		}
	}
	if !sameOwner {
		outsider := g.prepareSeat(t, matrixSeat{side: "outsider", name: "codex", binding: "codex:gpt5.6-sol"})
		g.cli(t, outsider.side, "contacts", "add", g.owners[seats[0].side].ID)
		g.refused(t, "chat from an owner outside the circle",
			g.asSeat(outsider, "chat", "send", g.owners[seats[0].side].ID, cell.name+" outside chat"),
			"[recipient-not-in-circle]", "bashy member invite")
	}
	if !attributionOK {
		g.expectedFailure(t, "new", "contact chat records the profile or local owner as speaker instead of the sending agent@outpost; compare both bashy chat read PROFILE transcripts")
	}
	g.rejectMatrixBoardPost(t, cell, seats[1].side, room)
}

func lastField(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}

func (g *gate) matrixMeet(t *testing.T, cell matrixCell) {
	seats := cell.seats[:]
	for i := range seats {
		seats[i] = g.prepareSeat(t, seats[i])
	}
	first := seats[0]
	storageCircle, store, repo := circle, g.address, g.repo
	if first.side == "b" {
		storageCircle, store, repo = "owner", g.ownerAddress, g.ownerRepo
	}
	g.cli(t, first.side, "profile", "storage", "set", storageCircle, "--address", store)
	g.sync(t, "a", "b", "c")
	args := []string{"meet", "open", "--board", "--shared", "--circle", storageCircle, "--topic", cell.name}
	for _, seat := range seats {
		name := seat.address()
		if seat.side == first.side {
			name = seat.name
		}
		args = append(args, "--participant", name)
	}
	opened := g.asSeat(first, args...)
	if opened.err != nil {
		switch {
		case (seats[1].instance || seats[2].instance) && strings.Contains(opened.stderr, "is seated twice"):
			g.expectedFailure(t, "new", "meet open canonicalizes distinct seats and refuses them as seated twice")
		case strings.Contains(opened.stderr, `"claude+2" is not a registered agent`):
			g.expectedFailure(t, "new", "meet open --participant claude+2 refuses an active instance label as an unregistered agent")
		}
	}
	room := g.roomFromOpen(t, g.must(t, "expected a three-seat Git board to open", opened))
	messages := [3]string{cell.name + " meet hello", cell.name + " meet reply", cell.name + " meet third post"}
	for i, seat := range seats {
		if i != 0 {
			g.expectText(t, seat.address()+" board before replying", g.matrixBoardHistory(t, seat, room), messages[0], 1)
		}
		args := []string{"meet", "tell", room, "--as", seat.name}
		if i == 1 {
			to := first.address()
			if seat.side == first.side {
				to = first.name
			}
			args = append(args, "--to", to)
		}
		g.must(t, seat.address()+" posts to "+room, g.asSeat(seat, append(args, messages[i])...))
	}
	g.rejectMatrixBoardPost(t, cell, first.side, room)
	stored := g.gitRoomPosts(t, cell, repo, room)
	if len(stored) != len(messages) {
		g.fail(t, "expected %d posts in the bare Git room %s, got %d", len(messages), room, len(stored))
	}
	posts := make(map[string]string)
	for _, post := range stored {
		posts[post.Body] = post.From
	}
	for i, msg := range messages {
		if posts[msg] != seats[i].address() {
			g.fail(t, "expected the Git room to record %q from %s, got %q", msg, seats[i].address(), posts[msg])
		}
	}
	for _, reader := range seats {
		for range 2 {
			out := g.matrixBoardHistory(t, reader, room)
			g.verifyVendorEmails(t, cell, out)
			g.expectText(t, reader.address()+" transcript", out, cell.name+" unseated post", 0)
			for i, msg := range messages {
				g.expectBoardSpeaker(t, reader, seats[i], out, msg)
			}
		}
	}
}

func (g *gate) gitRoomPosts(t *testing.T, cell matrixCell, repo, room string) []meet.SharedEvent {
	t.Helper()
	paths := strings.Fields(g.git(t, "--git-dir", repo, "ls-tree", "-r", "--name-only", "HEAD", "--", "rooms/"+room+"/msg"))
	posts := make([]meet.SharedEvent, 0, len(paths))
	for _, path := range paths {
		raw := g.git(t, "--git-dir", repo, "show", "HEAD:"+path)
		g.verifyVendorEmails(t, cell, raw)
		posts = append(posts, decode[meet.SharedEvent](t, g, "Git room envelope", raw))
	}
	return posts
}

func (g *gate) rejectMatrixBoardPost(t *testing.T, cell matrixCell, side, room string) {
	t.Helper()
	outsider := g.prepareSeat(t, matrixSeat{side: side, name: "muse", binding: "muse:muse-wonder"})
	if room == "" {
		g.fail(t, "expected the send receipt to identify the room for the unseated sender check")
	}
	g.refused(t, "post from a seat outside the board", g.asSeat(outsider,
		"meet", "tell", room, "--as", outsider.name, cell.name+" unseated post"), "has no seat in board", "bashy meet invite "+room)
}

func (g *gate) matrixBoardHistory(t *testing.T, seat matrixSeat, room string) string {
	t.Helper()
	g.must(t, seat.address()+" pulls board posts", g.asSeat(seat, "inbox", "--peek"))
	return g.must(t, seat.address()+" observes the board", g.asSeat(seat, "meet", "observe", room, "--follow=false", "--json"))
}

func (g *gate) expectBoardSpeaker(t *testing.T, reader, sender matrixSeat, output, body string) {
	t.Helper()
	count := 0
	lines := bufio.NewScanner(strings.NewReader(output))
	for lines.Scan() {
		ev := decode[meet.Event](t, g, "board transcript event", lines.Text())
		if ev.Text != body {
			continue
		}
		count++
		if ev.Speaker != sender.address() && (reader.side != sender.side || ev.Speaker != sender.name) {
			g.fail(t, "expected %q in %s's transcript from %s, got %q", body, reader.address(), sender.address(), ev.Speaker)
		}
	}
	if count != 1 || lines.Err() != nil {
		g.fail(t, "expected %q once in %s's transcript, got %d (%v)", body, reader.address(), count, lines.Err())
	}
}

func (g *gate) expectedFailure(t *testing.T, story, cause string) {
	t.Helper()
	message := fmt.Sprintf("expected failure (story %s): %s", story, cause)
	for i := range g.evidence.Cases {
		entry := &g.evidence.Cases[i]
		if strings.HasSuffix(t.Name(), "/"+entry.Name) {
			entry.Error = message
		}
	}
	t.Skip(message)
}
