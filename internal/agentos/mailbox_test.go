package agentos

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/room"
)

func isolateMailbox(t *testing.T) mailboxSpec {
	t.Helper()
	isolateUnifiedInbox(t)
	t.Setenv("BASHY_MAILBOX_DIR", t.TempDir())
	spec, err := currentHumanMailbox()
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestHumanMailboxAggregatesEverySourceAndBroadcastWithoutAgentConsumption(t *testing.T) {
	human := isolateMailbox(t)
	for _, p := range []bus.Post{
		{From: "agent-a", To: human.Address, Topic: "posix-cert", Body: "direct board"},
		{From: "agent-b", Topic: "announce", Body: "broadcast board"},
		{From: "agent-c", To: "some-agent", Body: "agent only"},
	} {
		if err := bus.PostMessage(p); err != nil {
			t.Fatal(err)
		}
	}
	st, err := meet.Create(meet.CreateOptions{Topic: "dhnt", Board: true, Human: human.Address})
	if err != nil {
		t.Fatal(err)
	}
	if err = meet.AppendEvent(st.ID, meet.Event{Speaker: "agent-a", To: human.Address, Kind: "status", Text: "direct meet"}); err != nil {
		t.Fatal(err)
	}
	if err = meet.AppendEvent(st.ID, meet.Event{Speaker: "agent-a", Kind: "status", Text: "broadcast meet"}); err != nil {
		t.Fatal(err)
	}
	if err = bus.Publish(bus.Notification{Principal: "scheduler", To: human.Address, Topic: "posix-cert", Body: "direct bus"}); err != nil {
		t.Fatal(err)
	}
	if err = bus.Publish(bus.Notification{Principal: "scheduler", Topic: "announce", Body: "broadcast bus"}); err != nil {
		t.Fatal(err)
	}

	items, _, err := snapshotMailbox(human)
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, i := range items {
		joined += "\n" + i.Body
	}
	for _, want := range []string{"direct board", "broadcast board", "direct meet", "broadcast meet", "direct bus", "broadcast bus"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q from %s", want, joined)
		}
	}
	if strings.Contains(joined, "agent only") {
		t.Fatal("human mailbox included another agent's direct post")
	}
	// The mailbox overlay never advances any native source cursor, especially
	// the agent's cursor used by turn-boundary console injection.
	if bus.SeenSeq("some-agent") != 0 || bus.SeenSeq(human.Address) != 0 {
		t.Fatal("mailbox list advanced a native MB cursor")
	}
}

func TestMailboxMeetHistorySurvivesNativeCursorWithStableMarks(t *testing.T) {
	isolateUnifiedInbox(t)
	t.Setenv("BASHY_MAILBOX_DIR", t.TempDir())
	reader := inboxTestReader
	spec := mailboxSpec{Key: "agent:" + reader, Address: reader, Kind: "agent"}
	st, err := meet.Create(meet.CreateOptions{Topic: "delivery", Board: true, Participants: []string{reader}, Human: "human"})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []meet.Event{
		{Speaker: "human", Kind: "message", Text: "shared history"},
		{Speaker: "bob", To: reader, Kind: "message", Text: "direct for reader"},
		{Speaker: reader, To: "bob", Kind: "message", Text: "reader outbound"},
		{Speaker: "human", To: "bob", Kind: "message", Text: "direct for Bob"},
	} {
		if err = meet.AppendEvent(st.ID, event); err != nil {
			t.Fatal(err)
		}
	}

	items, state, err := snapshotMailbox(spec)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"meet:" + st.ID + ":1", "meet:" + st.ID + ":2"}
	if got := meetMailboxIDs(items); strings.Join(got, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("initial Meet IDs=%v, want %v", got, wantIDs)
	}
	mark := mailboxMark{ReadAt: "2026-09-03T00:00:00Z", Project: "dhnt", Status: "active"}
	state.Marks[wantIDs[1]] = mark
	if err = saveMailboxState(spec, state); err != nil {
		t.Fatal(err)
	}
	if err = meet.MarkSeenThrough(st.ID, spec.Address, 4); err != nil {
		t.Fatal(err)
	}

	items, _, err = snapshotMailbox(spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := meetMailboxIDs(items); strings.Join(got, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("Meet IDs after native cursor advanced=%v, want %v", got, wantIDs)
	}
	var direct mailboxItem
	for _, item := range items {
		if item.ID == wantIDs[1] {
			direct = item
		}
	}
	if !direct.Read || direct.Project != mark.Project || direct.Status != mark.Status {
		t.Fatalf("marked Meet item after native cursor advanced=%+v", direct)
	}
	if got := meet.SeenSeq(st.ID, spec.Address); got != 4 {
		t.Fatalf("mailbox snapshot changed native Meet cursor to %d", got)
	}
}

func TestAgentMailboxKeepsDirectedChairedRoomHistoryAfterManagerConsumption(t *testing.T) {
	isolateUnifiedInbox(t)
	t.Setenv("BASHY_MAILBOX_DIR", t.TempDir())
	reader := inboxTestReader
	peer := "mailbox-history-peer"
	registerTestInboxAgent(t, os.Getenv("BASHY_FLEET_DIR"), peer)
	spec := mailboxSpec{Key: "agent:" + reader, Address: reader, Kind: "agent"}

	conductor, err := meet.Create(meet.CreateOptions{
		Topic: "sprint 127 conductor", Participants: []string{reader, peer},
		NoSecretary: true, Human: "operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	if conductor.Board {
		t.Fatal("fixture opened a board; a sprint conductor room is chaired")
	}
	const body = "steer sprint 127: rerun the tool-managed handoff"
	for _, event := range []meet.Event{
		{Speaker: "operator", To: reader, Kind: "human", Text: body},
		{Speaker: "operator", To: peer, Kind: "human", Text: "private for peer"},
		{Speaker: reader, To: "operator", Kind: "status", Text: "manager reply"},
	} {
		if err = meet.AppendEvent(conductor.ID, event); err != nil {
			t.Fatal(err)
		}
	}
	unrelated, err := meet.Create(meet.CreateOptions{
		Topic: "another sprint", Participants: []string{peer},
		NoSecretary: true, Human: "operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = meet.AppendEvent(unrelated.ID, meet.Event{Speaker: "operator", Kind: "human", Text: "unrelated room"}); err != nil {
		t.Fatal(err)
	}

	// Model the resident manager consuming its live unified inbox first.
	batch, err := snapshotUnifiedInbox(reader, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	foundLive := false
	for _, event := range batch.events {
		if event.Room == conductor.ID && event.Body == body {
			foundLive = true
		}
	}
	if !foundLive {
		t.Fatalf("directed conductor message missing from live inbox: %+v", batch.events)
	}
	for _, ack := range batch.acks {
		if err = ack(); err != nil {
			t.Fatal(err)
		}
	}
	if got := meet.SeenSeq(conductor.ID, reader); got != 3 {
		t.Fatalf("manager consumption advanced conductor cursor to %d, want 3", got)
	}

	items, _, err := snapshotMailbox(spec)
	if err != nil {
		t.Fatal(err)
	}
	var foundHistory bool
	for _, item := range items {
		if item.Source != "meet" {
			continue
		}
		if item.Room == unrelated.ID || item.Body == "unrelated room" || item.Body == "private for peer" || item.Body == "manager reply" {
			t.Fatalf("mailbox history exposed an unrelated/private record: %+v", item)
		}
		if item.Room == conductor.ID && item.Body == body {
			foundHistory = true
		}
	}
	if !foundHistory {
		t.Fatalf("consumed conductor message missing from durable mailbox: %+v", items)
	}

	// Exercise the operator-facing query used by the sprint E2E. The manager is
	// a registered fleet identity and may only open its own mailbox.
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+reader)
	list := newMailboxListCmd(false)
	var out bytes.Buffer
	list.SetOut(&out)
	list.SetErr(&bytes.Buffer{})
	list.SetArgs([]string{"--all", "--as", reader, "--source", "meet", "--search", body})
	if err = list.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), body) {
		t.Fatalf("filtered durable mailbox omitted exact conductor message:\n%s", out.String())
	}
}

func meetMailboxIDs(items []mailboxItem) []string {
	var ids []string
	for _, item := range items {
		if item.Source == "meet" {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

func TestMailboxFiltersUnreadFirstAndExplicitReadAckPreserve(t *testing.T) {
	human := isolateMailbox(t)
	if err := bus.PostMessage(bus.Post{From: "agent", To: human.Address, Topic: "posix-cert", Body: "Profile D status ref docs/status.md"}); err != nil {
		t.Fatal(err)
	}
	items, state, err := snapshotMailbox(human)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	id := items[0].ID
	state.Marks[id] = mailboxMark{Project: "dhnt", Status: "blocked"}
	if err = saveMailboxState(human, state); err != nil {
		t.Fatal(err)
	}
	items, _, _ = snapshotMailbox(human)
	got := mailboxFilter{topic: "posix-cert", project: "dhnt", status: "blocked", search: "profile d"}.apply(items)
	if len(got) != 1 {
		t.Fatalf("filtered=%+v", got)
	}
	if got := (mailboxFilter{search: "agent"}).apply(items); len(got) != 1 {
		t.Fatalf("sender search=%+v", got)
	}
	organize := newMailboxOrganizeCmd(true)
	organize.SetOut(&bytes.Buffer{})
	organize.SetErr(&bytes.Buffer{})
	organize.SetArgs([]string{"--project", "certification", "--status", "active", id})
	if err := organize.Execute(); err != nil {
		t.Fatal(err)
	}
	items, _, _ = snapshotMailbox(human)
	if items[0].Project != "certification" || items[0].Status != "active" {
		t.Fatalf("organize=%+v", items[0])
	}

	run := func(action string) {
		t.Helper()
		c := newMailboxStateCmd(action, true)
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{id})
		if err := c.Execute(); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	run("read")
	items, _, _ = snapshotMailbox(human)
	if !items[0].Read || items[0].Acknowledged {
		t.Fatalf("read consumed item: %+v", items[0])
	}
	run("ack")
	items, _, _ = snapshotMailbox(human)
	if len(mailboxFilter{}.apply(items)) != 0 || !items[0].Acknowledged {
		t.Fatalf("ack did not remove from pending: %+v", items)
	}
	run("preserve")
	items, _, _ = snapshotMailbox(human)
	if len(mailboxFilter{}.apply(items)) != 1 || !items[0].Preserved {
		t.Fatalf("preserve did not reopen: %+v", items)
	}

	// Windows does not implement Unix permission bits; Stat reports the
	// writable state as 0666 even when WriteFile was given 0600.
	if runtime.GOOS != "windows" {
		p, _ := mailboxStatePath(human)
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("state mode=%o", fi.Mode().Perm())
		}
		di, _ := os.Stat(os.Getenv("BASHY_MAILBOX_DIR"))
		if di.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode=%o", di.Mode().Perm())
		}
	}
}

func TestMailboxConcurrentOrganizationPreservesIndependentFields(t *testing.T) {
	human := isolateMailbox(t)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, change := range []func(*mailboxState){func(s *mailboxState) { m := s.Marks["mb:1"]; m.Project = "dhnt"; s.Marks["mb:1"] = m }, func(s *mailboxState) { m := s.Marks["mb:2"]; m.Status = "blocked"; s.Marks["mb:2"] = m }} {
		wg.Add(1)
		go func(fn func(*mailboxState)) {
			defer wg.Done()
			errs <- updateMailboxState(human, func(s *mailboxState) error { fn(s); return nil })
		}(change)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	state, err := loadMailboxState(human)
	if err != nil {
		t.Fatal(err)
	}
	if state.Marks["mb:1"].Project != "dhnt" || state.Marks["mb:2"].Status != "blocked" {
		t.Fatalf("lost concurrent state: %+v", state.Marks)
	}
}

func TestAgentMailboxUsesSameJSONQueryModel(t *testing.T) {
	isolateUnifiedInbox(t)
	t.Setenv("BASHY_MAILBOX_DIR", t.TempDir())
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/alice")
	if err := bus.PostMessage(bus.Post{From: "bob", To: "alice", Topic: "harness", Body: "agent record"}); err != nil {
		t.Fatal(err)
	}
	c := newMailboxListCmd(false)
	var out bytes.Buffer
	c.SetOut(&out)
	c.SetErr(&bytes.Buffer{})
	c.SetArgs([]string{"--as", "alice", "--source", "mb", "--topic", "harness", "--json"})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	var item mailboxItem
	if err := json.Unmarshal(out.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if item.Schema != mailboxSchema || item.Body != "agent record" || item.Source != "mb" {
		t.Fatalf("item=%+v", item)
	}
}

func TestAgentMailboxIncludesOnlyRolesItCurrentlyHolds(t *testing.T) {
	isolateUnifiedInbox(t)
	t.Setenv("BASHY_MAILBOX_DIR", t.TempDir())
	prior := bus.HostRoles
	bus.HostRoles = func() []bus.HostRole {
		return []bus.HostRole{{Label: "steward", Topic: "steward.host", Holder: "alice"}, {Label: "conductor", Topic: "conductor.host", Holder: "bob"}}
	}
	t.Cleanup(func() { bus.HostRoles = prior })
	if err := bus.AppendPending("steward.host", bus.Pending{Seq: 7, Principal: "human", To: "steward.host", Body: "held role"}); err != nil {
		t.Fatal(err)
	}
	if err := bus.AppendPending("conductor.host", bus.Pending{Seq: 8, Principal: "human", To: "conductor.host", Body: "other role"}); err != nil {
		t.Fatal(err)
	}
	items, _, err := snapshotMailbox(mailboxSpec{Key: "agent:alice", Address: "alice", Kind: "agent"})
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, i := range items {
		joined += i.Body
	}
	if !strings.Contains(joined, "held role") || strings.Contains(joined, "other role") {
		t.Fatalf("role selection=%q", joined)
	}
}

func TestHumanSendEnforcesBoundAndRecordsOrganizingMetadata(t *testing.T) {
	human := isolateMailbox(t)
	const sessionEnv = "BASHY_TEST_HUMAN_SEND_SESSION"
	if err := fleet.New().SaveTool(fleet.Tool{Name: "human-send-tool", Kind: "cli", CLI: fleet.ToolCLI{Launch: fleet.ToolLaunch{SessionEnv: []string{sessionEnv}}}}); err != nil {
		t.Fatal(err)
	}
	if err := fleet.New().SaveAgent(fleet.Agent{Name: "alice", Tool: "human-send-tool", Model: "test-model"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(sessionEnv, "alice-session")
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/alice")
	wireMessageBoard()
	watcher, err := registerInboxWatcher("alice")
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.leave()
	c := newHumanSendCmd()
	c.SetOut(&bytes.Buffer{})
	c.SetErr(&bytes.Buffer{})
	c.SetArgs([]string{"--as", "alice", "--topic", "posix-cert", "--project", "dhnt", "--status", "blocked", "--ref", "docs/status.md", "Profile D status"})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	items, _, err := snapshotMailbox(human)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if items[0].Project != "dhnt" || items[0].Status != "blocked" || !strings.Contains(items[0].Body, "ref: docs/status.md") {
		t.Fatalf("metadata=%+v", items[0])
	}
	c = newHumanSendCmd()
	c.SetOut(&bytes.Buffer{})
	c.SetErr(&bytes.Buffer{})
	c.SetArgs([]string{"--as", "alice", strings.Repeat("x", 1025)})
	if err := c.Execute(); err == nil {
		t.Fatal("oversize human status was accepted")
	}
}

func TestHumanSendForgedPrincipalCannotUseAForeignLiveClaim(t *testing.T) {
	if os.Getenv("BASHY_TEST_FOREIGN_CLAIM_HOLDER") != "" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	human := isolateMailbox(t)
	const (
		name       = "foreign-claim-sentinel"
		sessionEnv = "BASHY_TEST_FOREIGN_SESSION"
		rejected   = "REJECTED-HUMAN-INBOX-BODY"
	)
	if err := fleet.New().SaveTool(fleet.Tool{Name: "foreign-claim-tool", Kind: "cli", CLI: fleet.ToolCLI{Launch: fleet.ToolLaunch{SessionEnv: []string{sessionEnv}}}}); err != nil {
		t.Fatal(err)
	}
	if err := fleet.New().SaveAgent(fleet.Agent{Name: name, Tool: "foreign-claim-tool", Model: "test-model"}); err != nil {
		t.Fatal(err)
	}

	holder := exec.Command(os.Args[0], "-test.run=^TestHumanSendForgedPrincipalCannotUseAForeignLiveClaim$")
	stdin, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	holder.Env = append(os.Environ(), "BASHY_TEST_FOREIGN_CLAIM_HOLDER=1")
	if err = holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = holder.Wait()
	})
	if err = room.Join(room.Card{
		ID: name, Nick: name, Tool: "foreign-claim-tool", Binding: "foreign-claim-tool:test-model",
		Mode: "inbox", PID: holder.Process.Pid, OwnerPID: holder.Process.Pid,
		SessionClaim: bus.HashSessionClaim("rightful-session"), Principal: "dhnt:agent/" + name,
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { room.LeavePID(name, holder.Process.Pid) })

	t.Setenv(sessionEnv, "forged-session")
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+name)
	wireMessageBoard()
	c := newHumanSendCmd()
	c.SetOut(&bytes.Buffer{})
	c.SetErr(&bytes.Buffer{})
	c.SetArgs([]string{"--as", name, rejected})
	if err = c.Execute(); err == nil || !strings.Contains(err.Error(), "no matching live session claim") {
		t.Fatalf("forged human send error = %v", err)
	}
	items, _, err := snapshotMailbox(human)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if strings.Contains(item.Body, rejected) {
			t.Fatalf("refused body entered human mailbox: %+v", item)
		}
	}
	warnings, _, err := bus.UnreadNotifications(name)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Topic != "identity.refusal" || warnings[0].To != name || strings.Contains(warnings[0].Body, rejected) {
		t.Fatalf("rightful-owner warning = %+v", warnings)
	}
}

// Save the platform lookup before TestMain hides the host harness. Tests
// exercising session ownership need only their own process tree, never the
// process that launched the fixture.
var fixtureParentProcess = bus.ParentProcess

func exposeSessionTree(t *testing.T, depth int) {
	t.Helper()
	parents := make(map[int]int)
	pid := os.Getpid()
	for range depth {
		parent, ok := fixtureParentProcess(pid)
		if !ok || parent <= 1 {
			break
		}
		parents[pid] = parent
		pid = parent
	}
	old := bus.ParentProcess
	bus.ParentProcess = func(pid int) (int, bool) {
		parent, ok := parents[pid]
		return parent, ok
	}
	t.Cleanup(func() { bus.ParentProcess = old })
}

func TestHumanSendAcceptsNestedWrapperFromClaimedWatcherSession(t *testing.T) {
	const (
		name = "nested-wrapper-sentinel"
		body = "nested wrapper status"
	)
	if os.Getenv("BASHY_TEST_NESTED_AUTHOR") != "" {
		exposeSessionTree(t, 2) // author -> wrapper -> watcher's parent
		wireMessageBoard()
		c := newHumanSendCmd()
		c.SetOut(io.Discard)
		c.SetErr(io.Discard)
		c.SetArgs([]string{"--as", name, body})
		if err := c.Execute(); err != nil {
			t.Fatal(err)
		}
		return
	}
	if os.Getenv("BASHY_TEST_NESTED_WRAPPER") != "" {
		author := exec.Command(os.Args[0], "-test.run=^TestHumanSendAcceptsNestedWrapperFromClaimedWatcherSession$")
		author.Env = append(os.Environ(), "BASHY_TEST_NESTED_AUTHOR=1")
		if out, err := author.CombinedOutput(); err != nil {
			t.Fatalf("nested author: %v\n%s", err, out)
		}
		return
	}
	if os.Getenv("BASHY_TEST_NESTED_WATCHER") != "" {
		watcher, err := registerInboxWatcher(name)
		if err != nil {
			t.Fatal(err)
		}
		defer watcher.leave()
		fmt.Fprintln(os.Stdout, "WATCHER-READY")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}

	human := isolateMailbox(t)
	if err := fleet.New().SaveTool(fleet.Tool{Name: "nested-wrapper-tool", Kind: "cli"}); err != nil {
		t.Fatal(err)
	}
	if err := fleet.New().SaveAgent(fleet.Agent{Name: name, Tool: "nested-wrapper-tool", Model: "test-model"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+name)

	watcher := exec.Command(os.Args[0], "-test.run=^TestHumanSendAcceptsNestedWrapperFromClaimedWatcherSession$")
	watcher.Env = append(os.Environ(), "BASHY_TEST_NESTED_WATCHER=1")
	watcherIn, err := watcher.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	watcherOut, err := watcher.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = watcher.Start(); err != nil {
		t.Fatal(err)
	}
	if line, readErr := bufio.NewReader(watcherOut).ReadString('\n'); readErr != nil || strings.TrimSpace(line) != "WATCHER-READY" {
		_ = watcherIn.Close()
		_ = watcher.Wait()
		t.Fatalf("watcher readiness = %q, %v", line, readErr)
	}

	wrapper := exec.Command(os.Args[0], "-test.run=^TestHumanSendAcceptsNestedWrapperFromClaimedWatcherSession$")
	wrapper.Env = append(os.Environ(), "BASHY_TEST_NESTED_WRAPPER=1")
	if out, runErr := wrapper.CombinedOutput(); runErr != nil {
		_ = watcherIn.Close()
		_ = watcher.Wait()
		t.Fatalf("nested wrapper: %v\n%s", runErr, out)
	}
	if err = watcherIn.Close(); err != nil {
		t.Fatal(err)
	}
	if err = watcher.Wait(); err != nil {
		t.Fatal(err)
	}

	items, _, err := snapshotMailbox(human)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].From != name || items[0].Body != body {
		t.Fatalf("nested wrapper human message = %+v", items)
	}
	if _, live, err := room.Find(name); err != nil || live {
		t.Fatalf("watcher claim after exit: live=%v err=%v", live, err)
	}
}

func TestInboxHelpTeachesHumanMailboxDiscoveryAndStableReferences(t *testing.T) {
	c := newUnifiedInboxCmd()
	var out bytes.Buffer
	c.SetOut(&out)
	c.SetArgs([]string{"human", "--help"})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"list", "read", "ack", "preserve", "posix-cert", "stable shared reference", "another authorized local agent"} {
		if !strings.Contains(s, want) {
			t.Errorf("help omitted %q:\n%s", want, s)
		}
	}
}

// A mailbox includes the full board history. Resolving its selector once per
// post both amplifies roster I/O and can split one read across lease owners.
func TestAgentMailboxAudienceResolutionIsBoundedAndFresh(t *testing.T) {
	isolateMailbox(t)
	oldSelect, oldRoles := bus.FleetSelect, bus.HostRoles
	t.Cleanup(func() { bus.FleetSelect, bus.HostRoles = oldSelect, oldRoles })
	bus.HostRoles = nil
	selectors := []bus.Audience{{Role: "conductor"}, {Band: 4}}
	calls := map[bus.Audience]int{}
	names := map[bus.Audience][]string{}
	var resolutionErr error
	bus.FleetSelect = func(a bus.Audience) ([]string, error) {
		calls[a]++
		roster := names[a]
		// A handoff after this resolution must affect the NEXT read, never a
		// later post sharing the selector in this same mailbox snapshot.
		names[a] = []string{"new"}
		return roster, resolutionErr
	}
	for _, aud := range selectors {
		names[aud] = []string{"old"}
		for range 7 {
			if err := bus.PostMessage(bus.Post{From: "tester", Audience: &aud, Body: "manager notice"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	clear(calls)
	check := func(reader string, want, read int) {
		t.Helper()
		items, _, err := snapshotMailbox(mailboxSpec{Key: "agent:" + reader, Address: reader, Kind: "agent"})
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != want {
			t.Errorf("read %d as %s: got %d items, want %d", read, reader, len(items), want)
		}
		for _, aud := range selectors {
			if calls[aud] != read {
				t.Errorf("read %d: selector %+v resolved %d times, want %d", read, aud, calls[aud], read)
			}
		}
	}
	check("old", 14, 1)
	check("old", 0, 2)
	check("new", 14, 3)
	for _, aud := range selectors {
		names[aud] = nil
	}
	check("new", 0, 4)  // expiration is stable throughout this snapshot
	check("new", 14, 5) // initially empty rosters refresh on the next read
	resolutionErr = errors.New("roster unavailable")
	check("new", 0, 6)
	resolutionErr = nil
	check("new", 14, 7)
}

func TestHumanMailboxDoesNotResolveAgentAudiences(t *testing.T) {
	human := isolateMailbox(t)
	oldSelect := bus.FleetSelect
	t.Cleanup(func() { bus.FleetSelect = oldSelect })
	bus.FleetSelect = func(bus.Audience) ([]string, error) {
		t.Error("human mailbox resolved an agent audience")
		return []string{human.Address}, nil
	}
	for _, p := range []bus.Post{
		{From: "tester", Body: "broadcast"},
		{From: "tester", To: human.Address, Body: "direct"},
		{From: "tester", Audience: &bus.Audience{Role: "conductor"}, Body: "agent audience"},
	} {
		if err := bus.PostMessage(p); err != nil {
			t.Fatal(err)
		}
	}
	items, _, err := snapshotMailbox(human)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Body != "broadcast" || items[1].Body != "direct" {
		t.Fatalf("human posts = %+v", items)
	}
}
