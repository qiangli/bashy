package membernotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/userprefs"
)

const member = "member-fixture"

func runNotify(t *testing.T, args ...string) string {
	t.Helper()
	cmd := bus.NewNotifyCmd()
	Mount(cmd, os.Args[0])
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("notify %v: %v\n%s", args, err, out)
	}
	return out.String()
}

func TestMemberNotifyPendingToDeviceAndReply(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv(userprefs.DirEnv, t.TempDir())
	t.Setenv("TZ", "UTC")
	t.Setenv("BASHY_MEET_DIR", t.TempDir())
	t.Setenv(ask.DirEnv, t.TempDir())
	t.Setenv("BASHY_TODO_DIR", t.TempDir())
	t.Setenv("BASHY_PRINCIPAL", member)
	// A session-instance stamp (set by agent/weave sessions) makes
	// BoardIdentity answer as that instance, not as this member, and the
	// pending list comes back empty. Clear it so the fixture member is
	// the identity under test on every host.
	t.Setenv("BASHY_INSTANCE", "")
	t.Setenv("BASHY_AGENT", "")
	t.Setenv("BASHY_SPRINT", "")

	conversation, err := meet.Create(meet.CreateOptions{
		Topic: "public fixture", Human: member, NoSecretary: true, Out: meet.OutStore,
	})
	if err != nil {
		t.Fatal(err)
	}
	otherRoom, err := meet.Create(meet.CreateOptions{
		Topic: "unrelated fixture", Human: "non-member", NoSecretary: true, Out: meet.OutStore,
	})
	if err != nil {
		t.Fatal(err)
	}
	appendMessage := func(id, from, to, text string) {
		t.Helper()
		if err := meet.AppendEvent(id, meet.Event{Kind: "message", Speaker: from, To: to, Text: text, TS: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	appendMessage(conversation.ID, "peer-fixture", "", "seen fixture")
	if err := meet.MarkSeen(conversation.ID, member); err != nil {
		t.Fatal(err)
	}
	appendMessage(conversation.ID, "peer-fixture", "", "fixture message for @"+member)
	appendMessage(conversation.ID, "peer-fixture", "", "fixture activity")
	appendMessage(conversation.ID, member, "", "my own message")
	appendMessage(conversation.ID, "peer-fixture", "non-member", "addressed elsewhere")
	appendMessage(otherRoom.ID, "peer-fixture", "", "outside room @"+member)

	raise := func(label string) ask.Request {
		t.Helper()
		r, err := ask.Raise(ask.ApprovalSpec{Source: "fixture", Prompt: label, Argv: []string{label}})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	pending := raise("approval body fixture")
	decided := raise("decided fixture")
	if err := decide(member, decided.ID, decided.Approval.Token, ask.VerdictDeny); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_PRINCIPAL", "non-member")
	otherApproval := raise("another member's approval")
	if err := decide(member, otherApproval.ID, otherApproval.Approval.Token, ask.VerdictAllow); err == nil {
		t.Fatal("another member's approval was accepted")
	}
	t.Setenv("BASHY_PRINCIPAL", member)

	tasks, err := todo.UserStore(member)
	if err != nil {
		t.Fatal(err)
	}
	task, err := todo.Add(tasks, "pending task fixture", "", "", nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	closed, err := todo.Add(tasks, "closed task fixture", "", "", nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := todo.SetStatus(tasks, closed.ID, todo.StatusDone); err != nil {
		t.Fatal(err)
	}
	payload := runNotify(t, "status", "--json")
	var current status
	if err := json.Unmarshal([]byte(payload), &current); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(current.Pending))
	for _, item := range current.Pending {
		got = append(got, item.Kind+":"+item.Ref)
	}
	want := []string{"approval:" + pending.ID, "mention:" + conversation.ID, "room:" + conversation.ID, "task:" + task.ID}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pending = %v, want %v", got, want)
	}
	card := runNotify(t, "status", "--card")
	if !strings.Contains(card, "ui://notify/status") || !strings.Contains(card, pending.ID) {
		t.Fatalf("card does not represent the pending approval: %s", card)
	}
	if strings.Contains(payload+card, "fixture message") || strings.Contains(payload+card, "approval body") {
		t.Fatalf("status leaked a body: %s", payload)
	}

	store, err := state.Open("notify", member)
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	fake := map[string]route{
		"desktop": {available: true, send: func(_ context.Context, item Item) error {
			subjects = append(subjects, item.Subject)
			return nil
		}},
		"web": {available: true},
	}
	prefs := preferences{Routes: []string{"desktop", "web"}}
	daytime := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for range 2 {
		if err := deliver(t.Context(), store, prefs, fake, current.Pending, daytime, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(subjects) != len(want) || !slices.Contains(subjects, "Approval waiting") ||
		!slices.Contains(subjects, "You were mentioned in a room") {
		t.Fatalf("device received %v", subjects)
	}
	web, err := webItems(store, current.Pending)
	if err != nil || !reflect.DeepEqual(web, current.Pending) {
		t.Fatalf("web = %v, %v", web, err)
	}

	previousStart := meet.StartRoomSecretary
	meet.StartRoomSecretary = func(context.Context, meet.RoomSecretaryStartRequest) (string, error) {
		t.Fatal("quick reply tried to start a model")
		return "", nil
	}
	t.Cleanup(func() { meet.StartRoomSecretary = previousStart })
	if err := reply(t.Context(), localReply(""), member, otherRoom.ID, "outside reply"); err == nil {
		t.Fatal("quick reply accepted a non-member")
	}
	runNotify(t, "reply", conversation.ID, "quick reply fixture")
	visible, broadcast, _, err := meet.HistoryRecords(conversation.ID, "peer-fixture", 0)
	if err != nil {
		t.Fatal(err)
	}
	replies := 0
	for _, record := range append(visible, broadcast...) {
		if record.Event.Speaker == member && record.Event.Text == "quick reply fixture" {
			replies++
		}
	}
	if replies != 1 {
		t.Fatalf("transcript has %d quick replies, want 1", replies)
	}

	if output := runNotify(t, "open", "approval", pending.ID); !strings.Contains(output, pending.Approval.Token) {
		t.Fatalf("open did not show the approval token: %s", output)
	}
	runNotify(t, "approve", pending.ID, pending.Approval.Token)
	current, err = snapshot(member, time.Now())
	if err != nil || slices.ContainsFunc(current.Pending, func(item Item) bool { return item.Kind == "approval" }) {
		t.Fatalf("approval remains pending after decision: %v, %v", current.Pending, err)
	}
}

func TestDesktopRoutesUseSubjectAsArgument(t *testing.T) {
	subject := "short subject"
	for name, want := range map[string]string{"darwin": "osascript", "linux": "notify-send"} {
		t.Run(name, func(t *testing.T) {
			n := 0
			send := desktop(name, func(ctx context.Context, program string, args ...string) *exec.Cmd {
				n++
				if program != want || args[len(args)-1] != subject {
					t.Fatalf("got %s %v", program, args)
				}
				return exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
			})
			if err := send(t.Context(), subject); err != nil || n != 1 {
				t.Fatalf("dispatches = %d, error = %v", n, err)
			}
		})
	}
}

func TestRoutesQuietMuteAndRetry(t *testing.T) {
	store, err := state.OpenAt(t.TempDir(), "notify", member)
	if err != nil {
		t.Fatal(err)
	}
	pending := []Item{{Kind: "room", Ref: "room-fixture", Room: "room-fixture", State: "unread", Subject: "New room activity"}}
	var calls int
	routes := map[string]route{
		"desktop": {available: true, send: func(context.Context, Item) error {
			calls++
			if calls == 1 {
				return fmt.Errorf("fake device unavailable")
			}
			return nil
		}},
		"web": {available: true},
	}
	p := preferences{
		Routes:     []string{"desktop", "web"},
		QuietHours: &quietHours{Start: "22:00", End: "07:00", Zone: "UTC"},
		MutedRooms: []string{"room-fixture"},
	}
	quiet := time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)
	if err := deliver(t.Context(), store, p, routes, pending, quiet, false); err != nil || calls != 0 {
		t.Fatalf("quiet deliveries = %d, err = %v", calls, err)
	}
	day := quiet.Add(12 * time.Hour)
	if err := deliver(t.Context(), store, p, routes, pending, day, false); err != nil || calls != 0 {
		t.Fatalf("muted deliveries = %d, err = %v", calls, err)
	}
	if err := deliver(t.Context(), store, p, routes, pending, quiet, true); err == nil || calls != 1 {
		t.Fatalf("failed route was not reported: calls = %d, err = %v", calls, err)
	}
	if web, err := webItems(store, pending); err != nil || len(web) != 1 {
		t.Fatalf("working route did not deliver: %v, %v", web, err)
	}
	if err := deliver(t.Context(), store, p, routes, pending, quiet, true); err != nil || calls != 2 {
		t.Fatalf("failed route not retried: calls = %d, err = %v", calls, err)
	}
}

func TestNtfyRouteUsesC3Contract(t *testing.T) {
	t.Setenv("BASHY_TEST_NTFY_CAPTURE", t.TempDir()+string(os.PathSeparator)+"phone.json")
	var calls []string
	phone := ntfyRoute("candidate", func(ctx context.Context, executable string, args ...string) *exec.Cmd {
		if executable != "candidate" || len(args) != 3 || args[0] != "ntfy" || args[2] != "--json" {
			t.Fatalf("unexpected C3 call: %s %v", executable, args)
		}
		calls = append(calls, args[1])
		return exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMemberNotifyNtfySubprocess$", "--", args[1])
	})
	if !phone.ready(t.Context()) {
		t.Fatal("configured C3 route was unavailable")
	}
	items := []Item{
		{Kind: "mention", Room: "room-fixture", Subject: "You were mentioned in a room"},
		{Kind: "approval", Ref: "approval-fixture", Subject: "Approval waiting"},
	}
	for _, item := range items {
		if err := phone.send(t.Context(), item); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(os.Getenv("BASHY_TEST_NTFY_CAPTURE"))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"subject\":\"You were mentioned in a room\",\"kind\":\"mention\",\"ref\":\"meet:room-fixture\"}\n" +
		"{\"subject\":\"Approval waiting\",\"kind\":\"approval\",\"ref\":\"approval:approval-fixture\",\"approve_id\":\"approval-fixture\"}\n"
	if string(data) != want || !slices.Equal(calls, []string{"status", "send", "send"}) {
		t.Fatalf("C3 calls %v, device payload %s", calls, data)
	}
}

func TestMemberNotifyNtfySubprocess(t *testing.T) {
	capture := os.Getenv("BASHY_TEST_NTFY_CAPTURE")
	if capture == "" {
		return
	}
	switch os.Args[len(os.Args)-1] {
	case "status":
		fmt.Println(`{"configured":true}`)
	case "send":
		file, err := os.OpenFile(capture, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.ReadFrom(os.Stdin); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		fmt.Println(`{"schema_version":"bashy-ntfy-send-v1","ok":true,"state":"sent"}`)
	default:
		t.Fatal("unexpected C3 command")
	}
	os.Exit(0)
}

func TestWebStatusRendersLatestRouteSnapshot(t *testing.T) {
	current := status{Pending: []Item{{Kind: "mention", Ref: "room-fixture", Subject: "You were mentioned in a room"}}}
	handler := statusHandler("browser.invalid", "/fixture", func() (status, error) { return current, nil })
	request := func(method, host, path string) *httptest.ResponseRecorder {
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, httptest.NewRequest(method, "http://"+host+path, nil))
		return result
	}
	if got := request("GET", "other.invalid", "/fixture"); got.Code != http.StatusNotFound {
		t.Fatalf("unexpected Host was accepted: %d", got.Code)
	}
	if got := request("GET", "browser.invalid", "/wrong"); got.Code != http.StatusNotFound {
		t.Fatalf("unexpected path was accepted: %d", got.Code)
	}
	if got := request("POST", "browser.invalid", "/fixture"); got.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unexpected method was accepted: %d", got.Code)
	}
	page := request("GET", "browser.invalid", "/fixture")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "You were mentioned in a room") ||
		page.Header().Get("Cache-Control") != "no-store" || !strings.Contains(page.Body.String(), `http-equiv="refresh"`) {
		t.Fatalf("live web notification did not render: %d, %s", page.Code, page.Body)
	}
	current.Pending = nil
	page = request("GET", "browser.invalid", "/fixture")
	if !strings.Contains(page.Body.String(), "Nothing pending") {
		t.Fatal("web kept an alert whose item stopped pending")
	}
}

func TestQuietTimeFallbackAndUrgentBypass(t *testing.T) {
	for _, k := range []string{"BASHY_AGENT", "BASHY_AGENT_ID", "WEAVE_AGENT", "BASHY_INSTANCE", "BASHY_PRINCIPAL", ask.PersonProofEnv} {
		t.Setenv(k, "")
	}
	prevDetect := principal.DetectAgentTool
	principal.DetectAgentTool = func() (string, bool) { return "", false }
	t.Cleanup(func() { principal.DetectAgentTool = prevDetect })

	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_PREFS_DIR", t.TempDir())
	t.Setenv("TZ", "UTC")

	store, err := state.OpenAt(t.TempDir(), "notify", member)
	if err != nil {
		t.Fatal(err)
	}
	var sent []string
	routes := map[string]route{
		"desktop": {available: true, send: func(_ context.Context, item Item) error {
			sent = append(sent, item.Ref)
			return nil
		}},
		"web": {available: true},
	}
	pending := []Item{
		{Kind: "room", Ref: "normal-room", Room: "normal-room", State: "unread", Subject: "New room activity"},
		{Kind: "approval", Ref: "urgent-approval", State: "pending", Subject: "Approval waiting", Urgent: true},
	}
	p := preferences{Routes: []string{"desktop", "web"}} // no own QuietHours

	// 1. Without a quiet_time record (assumed default only), 23:30 NEVER silences anything.
	night := time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC)
	if err := deliver(t.Context(), store, p, routes, pending, night, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []string{"normal-room", "urgent-approval"}) {
		t.Fatalf("assumed quiet time must not silence 23:30: deliveries = %v, want both", sent)
	}

	// 2. When the person sets quiet_time (e.g. 13:00-14:00), urgent alerts come at once,
	//    while normal alerts wait and are delivered (not lost) when quiet time ends.
	sent = nil
	if err := os.WriteFile(filepath.Join(store.Dir(), "data", deliveriesFile), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	owner, err := userprefs.HostPerson()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := userprefs.Set(userprefs.SetOptions{Name: userprefs.KeyQuietTime, Value: "13:00-14:00", CallerHuman: owner}); err != nil {
		t.Fatal(err)
	}
	duringQuiet := time.Date(2026, 11, 30, 13, 30, 0, 0, time.UTC)
	if err := deliver(t.Context(), store, p, routes, pending, duringQuiet, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []string{"urgent-approval"}) {
		t.Fatalf("during person-set quiet_time = %v, want only urgent-approval", sent)
	}
	// After quiet time ends, normal-room is still pending and delivered.
	sent = nil
	afterQuiet := time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC)
	if err := deliver(t.Context(), store, p, routes, pending, afterQuiet, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []string{"normal-room"}) {
		t.Fatalf("after quiet_time ends = %v, want normal-room delivered", sent)
	}
	if web, err := webItems(store, pending); err != nil || len(web) != 2 {
		t.Fatalf("web items after quiet_time ends = %+v, err=%v (want 2 kept)", web, err)
	}
}
