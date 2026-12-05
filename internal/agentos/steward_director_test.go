package agentos

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/meet"
)

func TestStewardScheduleRunsDirectorPassAndReportsRefusal(t *testing.T) {
	old := runDirectorInboxPass
	t.Cleanup(func() { runDirectorInboxPass = old })
	var gotReader string
	runDirectorInboxPass = func(_ context.Context, reader string) (string, error) {
		gotReader = reader
		return "director ignored chat-circle from outsider@contact: director: [sender-not-circle-member] outsider is not a member; run `bashy contacts sync`\n", nil
	}
	var out bytes.Buffer
	pollDirectorInbox(t.Context(), &out, "seat-holder")
	if gotReader != "seat-holder" {
		t.Fatalf("director reader = %q", gotReader)
	}
	for _, want := range []string{"ignored chat-circle", "sender-not-circle-member", "bashy contacts sync"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("director report %q lacks %q", out.String(), want)
		}
	}
}

func TestDirectorIsSameNamedCLIAndMCPSchema(t *testing.T) {
	entry, ok := atlas.Lookup("director")
	if !ok {
		t.Fatal("director has no atlas entry for MCP projection")
	}
	old := mcpVerbExec
	t.Cleanup(func() { mcpVerbExec = old })
	var got []string
	mcpVerbExec = func(_ context.Context, argv []string, _, _ string) (string, string, int) {
		got = append([]string(nil), argv...)
		return "", "", 0
	}
	tool := mcpVerbCommand("director", entry)
	for _, flag := range []string{"--harness", "--model", "--json"} {
		if !strings.Contains(tool.Usage, flag) {
			t.Errorf("director MCP schema %q lacks CLI argument %s", tool.Usage, flag)
		}
	}
	if _, _, code := tool.Run(t.Context(), []string{"--harness", "codex", "--model", "director-small", "--json"}, "", ""); code != 0 {
		t.Fatalf("director MCP code = %d", code)
	}
	want := []string{bashySelfPath(), "director", "--harness", "codex", "--model", "director-small", "--json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("director MCP argv = %#v, want %#v", got, want)
	}
}

func TestDirectorHelpCarriesDefaultDelegationFix(t *testing.T) {
	cmd := meet.NewDirectorCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"information requests", "Any risk tag",
		"bashy approve delegate --to NAME --kind approval --kind info --kind decision",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("director help lacks %q:\n%s", want, out.String())
		}
	}
}

func TestStewardLivenessContinuesDuringLongDirectorTurnAndOnlyOnePassRuns(t *testing.T) {
	hermeticStewardEnv(t)
	oldRun := runDirectorInboxPass
	oldHeartbeat := heartbeatHostStewardSeat
	oldHeartbeatPoll, oldLivePoll, oldMessagePoll := stewardHeartbeatPoll, stewardLivenessPoll, stewardMessagePoll
	t.Cleanup(func() {
		runDirectorInboxPass = oldRun
		heartbeatHostStewardSeat = oldHeartbeat
		stewardHeartbeatPoll, stewardLivenessPoll, stewardMessagePoll = oldHeartbeatPoll, oldLivePoll, oldMessagePoll
	})
	stewardHeartbeatPoll = 5 * time.Millisecond
	stewardLivenessPoll = 5 * time.Millisecond
	stewardMessagePoll = time.Millisecond

	var mu sync.Mutex
	starts, heartbeats := 0, 0
	runDirectorInboxPass = func(ctx context.Context, _ string) (string, error) {
		mu.Lock()
		starts++
		mu.Unlock()
		<-ctx.Done() // a scaled stand-in for a several-minute harness turn
		return "", ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	heartbeatHostStewardSeat = func(uint64) error {
		mu.Lock()
		heartbeats++
		n := heartbeats
		mu.Unlock()
		if n == 4 {
			cancel()
		}
		return nil
	}
	bgCtx, stopBG := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	sess := &stewardSession{Agent: "seat-holder", Topic: "role:steward", SeatHeld: true, Epoch: 7}
	reason, _ := stewardWatch(ctx, bgCtx, &wg, io.Discard, &fakeStewardChatSession{live: true}, sess, stewardStartOptions{})
	stopBG()
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if reason != "stop requested" || heartbeats < 4 {
		t.Fatalf("long director turn stopped liveness: reason=%q heartbeats=%d", reason, heartbeats)
	}
	if starts != 1 {
		t.Fatalf("director passes started during one long turn = %d, want 1", starts)
	}
}

func TestDirectorScheduleReportsAdapterFailure(t *testing.T) {
	old := runDirectorInboxPass
	t.Cleanup(func() { runDirectorInboxPass = old })
	runDirectorInboxPass = func(context.Context, string) (string, error) {
		return "director: [config-invalid] broken; run `bashy director --harness NAME --model MODEL`\n", errors.New("exit status 1")
	}
	var out bytes.Buffer
	pollDirectorInbox(t.Context(), &out, "seat-holder")
	if !strings.Contains(out.String(), "director inbox pass failed: exit status 1") {
		t.Fatalf("adapter failure report = %q", out.String())
	}
}
