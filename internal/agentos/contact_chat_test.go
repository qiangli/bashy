package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/feed/gitstore"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/weave"
)

func TestContactChatAcrossOutposts(t *testing.T) {
	// The store runs the git bashy provisions, so the fixture does too. A
	// host with no git is a venue defect, not a reason to skip.
	if out, err := exec.Command(gitstore.Bin(), "--version").CombinedOutput(); err != nil {
		t.Fatalf("no usable git for the store (%s): %v\n%s", gitstore.Bin(), err, out)
	}
	isolateUnifiedInbox(t)
	t.Chdir(t.TempDir())
	t.Setenv("BASHY_API_KEY", "")
	t.Setenv("DHNT_API_KEY", "")
	t.Setenv("BASHY_PRINCIPAL", "")
	t.Setenv("BASHY_AGENT", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_AUTHOR_NAME", "Chat Fixture")
	t.Setenv("GIT_AUTHOR_EMAIL", "git@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Chat Fixture")
	t.Setenv("GIT_COMMITTER_EMAIL", "git@example.invalid")
	t.Setenv(social.StorageTestOverride, "")
	deliverSessionMail = weave.DeliverRemoteMail

	box := cloudboxfake.New(t)
	t.Setenv("BASHY_CLOUDBOX_URL", box.URL())
	const (
		sender   = "sender@example.invalid"
		peer     = "peer@example.invalid"
		peerName = "Fixture Peer"
		peerID   = "p-peer"
		body     = "one cross-outpost message"
	)
	type host struct{ home, login, token string }
	senderHost := host{t.TempDir(), "fixture-sender", box.AddOwner(sender)}
	peerHost := host{t.TempDir(), "fixture-peer", box.AddOwner(peer)}
	selectHost := func(h host) {
		t.Helper()
		for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "BASHY_HOME"} {
			t.Setenv(key, h.home)
		}
		for _, sub := range []string{"MB", "MEET", "ROOM", "MAILBOX", "FLEET"} {
			t.Setenv("BASHY_"+sub+"_DIR", filepath.Join(h.home, strings.ToLower(sub)))
		}
		t.Setenv("BASHY_FLEET_TOKEN", h.token)
		t.Setenv("BASHY_PRINCIPAL", h.login)
		t.Setenv("USER", h.login)
	}
	box.SeedProfile(sender, social.Profile{ID: "p-sender", Visibility: social.VisibilityMembers, Cards: map[string]social.Card{
		"team": {DisplayName: "Fixture Sender"},
	}})
	box.SeedProfile(peer, social.Profile{ID: peerID, Visibility: social.VisibilityPublic, Cards: map[string]social.Card{
		"public": {DisplayName: peerName, Emails: []string{peer}},
	}})

	useMCPSocialFixtureCLI(t)
	ctx, client, _ := mcpFrontClient(t, mcpVerbOptions(t, "priv", "all"))
	cli := func(args ...string) yokemcp.RunToolOutput {
		t.Helper()
		if args[0] != "chat" {
			return runMCPSocialFixtureCLI(ctx, args)
		}
		var out, stderr bytes.Buffer
		code := runChatCmd(args[1:], &out, &stderr)
		return yokemcp.RunToolOutput{Stdout: out.String(), Stderr: stderr.String(), ExitCode: code}
	}
	ok := func(args ...string) string {
		t.Helper()
		got := cli(args...)
		if got.ExitCode != 0 {
			t.Fatalf("%v: %+v", args, got)
		}
		return got.Stdout
	}
	refused := func(code, action string, args ...string) {
		t.Helper()
		got := cli(args...)
		check := func(got yokemcp.RunToolOutput) {
			t.Helper()
			if got.ExitCode == 0 || got.Stdout != "" || !strings.Contains(got.Stderr, "["+code+"]") || !strings.Contains(got.Stderr, action) {
				t.Fatalf("%v = %+v, want %s and %s", args, got, code, action)
			}
		}
		check(got)
		if args[0] == "chat" {
			check(mcpVerbDecode(t, mcpSessionCall(t, ctx, client, "chat_send", map[string]any{"name": args[2], "text": args[3]})))
		}
	}
	parity := func(tool string, params map[string]any, args ...string) string {
		t.Helper()
		want := cli(args...)
		got := mcpVerbDecode(t, mcpSessionCall(t, ctx, client, tool, params))
		if want.ExitCode != 0 || !reflect.DeepEqual(want, got) {
			t.Fatalf("%s CLI = %+v, MCP = %+v", tool, want, got)
		}
		return got.Stdout
	}
	invite := func() {
		t.Helper()
		var result struct{ Invitation struct{ ID string } }
		out := ok("member", "invite", peer, "--circle", "team", "--json")
		if err := json.Unmarshal([]byte(out), &result); err != nil || result.Invitation.ID == "" {
			t.Fatalf("invite = %q, %v", out, err)
		}
		selectHost(peerHost)
		ok("member", "accept", result.Invitation.ID)
		ok("contacts", "sync")
		selectHost(senderHost)
		ok("contacts", "sync")
	}

	selectHost(senderHost)
	send := []string{"chat", "send", peerID, body}
	refused("recipient-unknown", "bashy contacts add -- "+peerID, send...)
	ok("contacts", "add", peerID)
	refused("recipient-not-in-circle", "bashy member invite -- "+peer, send...)
	invite()
	refused("hub-storage-not-configured", "bashy fix-hub-storage 'team'", send...)

	repo := filepath.Join(t.TempDir(), "circle.git")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(gitstore.Bin(), args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "--bare", "--initial-branch=main", repo)
	set := []string{"profile", "storage", "set", "team", "--address", repo}
	refused("hub-storage-unreachable", "credential-free HTTPS", set...)
	t.Setenv(social.StorageTestOverride, "1")
	ok(set...)
	verify := []string{"profile", "storage", "verify", "team", "--write", "--json"}
	if got := ok(verify...); !strings.Contains(got, `"test_override":"`+social.StorageTestOverride+`=1"`) {
		t.Fatalf("local override missing from verify: %s", got)
	}

	// A repository that temporarily cannot be reached still has one local event.
	unavailable := repo + ".offline"
	if err := os.Rename(repo, unavailable); err != nil {
		t.Fatal(err)
	}
	refused("hub-storage-unreachable", "bashy profile storage verify", send...)
	if rooms, err := meet.ContactChats(peerID, true); err != nil || len(rooms) != 1 || len(rooms[0].Events) != 1 || rooms[0].Events[0].Text != body {
		t.Fatalf("local record before push: %+v, %v", rooms, err)
	}
	if err := os.Rename(unavailable, repo); err != nil {
		t.Fatal(err)
	}
	ok(verify...)
	// The retry publishes the pending event; it does not record a second one.
	ok(send...)
	files := git("-C", repo, "ls-tree", "-r", "--name-only", "main")
	if strings.Count(files, ".json") != 1 {
		t.Fatalf("retry stored more than one file: %q", files)
	}
	if rooms, err := meet.ContactChats(peerID, true); err != nil || len(rooms) != 1 || len(rooms[0].Events) != 1 {
		t.Fatalf("retry recorded a second local event: %+v, %v", rooms, err)
	}
	// Once published, the same text is a new message: saying "ok" twice sends twice.
	const again = "ok"
	parity("chat_send", map[string]any{"name": peerName, "text": again}, "chat", "send", peerName, again)
	files = git("-C", repo, "ls-tree", "-r", "--name-only", "main")
	if strings.Count(files, ".json") != 3 {
		t.Fatalf("two sends of the same text after delivery should be two messages: %q", files)
	}

	selectHost(peerHost)
	ok("contacts", "sync")
	out, _, err := runInboxCmd(t, "--peek")
	if err != nil || strings.Count(out, body) != 1 {
		t.Fatalf("recipient inbox = %q, %v", out, err)
	}
	if got := parity("chat_read", map[string]any{"name": "p-sender"}, "chat", "read", "p-sender"); strings.Count(got, body) != 1 {
		t.Fatalf("chat read = %q", got)
	}
	if got := parity("chat_list", map[string]any{}, "chat", "list"); !strings.Contains(got, "Fixture Sender") || strings.Count(got, "\n") != 1 {
		t.Fatalf("chat list = %q", got)
	}
	rooms, err := meet.Rooms()
	if err != nil {
		t.Fatal(err)
	}
	contactRooms := 0
	for _, room := range rooms {
		if strings.HasPrefix(room.ID, "chat-") {
			contactRooms++
			if len(room.Members) != 2 {
				t.Fatalf("contact room is not a pair: %+v", room)
			}
		}
	}
	if contactRooms != 1 {
		t.Fatalf("expected one contact room, got %d", contactRooms)
	}
	out, _, err = runInboxCmd(t, "--peek")
	if err != nil || strings.Count(out, body) != 1 {
		t.Fatalf("recipient inbox after a second pull = %q, %v", out, err)
	}
	ok("chat", "send", "--on-behalf-of", "Alex", "p-sender", "reply through same circle")

	selectHost(senderHost)
	if got := parity("chat_read", map[string]any{}, "chat", "read"); strings.Count(got, "[Agent on behalf of Alex] reply through same circle") != 1 || strings.Count(got, body) != 1 {
		t.Fatalf("read did not pull the reply into the existing room: %q", got)
	}
	ok("member", "rm", peer)
	selectHost(peerHost)
	ok("member", "rm", sender)
	selectHost(senderHost)
	ok("contacts", "sync")
	refused("recipient-membership-ended", "bashy member invite -- "+peer, send...)
	invite()
	ok(send...)
}
