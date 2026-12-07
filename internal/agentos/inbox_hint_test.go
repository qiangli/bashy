// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Sprint 321 unread-hint suite: seeded mail becomes visible within one turn
// on every surface (dispatch hint, inbox-hook envelope), without consuming
// mail, without leaking across instances, with turn+arrival suppression, and
// with structured stdout kept clean.
package agentos

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/meet"
)

func isolateHintState(t *testing.T) {
	t.Helper()
	t.Setenv("BASHY_HINTS_STATE", filepath.Join(t.TempDir(), "inbox-hints.json"))
	// Hermetic: hints are gated on the ambient agent environment, which a
	// plain CI shell does not have and an agent session does.
	t.Setenv("BASHY_HINTS", "on")
	t.Setenv("BASHY_AGENTIC", "")
	t.Setenv("BASHY_ADVISOR_NOMEM", "")
}

func seedHintMail(t *testing.T, reader string) {
	t.Helper()
	if err := bus.PostMessage(bus.Post{From: "conductor", To: reader, Topic: "harness", Body: "seeded board mail"}); err != nil {
		t.Fatal(err)
	}
	st, err := meet.Create(meet.CreateOptions{Topic: "sprint channel", Board: true, Participants: []string{reader}, Human: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	if err := meet.AppendEvent(st.ID, meet.Event{Speaker: "conductor", To: reader, Kind: "status", Text: "seeded meet mail"}); err != nil {
		t.Fatal(err)
	}
}

func TestSummarizeUnreadHintAttribution(t *testing.T) {
	batch := inboxBatch{events: []unifiedInboxEvent{
		{Source: "mb", Seq: 1, From: "conductor", Body: "a"},
		{Source: "mb", Seq: 2, From: "conductor", Body: "b"},
		{Source: "meet", Seq: 3, Room: "room1", From: "scheduler", Body: "c"},
		{Source: "role:conductor:1", Seq: 4, From: "", Body: "d"},
	}}
	sum, ok := summarizeUnreadHint(batch)
	if !ok {
		t.Fatal("expected a summary for a non-empty batch")
	}
	if sum.count != 4 {
		t.Errorf("count=%d, want 4", sum.count)
	}
	text := formatUnreadHint(sum)
	for _, want := range []string{"4 unread", "mb:2", "meet/room1:1", "role:conductor:1:1", "conductor", "scheduler", "bashy inbox"} {
		if !strings.Contains(text, want) {
			t.Errorf("hint %q missing %q", text, want)
		}
	}
	if strings.Contains(text, "seeded") {
		t.Errorf("hint must carry attribution, never bodies: %q", text)
	}
	if _, ok := summarizeUnreadHint(inboxBatch{}); ok {
		t.Error("empty batch must report silence, not a hint")
	}
}

func TestLocalUnreadHintOldCursorStaysBounded(t *testing.T) {
	isolateUnifiedInbox(t)
	reader := inboxTestReader
	if err := os.MkdirAll(bus.BoardDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(bus.BoardDir(), "posts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for i := int64(1); i <= 12000; i++ {
		if err := enc.Encode(bus.Post{Seq: i, From: "other", To: "someone-else", Body: strings.Repeat("x", 2048)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := enc.Encode(bus.Post{Seq: 12001, From: "manager", To: reader, Body: "new mail"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := bus.MarkSeen(reader, 1000); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	batch, err := localUnreadSnapshot(reader)
	elapsed := time.Since(start)
	t.Logf("local unread hint, old cursor + one new arrival after 12000 posts: %s", elapsed)
	if err != nil || len(batch.events) != 1 || batch.events[0].Seq != 12001 || !batch.hintIncomplete {
		t.Fatalf("batch=%+v, err=%v", batch, err)
	}
	if elapsed > 60*time.Millisecond {
		t.Fatalf("local hint took %s; want at most 60ms", elapsed)
	}
	if bus.SeenSeq(reader) != 1000 {
		t.Fatal("hint consumed mail")
	}
	if sum, ok := summarizeUnreadHint(batch); !ok || !strings.Contains(formatUnreadHint(sum), "at least 1 unread") {
		t.Fatalf("incomplete hint rendered as exact: %+v, ok=%v", sum, ok)
	}
	if sum, ok := summarizeUnreadHint(inboxBatch{hintIncomplete: true}); !ok || formatUnreadHint(sum) != "you may have unread mail — run `bashy inbox`" {
		t.Fatalf("incomplete empty tail suppressed mail: %+v, ok=%v", sum, ok)
	}
}

func TestCheckUnreadArrivalsSuppressesDuplicatesAndRehints(t *testing.T) {
	calls := 0
	snapshot := func(string) (inboxBatch, error) {
		calls++
		return inboxBatch{events: []unifiedInboxEvent{{Source: "mb", Seq: 1, From: "a", Body: "x"}}}, nil
	}
	st := inboxHintArrivals{}
	hint, next, ran := checkUnreadArrivals("r", 7, true, st, snapshot, nil)
	if !ran || hint == "" || calls != 1 {
		t.Fatalf("first arrival must hint: hint=%q ran=%v calls=%d", hint, ran, calls)
	}
	if _, _, ran := checkUnreadArrivals("r", 7, true, next, snapshot, nil); ran || calls != 1 {
		t.Fatalf("same turn must suppress without re-reading: ran=%v calls=%d", ran, calls)
	}
	hint, _, ran = checkUnreadArrivals("r", 8, true, next, snapshot, nil)
	if !ran || hint == "" || calls != 2 {
		t.Fatalf("new arrival must re-hint: hint=%q ran=%v calls=%d", hint, ran, calls)
	}
}

func TestCheckUnreadArrivalsQuietStoreSkipsReads(t *testing.T) {
	calls := 0
	snapshot := func(string) (inboxBatch, error) {
		calls++
		return inboxBatch{}, nil
	}
	st := inboxHintArrivals{}
	if _, next, ran := checkUnreadArrivals("r", 7, true, st, snapshot, nil); !ran || calls != 1 {
		t.Fatalf("first probe must read: ran=%v calls=%d", ran, calls)
	} else {
		st = next
	}
	if _, _, ran := checkUnreadArrivals("r", 7, true, st, snapshot, nil); ran || calls != 1 {
		t.Fatalf("quiet store must not re-read: ran=%v calls=%d", ran, calls)
	}
}

func TestCheckUnreadArrivalsResamplesAfterRead(t *testing.T) {
	// The first read lazily materializes cursor files, moving the fingerprint
	// without mail arriving. The gate must record the post-read generation,
	// or the very next turn re-hints the same arrival.
	calls := 0
	snapshot := func(string) (inboxBatch, error) {
		calls++
		return inboxBatch{events: []unifiedInboxEvent{{Source: "mb", Seq: 1, From: "a", Body: "x"}}}, nil
	}
	fps := []uint64{8, 8}
	refingerprint := func(string) (uint64, bool) {
		fp := fps[0]
		if len(fps) > 1 {
			fps = fps[1:]
		}
		return fp, true
	}
	st := inboxHintArrivals{}
	hint, next, ran := checkUnreadArrivals("r", 7, true, st, snapshot, refingerprint)
	if !ran || hint == "" {
		t.Fatalf("arrival must hint: hint=%q ran=%v", hint, ran)
	}
	if next.Hinted["r"] != 8 || next.Probed["r"] != 8 {
		t.Fatalf("must record the post-read generation: %+v", next)
	}
	if _, _, ran := checkUnreadArrivals("r", 8, true, next, snapshot, refingerprint); ran {
		t.Fatalf("post-read generation must suppress: calls=%d", calls)
	}
	if calls != 2 {
		t.Fatalf("expected one re-read while the store moved, got %d snapshots", calls)
	}
}

func TestCheckUnreadArrivalsSnapshotErrorRetries(t *testing.T) {
	calls := 0
	snapshot := func(string) (inboxBatch, error) {
		calls++
		return inboxBatch{}, errTestHint
	}
	st := inboxHintArrivals{}
	if hint, next, ran := checkUnreadArrivals("r", 7, true, st, snapshot, nil); hint != "" || ran {
		t.Fatalf("snapshot error must stay silent and unsaved: hint=%q ran=%v", hint, ran)
	} else if next.Probed["r"] != 0 {
		t.Fatalf("failed snapshot must not advance the probe mark: %+v", next)
	}
	_ = calls
}

type hintTestError string

func (e hintTestError) Error() string { return string(e) }

const errTestHint = hintTestError("test snapshot failure")

func TestUnreadHintNeverConsumesMail(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+reader)
	seedHintMail(t, reader)

	var buf bytes.Buffer
	emitUnreadHint([]string{"status"}, &buf, true)
	line := strings.TrimSpace(buf.String())
	if line == "" {
		t.Fatal("seeded mail produced no hint")
	}
	var nl nudgeLine
	if err := json.Unmarshal([]byte(line), &nl); err != nil {
		t.Fatalf("dispatch hint must be one JSON line on stderr: %v (%q)", err, line)
	}
	if nl.Kind != "hint" || nl.Tool != "inbox" || !strings.Contains(nl.Suggest, "bashy inbox") {
		t.Errorf("unexpected hint shape: %+v", nl)
	}
	if !strings.Contains(nl.Suggest, "conductor") || !strings.Contains(nl.Suggest, "mb:") {
		t.Errorf("hint must carry sender/source attribution: %q", nl.Suggest)
	}

	if got := bus.SeenSeq(reader); got != 0 {
		t.Fatalf("hint advanced the board cursor to %d", got)
	}
	if again, _, _ := checkUnreadArrivals(reader, 999, true, inboxHintArrivals{}, liveUnreadSnapshot, nil); again == "" {
		t.Fatal("mail waited after the hint: second view must still see it")
	}
}

func TestUnreadHintHumanModeProse(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+reader)
	seedHintMail(t, reader)

	var buf bytes.Buffer
	emitUnreadHint([]string{"status"}, &buf, false)
	out := buf.String()
	if !strings.Contains(out, "bashy inbox") {
		t.Fatalf("human hint must point at bashy inbox: %q", out)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("human mode must not emit JSON: %q", out)
	}
}

func TestUnreadHintIsolatesInstances(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	other := "hint-other-reader"
	registerTestInboxAgent(t, os.Getenv("BASHY_FLEET_DIR"), other)
	if err := bus.PostMessage(bus.Post{From: "conductor", To: other, Body: "other's mail"}); err != nil {
		t.Fatal(err)
	}

	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+inboxTestReader)
	var buf bytes.Buffer
	emitUnreadHint([]string{"status"}, &buf, true)
	if buf.String() != "" {
		t.Fatalf("cross-instance leakage: hint for %q on %q's mail: %q", inboxTestReader, other, buf.String())
	}

	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+other)
	buf.Reset()
	emitUnreadHint([]string{"status"}, &buf, true)
	if !strings.Contains(buf.String(), "1 unread") {
		t.Fatalf("owner saw no hint for its own mail: %q", buf.String())
	}
}

func TestUnreadHintRetiredPrincipalStaysSilent(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	seedHintMail(t, reader)
	// A stale session whose agent no longer has a live fleet definition must
	// not surface archived mail: silence, not another instance's hint.
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/retired-gone")
	if _, retired, err := resolveHintReader(""); err != nil || !retired {
		t.Fatalf("retired principal must resolve retired=true: retired=%v err=%v", retired, err)
	}
	var buf bytes.Buffer
	emitUnreadHint([]string{"status"}, &buf, true)
	if buf.String() != "" {
		t.Fatalf("retired instance hinted: %q", buf.String())
	}
}

func TestUnreadHintSkipsReadersAndSwitches(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+reader)
	seedHintMail(t, reader)
	var buf bytes.Buffer
	for _, argv := range [][]string{{"inbox"}, {"mb"}, {"notify"}, {"serve"}, {"mcp"}, {"inbox-hook"}, {"-c"}, {"./script.sh"}} {
		buf.Reset()
		emitUnreadHint(argv, &buf, true)
		if buf.String() != "" {
			t.Errorf("verb %q must not probe: %q", argv, buf.String())
		}
	}
	t.Setenv("BASHY_HINTS", "off")
	buf.Reset()
	emitUnreadHint([]string{"status"}, &buf, true)
	if buf.String() != "" {
		t.Errorf("BASHY_HINTS=off must silence the hint: %q", buf.String())
	}
}

func TestSniffHookEventBothCasings(t *testing.T) {
	if got := sniffHookEvent([]byte(`{"hook_event_name":"SessionStart","session_id":"s"}`)); got != "SessionStart" {
		t.Errorf("snake SessionStart: %q", got)
	}
	if got := sniffHookEvent([]byte(`{"hookEventName":"UserPromptSubmit","prompt":"hi"}`)); got != "UserPromptSubmit" {
		t.Errorf("camel UserPromptSubmit: %q", got)
	}
	if got := sniffHookEvent([]byte(`{"hookEventName":"PreInvocation","invocationNum":2}`)); got != "PreInvocation" {
		t.Errorf("camel PreInvocation: %q", got)
	}
	if got := sniffHookEvent([]byte(`{"hook_event_name":"preinvocation"}`)); got != "PreInvocation" {
		t.Errorf("lower preinvocation: %q", got)
	}
	if got := sniffHookEvent([]byte(`{"hookEventName":"Stop"}`)); got != "Stop" {
		t.Errorf("passthrough event: %q", got)
	}
	if got := sniffHookEvent([]byte(`not json`)); got != "" {
		t.Errorf("garbage must yield no event: %q", got)
	}
	if got := sniffHookEvent(nil); got != "" {
		t.Errorf("empty input must yield no event: %q", got)
	}
}

func TestInboxHookSeededDeliveryEnvelope(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	seedHintMail(t, reader)

	stdin := strings.NewReader(`{"hook_event_name":"SessionStart","session_id":"s1"}`)
	var stdout, stderr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--as", reader}, stdin, &stdout, &stderr); rc != 0 {
		t.Fatalf("hook exit=%d stderr=%q", rc, stderr.String())
	}
	var env struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	line := strings.TrimSpace(stdout.String())
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		t.Fatalf("hook stdout must be exactly one JSON envelope: %v (%q)", err, line)
	}
	if env.HookSpecificOutput.HookEventName != "SessionStart" {
		t.Errorf("event mismatch: %+v", env.HookSpecificOutput)
	}
	for _, want := range []string{"2 unread", "mb:", "conductor", "bashy inbox"} {
		if !strings.Contains(env.HookSpecificOutput.AdditionalContext, want) {
			t.Errorf("envelope context missing %q: %q", want, env.HookSpecificOutput.AdditionalContext)
		}
	}
	firstFP, _ := inboxSourcesFingerprint(reader)
	firstState := loadInboxHintArrivals()

	// Same turn, same arrival: the hook stays silent (duplicate suppression).
	stdout.Reset()
	if rc := dispatchInboxHookTo([]string{"--as", reader}, strings.NewReader(`{"hookEventName":"SessionStart"}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("second hook exit=%d", rc)
	}
	if stdout.String() != "" {
		fp, ok := inboxSourcesFingerprint(reader)
		t.Fatalf("duplicate notice within the turn: %q (first fingerprint=%d state=%+v; second fingerprint=%d valid=%v state=%+v)", stdout.String(), firstFP, firstState, fp, ok, loadInboxHintArrivals())
	}

	// Newly arrived mail re-hints on the next turn boundary.
	if err := bus.PostMessage(bus.Post{From: "conductor", To: reader, Body: "late mail"}); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if rc := dispatchInboxHookTo([]string{"--as", reader, "--for", "UserPromptSubmit"}, nil, &stdout, &stderr); rc != 0 {
		t.Fatalf("third hook exit=%d", rc)
	}
	if !strings.Contains(stdout.String(), `"hookEventName":"UserPromptSubmit"`) || !strings.Contains(stdout.String(), "bashy inbox") {
		t.Fatalf("new arrival did not re-hint: %q", stdout.String())
	}
}

func TestInboxHookEmptyStaysSilent(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	var stdout, stderr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--as", reader}, strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("hook exit=%d stderr=%q", rc, stderr.String())
	}
	if stdout.String() != "" {
		t.Fatalf("empty inbox must stay silent on stdout: %q", stdout.String())
	}
}

func TestInboxHookInjectStepsEnvelopeAndQuietObject(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader

	// 1. Unknown --format fails closed with cause and fix on stderr.
	var stdout, stderr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--format", "bogus"}, nil, &stdout, &stderr); rc != 2 {
		t.Fatalf("unknown format rc=%d, want 2", rc)
	}
	if !strings.Contains(stderr.String(), "fix:") || stdout.Len() != 0 {
		t.Fatalf("unknown format stderr=%q stdout=%q", stderr.String(), stdout.String())
	}

	// 2. Empty inbox emits {} so Antigravity's protojson parser always gets an object.
	stdout.Reset()
	stderr.Reset()
	if rc := dispatchInboxHookTo([]string{"--as", reader, "--format", "inject-steps"}, strings.NewReader(`{"hookEventName":"PreInvocation","invocationNum":1}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("empty inject-steps rc=%d stderr=%q", rc, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "{}" {
		t.Fatalf("empty inject-steps stdout=%q, want {}", stdout.String())
	}

	// 3. Seeded mail emits injectSteps[0].systemMessage.systemMessage without consuming mail.
	seedHintMail(t, reader)
	stdout.Reset()
	if rc := dispatchInboxHookTo([]string{"--as", reader, "--format", "inject-steps"}, strings.NewReader(`{"hookEventName":"PreInvocation","invocationNum":1}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("seeded inject-steps rc=%d stderr=%q", rc, stderr.String())
	}
	var env struct {
		InjectSteps []struct {
			SystemMessage struct {
				SystemMessage string `json:"systemMessage"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &env); err != nil {
		t.Fatalf("decode injectSteps envelope: %v (%q)", err, stdout.String())
	}
	if len(env.InjectSteps) != 1 {
		t.Fatalf("want 1 injected step, got %+v", env)
	}
	gotHint := env.InjectSteps[0].SystemMessage.SystemMessage
	for _, want := range []string{"2 unread", "mb:", "conductor", "bashy inbox"} {
		if !strings.Contains(gotHint, want) {
			t.Errorf("injectSteps systemMessage %q missing %q", gotHint, want)
		}
	}
	if got := bus.SeenSeq(reader); got != 0 {
		t.Fatalf("inject-steps hook consumed mail: SeenSeq=%d", got)
	}

	// 4. Duplicate invocation in the same turn emits {}.
	stdout.Reset()
	if rc := dispatchInboxHookTo([]string{"--as", reader, "--format", "inject-steps"}, strings.NewReader(`{"hookEventName":"PreInvocation"}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("duplicate inject-steps rc=%d", rc)
	}
	if strings.TrimSpace(stdout.String()) != "{}" {
		t.Fatalf("duplicate inject-steps must emit {}, got %q", stdout.String())
	}

	// 5. Kill switches and retired principals still emit {} on stdout under inject-steps.
	t.Setenv("BASHY_CHAT_INBOX", "off")
	stdout.Reset()
	if rc := dispatchInboxHookTo([]string{"--as", reader, "--format", "inject-steps"}, nil, &stdout, &stderr); rc != 0 || strings.TrimSpace(stdout.String()) != "{}" {
		t.Fatalf("BASHY_CHAT_INBOX=off inject-steps: rc=%d stdout=%q", rc, stdout.String())
	}
	t.Setenv("BASHY_CHAT_INBOX", "")
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/retired-gone")
	stdout.Reset()
	if rc := dispatchInboxHookTo([]string{"--format", "inject-steps"}, nil, &stdout, &stderr); rc != 0 || strings.TrimSpace(stdout.String()) != "{}" {
		t.Fatalf("retired principal inject-steps: rc=%d stdout=%q", rc, stdout.String())
	}
}

// TestInboxHookLargeBoardStaysFast is the Sprint 321 hook-latency regression
// test (conductor live test 2026-10-09: inbox-hook took 34-101 s on a host
// with ~3500 board posts and hundreds of meet rooms, so Claude Code killed it
// at its 30 s hook timeout). Root cause: every directed board post re-read
// and re-parsed the whole sprint queue through bus.HostRoles. A board with
// thousands of posts plus a megabyte-scale sprint queue must still serve the
// hook in well under the 30 s harness timeout.
func TestInboxHookLargeBoardStaysFast(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	seedLargeSprintQueue(t, 400)
	seedLargeBoard(t, reader, 2500)

	start := time.Now()
	var stdout, stderr bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--as", reader}, strings.NewReader(`{"hook_event_name":"SessionStart"}`), &stdout, &stderr); rc != 0 {
		t.Fatalf("hook exit=%d stderr=%q", rc, stderr.String())
	}
	elapsed := time.Since(start)
	if stdout.String() == "" {
		t.Fatal("seeded mail produced no hook envelope")
	}
	if elapsed >= 5*time.Second {
		t.Fatalf("hook took %v on a large board, budget is 5s", elapsed)
	}
	t.Logf("hook on 2500-post board with 400-story queue: %v", elapsed)
}

// seedLargeBoard appends n directed posts straight to the board log. It
// bypasses bus.PostMessage (which re-reads the board per post) because the
// cost under test is the READ path, not the write path.
func seedLargeBoard(t *testing.T, reader string, n int) {
	t.Helper()
	dir := os.Getenv("BASHY_MB_DIR")
	f, err := os.OpenFile(filepath.Join(dir, "posts.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for i := 1; i <= n; i++ {
		if err := enc.Encode(bus.Post{
			SchemaVersion: "v1",
			Seq:           int64(i),
			At:            "2026-10-09T00:00:00Z",
			From:          "conductor",
			To:            reader,
			Topic:         "harness",
			Body:          fmt.Sprintf("bulk seeded mail %d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// seedLargeSprintQueue writes a megabyte-scale sprint queue into the isolated
// sprint store. The inbox read path resolves role addresses through
// bus.HostRoles on every directed post, and the weave source re-reads this
// file per call — that per-post re-read is the cost this test pins down.
func seedLargeSprintQueue(t *testing.T, stories int) {
	t.Helper()
	dir := os.Getenv("BASHY_SPRINT_DIR")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 8*1024)
	list := make([]map[string]any, 0, stories)
	for i := 1; i <= stories; i++ {
		list = append(list, map[string]any{
			"id":         i,
			"title":      fmt.Sprintf("bulk story %d", i),
			"column":     "doing",
			"continuity": pad,
		})
	}
	q := map[string]any{"next_id": 1, "next_story_id": stories + 1, "stories": list}
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "queue.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInboxHookDoesNotConsume(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	seedHintMail(t, reader)
	var stdout, stderr bytes.Buffer
	dispatchInboxHookTo([]string{"--as", reader}, strings.NewReader(`{}`), &stdout, &stderr)
	if got := bus.SeenSeq(reader); got != 0 {
		t.Fatalf("hook advanced the board cursor to %d", got)
	}
	prepared := unifiedTurnPreamble(reader)
	if !strings.Contains(prepared.Text, "seeded board mail") {
		t.Fatalf("mail missing from managed delivery after hook: %q", prepared.Text)
	}
}

// TestInboxHookCommandCarriesStoresAndIdentity pins what the installed hook
// entries must carry so the hook finds the right stores: the absolute bashy
// binary (stores resolve from the harness's own environment, so no store path
// is baked), the turn event, and the baked identity that scopes the read to
// the instance's own cursors and authorized role mail.
func TestInboxHookCommandCarriesStoresAndIdentity(t *testing.T) {
	withAs := inboxHookCommand("/bin/bashy", "SessionStart", "alice")
	for _, want := range []string{"/bin/bashy", "inbox-hook", "--for SessionStart", "--as alice"} {
		if !strings.Contains(withAs, want) {
			t.Errorf("hook command %q missing %q", withAs, want)
		}
	}
	withoutAs := inboxHookCommand("/bin/bashy", "UserPromptSubmit", "")
	if !strings.Contains(withoutAs, "--for UserPromptSubmit") {
		t.Errorf("hook command %q missing the event", withoutAs)
	}
	if strings.Contains(withoutAs, "--as") {
		t.Errorf("empty identity must leave attribution ambient, not bake --as: %q", withoutAs)
	}
	m := map[string]any{}
	mergeClaudeInboxHooks(m, "/bin/bashy", "alice")
	for _, event := range inboxHookEvents {
		if !claudeHookHasCommand(m, event) {
			t.Errorf("merged claude settings carry no hook for %s", event)
		}
	}
	block := codexInboxHookBlock("/bin/bashy", "alice")
	for _, event := range inboxHookEvents {
		if !strings.Contains(block, "inbox-hook --for "+event+" --as alice") {
			t.Errorf("codex block missing hook for %s: %q", event, block)
		}
	}
}

func TestClaudeHooksMergePreservesAndIdempotent(t *testing.T) {
	m := map[string]any{
		"env":   map[string]any{"CLAUDE_CODE_SHELL": "/bin/bashy"},
		"model": "opus",
		"hooks": map[string]any{
			"PreToolUse": []any{"keep-me"},
		},
	}
	if !mergeClaudeInboxHooks(m, "/bin/bashy", "alice") {
		t.Fatal("first merge must report a change")
	}
	hooks := m["hooks"].(map[string]any)
	for _, event := range []string{"SessionStart", "UserPromptSubmit"} {
		if !claudeHookHasCommand(m, event) {
			t.Errorf("missing hook group for %s: %v", event, hooks[event])
		}
	}
	if m["env"].(map[string]any)["CLAUDE_CODE_SHELL"] != "/bin/bashy" || m["model"] != "opus" {
		t.Errorf("unrelated settings not preserved: %v", m)
	}
	if hooks["PreToolUse"].([]any)[0] != "keep-me" {
		t.Errorf("unrelated hook group not preserved: %v", hooks)
	}
	before, _ := json.Marshal(m)
	if mergeClaudeInboxHooks(m, "/bin/bashy", "alice") {
		t.Error("second merge must be a no-op")
	}
	after, _ := json.Marshal(m)
	if string(before) != string(after) {
		t.Errorf("merge not idempotent:\n%s\n%s", before, after)
	}
}

func TestClaudeHooksStripOnlyOurs(t *testing.T) {
	m := map[string]any{}
	mergeClaudeInboxHooks(m, "/bin/bashy", "alice")
	hooks := m["hooks"].(map[string]any)
	hooks["PreToolUse"] = []any{"keep-me"}
	if !stripClaudeInboxHooks(m) {
		t.Fatal("strip must report a change")
	}
	if claudeHookHasCommand(m, "SessionStart") || claudeHookHasCommand(m, "UserPromptSubmit") {
		t.Errorf("inbox hooks remain: %v", m["hooks"])
	}
	if m["hooks"].(map[string]any)["PreToolUse"].([]any)[0] != "keep-me" {
		t.Errorf("unrelated hook group damaged: %v", m["hooks"])
	}
	m2 := map[string]any{}
	mergeClaudeInboxHooks(m2, "/bin/bashy", "")
	if !stripClaudeInboxHooks(m2) || len(m2) != 0 {
		t.Errorf("strip must prune emptied hooks key: %v", m2)
	}
}

func TestCodexHookBlockRoundTrip(t *testing.T) {
	orig := "check_for_update_on_startup = false\nmodel = \"gpt-6.1-sol\"\n"
	block := codexInboxHookBlock("/bin/bashy", "alice")
	for _, want := range []string{"[[hooks.SessionStart]]", "[[hooks.UserPromptSubmit]]", "inbox-hook --for SessionStart --as alice", "inbox-hook --for UserPromptSubmit --as alice"} {
		if !strings.Contains(block, want) {
			t.Errorf("codex block missing %q:\n%s", want, block)
		}
	}
	merged := replaceCodexHookBlock(orig, block)
	if !strings.HasPrefix(merged, orig) || !strings.Contains(merged, "[[hooks.SessionStart.hooks]]") {
		t.Errorf("merge damaged unrelated TOML:\n%s", merged)
	}
	again := replaceCodexHookBlock(merged, codexInboxHookBlock("/bin/bashy", "alice"))
	if again != merged {
		t.Errorf("re-install must be stable:\n%s\n%s", merged, again)
	}
	updated := replaceCodexHookBlock(merged, codexInboxHookBlock("/other/bashy", "bob"))
	if !strings.Contains(updated, "/other/bashy") || strings.Contains(updated, "/bin/bashy") {
		t.Errorf("shell/identity change must update in place:\n%s", updated)
	}
	restored, ok := removeCodexHookBlock(updated)
	if !ok || restored != orig {
		t.Errorf("uninstall must restore the file byte-for-byte: ok=%v got:\n%q want:\n%q", ok, restored, orig)
	}
	if _, ok := removeCodexHookBlock(orig); ok {
		t.Error("remove on a file without the block must report absent")
	}
}

func TestHookWriterRejectsNonHookAgents(t *testing.T) {
	oldErr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	errDone := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r)
		errDone <- buf.String()
	}()
	rc := dispatchInstallAgentHooks("opencode", "/bin/bashy", "", false, false, false, false)
	_ = w.Close()
	os.Stderr = oldErr
	errOut := <-errDone
	if rc != 1 {
		t.Errorf("opencode hooks must be an explicit unsupported error, got %d", rc)
	}
	for _, want := range []string{"fallback:", "next bashy inbox", "fix:"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("opencode --hooks stderr %q missing %q", errOut, want)
		}
	}

	out, checkRC := captureHookStdout(t, func() int {
		return dispatchInstallAgentHooks("opencode", "/bin/bashy", "", false, false, false, true)
	})
	if checkRC != 1 || !strings.Contains(out, "opencode hooks: not supported — fallback:") {
		t.Errorf("opencode --hooks --check rc=%d out=%q", checkRC, out)
	}

	if _, dryRC := captureHookStdout(t, func() int {
		return dispatchInstallAgentHooks("claude", "/bin/bashy", "alice", false, true, false, false)
	}); dryRC != 0 {
		t.Errorf("dry-run must succeed, got %d", dryRC)
	}
}

func setupHookTestHome(t *testing.T) (home, shell string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("BASHY_SHIM_DIR", filepath.Join(home, "shims"))
	shell = filepath.Join(t.TempDir(), "bashy")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", shell)
	t.Setenv("BASHY_PREFS", "")
	return home, shell
}

func captureHookStdout(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r)
		done <- buf.String()
	}()
	code := fn()
	_ = w.Close()
	os.Stdout = old
	return <-done, code
}

func TestAgyHooksInstallCheckUninstallAndDryRun(t *testing.T) {
	for _, project := range []bool{false, true} {
		name := "user"
		if project {
			name = "project"
		}
		t.Run(name, func(t *testing.T) {
			_, shell := setupHookTestHome(t)
			if project {
				ws := t.TempDir()
				origWD, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Chdir(ws); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chdir(origWD) })
			}

			path := agyHooksConfigPath(project)
			// Dry-run prints the entry and writes nothing.
			args := []string{"agy", "--hooks", "--as", "alice"}
			if project {
				args = append(args, "--project")
			}
			out, code := captureHookStdout(t, func() int {
				return dispatchInstallAgent(append(append([]string{}, args...), "--dry-run"))
			})
			if code != 0 || !strings.Contains(out, `"bashy-inbox"`) || !strings.Contains(out, "--format inject-steps --for PreInvocation --as alice") {
				t.Fatalf("agy dry-run code=%d out=%s", code, out)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("dry-run created %s", path)
			}

			// Seed a fake settings file with an existing named hook that must survive.
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			seed := `{"lint-checker":{"PostToolUse":[{"matcher":"run_command","hooks":[{"command":"./lint.sh"}]}]}}` + "\n"
			if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
				t.Fatal(err)
			}
			if rc := dispatchInstallAgentHooks("agy", shell, "", project, false, false, true); rc == 0 {
				t.Fatal("check before install unexpectedly succeeded")
			}

			// Install merges bashy-inbox alongside lint-checker and is idempotent.
			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(args)
			})
			if code != 0 || !strings.Contains(out, "SessionStart + PreInvocation") {
				t.Fatalf("agy install code=%d out=%s", code, out)
			}
			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(args)
			})
			if code != 0 || !strings.Contains(out, "already present") {
				t.Fatalf("agy second install code=%d out=%s", code, out)
			}

			checkArgs := []string{"agy", "--hooks", "--check"}
			if project {
				checkArgs = append(checkArgs, "--project")
			}
			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(checkArgs)
			})
			if code != 0 || !strings.Contains(out, "agy hooks: OK") || !strings.Contains(out, "PreInvocation") {
				t.Fatalf("agy check code=%d out=%s", code, out)
			}

			doc, err := readJSONFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if doc["lint-checker"] == nil {
				t.Fatalf("agy install clobbered sibling named hook: %v", doc)
			}
			// Disabling bashy-inbox makes --check report missing.
			doc[agyInboxHookName].(map[string]any)["enabled"] = false
			rawDisabled, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, append(rawDisabled, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
			if rc := dispatchInstallAgentHooks("agy", shell, "", project, false, false, true); rc == 0 {
				t.Fatal("disabled agy hook passed --check")
			}

			// Uninstall removes bashy-inbox and preserves lint-checker.
			unArgs := []string{"agy", "--hooks", "--uninstall"}
			if project {
				unArgs = append(unArgs, "--project")
			}
			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(unArgs)
			})
			if code != 0 || !strings.Contains(out, "removed inbox hooks") {
				t.Fatalf("agy uninstall code=%d out=%s", code, out)
			}
			doc, err = readJSONFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if doc[agyInboxHookName] != nil || doc["lint-checker"] == nil {
				t.Fatalf("agy uninstall post-state wrong: %v", doc)
			}
			if rc := dispatchInstallAgentHooks("agy", shell, "", project, false, false, true); rc == 0 {
				t.Fatal("agy check passed after uninstall")
			}
		})
	}
}

func TestMuseHooksInstallCheckUninstallAndDryRun(t *testing.T) {
	for _, project := range []bool{false, true} {
		name := "user"
		if project {
			name = "project"
		}
		t.Run(name, func(t *testing.T) {
			_, shell := setupHookTestHome(t)
			if project {
				ws := t.TempDir()
				origWD, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Chdir(ws); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chdir(origWD) })
			}

			path := museHooksConfigPath(project)
			args := []string{"muse", "--hooks", "--as", "bob"}
			if project {
				args = append(args, "--project")
			}
			out, code := captureHookStdout(t, func() int {
				return dispatchInstallAgent(append(append([]string{}, args...), "--dry-run"))
			})
			if code != 0 || !strings.Contains(out, "--for UserPromptSubmit --as bob") {
				t.Fatalf("muse dry-run code=%d out=%s", code, out)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("dry-run created %s", path)
			}

			// Seed fake settings file with sibling keys and unrelated PreToolUse hook.
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			seed := `{"keep":true,"hooks":{"PreToolUse":["keep-me"]}}` + "\n"
			if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
				t.Fatal(err)
			}
			if rc := dispatchInstallAgentHooks("muse", shell, "", project, false, false, true); rc == 0 {
				t.Fatal("muse check before install unexpectedly succeeded")
			}

			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(args)
			})
			if code != 0 || !strings.Contains(out, "SessionStart + UserPromptSubmit") {
				t.Fatalf("muse install code=%d out=%s", code, out)
			}
			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(args)
			})
			if code != 0 || !strings.Contains(out, "already present") {
				t.Fatalf("muse second install code=%d out=%s", code, out)
			}

			checkArgs := []string{"muse", "--hooks", "--check"}
			if project {
				checkArgs = append(checkArgs, "--project")
			}
			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(checkArgs)
			})
			if code != 0 || !strings.Contains(out, "muse hooks: OK") {
				t.Fatalf("muse check code=%d out=%s", code, out)
			}

			doc, err := readJSONFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !project && doc["schema_version"] == nil {
				t.Fatalf("user muse settings.json missing schema_version: %v", doc)
			}
			if doc["keep"] != true {
				t.Fatalf("muse install lost sibling key: %v", doc)
			}

			unArgs := []string{"muse", "--hooks", "--uninstall"}
			if project {
				unArgs = append(unArgs, "--project")
			}
			out, code = captureHookStdout(t, func() int {
				return dispatchInstallAgent(unArgs)
			})
			if code != 0 || !strings.Contains(out, "removed inbox hooks") {
				t.Fatalf("muse uninstall code=%d out=%s", code, out)
			}
			doc, err = readJSONFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if claudeHookHasCommand(doc, "SessionStart") || claudeHookHasCommand(doc, "UserPromptSubmit") {
				t.Fatalf("muse uninstall left inbox hooks: %v", doc)
			}
			if doc["keep"] != true || doc["hooks"].(map[string]any)["PreToolUse"].([]any)[0] != "keep-me" {
				t.Fatalf("muse uninstall damaged unrelated keys: %v", doc)
			}
			if rc := dispatchInstallAgentHooks("muse", shell, "", project, false, false, true); rc == 0 {
				t.Fatal("muse check passed after uninstall")
			}
		})
	}
}

// Sprint 413 #1838: a chat session launched with BASHY_CHAT_INBOX=off (the
// agent bench's unattended PTY) inherits that variable into every bashy the
// agent runs. The unread hint must stay silent there — no count, no sender
// names — while an ordinary session with the same mail still gets it.
func TestUnreadHintSilentUnderChatInboxOff(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	reader := inboxTestReader
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/"+reader)
	seedHintMail(t, reader)

	t.Setenv("BASHY_CHAT_INBOX", "off")
	var buf bytes.Buffer
	emitUnreadHint([]string{"status"}, &buf, true)
	if got := buf.String(); got != "" {
		t.Fatalf("BASHY_CHAT_INBOX=off leaked an unread hint: %q", got)
	}
	var out, errb bytes.Buffer
	if rc := dispatchInboxHookTo([]string{"--for", "SessionStart"}, nil, &out, &errb); rc != 0 || out.Len() != 0 {
		t.Fatalf("inbox-hook under BASHY_CHAT_INBOX=off: rc=%d stdout=%q", rc, out.String())
	}

	t.Setenv("BASHY_CHAT_INBOX", "")
	buf.Reset()
	emitUnreadHint([]string{"status"}, &buf, true)
	if !strings.Contains(buf.String(), "conductor") {
		t.Fatalf("normal session lost its unread hint: %q", buf.String())
	}
}

// A native agent session — a vendor CLI with no declared identity — is told
// about mail sent to its ad hoc identity on its next ordinary command. The
// identity is borrowed for the lookup: the command that follows the hint sees
// no instance stamped on the process.
func TestUnreadHintReachesANativeAgentSession(t *testing.T) {
	isolateUnifiedInbox(t)
	isolateHintState(t)
	for _, env := range []string{"BASHY_PRINCIPAL", "BASHY_INSTANCE", "BASHY_AGENT", "WEAVE_AGENT",
		"BASHY_AGENT_ID", "WEAVE_CONDUCTOR", "BASHY_SESSION_CLAIM", bus.AdHocIdentityEnv} {
		t.Setenv(env, "")
	}
	priorDetect, priorSession, priorNotice, priorOn := bus.DetectHarness, bus.CurrentSessionClaim, bus.AdHocNotice, bus.AdHocIdentity
	bus.DetectHarness = func() (string, bool) { return "claude", true }
	bus.CurrentSessionClaim = func(string) string { return "native-session-1" }
	var named bytes.Buffer
	bus.AdHocNotice = &named
	bus.AdHocIdentity = false
	t.Cleanup(func() {
		bus.DetectHarness, bus.CurrentSessionClaim, bus.AdHocNotice, bus.AdHocIdentity = priorDetect, priorSession, priorNotice, priorOn
	})

	// First command: no mail yet, so no hint — but the session now has a name.
	var buf bytes.Buffer
	emitUnreadHint([]string{"status"}, &buf, true)
	if buf.String() != "" {
		t.Fatalf("hint with no mail: %q", buf.String())
	}
	all, err := bus.InstanceStoreFn().List()
	if err != nil || len(all) != 1 || !strings.HasPrefix(all[0].Label, "claude-") {
		t.Fatalf("instances after the first command = %+v, %v; want one ad hoc claude instance", all, err)
	}
	inst := all[0]
	if !strings.Contains(named.String(), inst.Label) {
		t.Fatalf("the session was not told its name: %q", named.String())
	}
	if os.Getenv("BASHY_INSTANCE") != "" || bus.AdHocIdentity {
		t.Fatalf("the borrowed identity leaked into the command: BASHY_INSTANCE=%q on=%v", os.Getenv("BASHY_INSTANCE"), bus.AdHocIdentity)
	}

	// Mail arrives for it; the next command says so, without the body.
	if err := bus.PostMessage(bus.Post{From: "conductor", To: inst.MailAddress(), Body: "reply for the native session"}); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	emitUnreadHint([]string{"status"}, &buf, true)
	if got := buf.String(); !strings.Contains(got, "1 unread") || strings.Contains(got, "reply for the native session") {
		t.Fatalf("hint = %q, want one unread and no body", got)
	}

	// Switched off, the session is left as it was before: no name, no hint.
	t.Setenv(bus.AdHocIdentityEnv, "off")
	t.Setenv("BASHY_HINTS_STATE", filepath.Join(t.TempDir(), "inbox-hints.json"))
	buf.Reset()
	emitUnreadHint([]string{"status"}, &buf, true)
	if buf.String() != "" {
		t.Fatalf("hint with the ad hoc identity off: %q", buf.String())
	}
}
