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
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/steward"
)

func TestStewardDirectorPassRunsAsLiveSeatHolderNotLauncher(t *testing.T) {
	hermeticStewardEnv(t)
	const (
		stewardAgent = "genie-steward"
		otherAgent   = "launcher-agent"
		instance     = "bbf72805-4820-4737-a50e-0298c228fd0d"
	)
	if err := saveStewardSession(&stewardSession{Agent: stewardAgent, SeatHeld: true, Epoch: 17}); err != nil {
		t.Fatal(err)
	}

	oldSeat, oldRun := loadDirectorStewardSeat, runDirectorPassCommand
	t.Cleanup(func() { loadDirectorStewardSeat, runDirectorPassCommand = oldSeat, oldRun })
	loadDirectorStewardSeat = func() (steward.View, error) {
		return steward.View{
			Authority: steward.Authority{
				Holder: principal.Ref{URN: principal.InstanceURN(instance), Kind: principal.KindAgent, Name: instance, Episode: instance},
				Epoch:  17,
			},
			Liveness: steward.LivenessLive,
		}, nil
	}

	var gotEnv []string
	runDirectorPassCommand = func(_ context.Context, env []string, reader string) (string, error) {
		gotEnv = append([]string(nil), env...)
		if reader != stewardAgent {
			t.Fatalf("reader = %q, want %q", reader, stewardAgent)
		}
		return "director accepted pass by " + envValue(env, "BASHY_AGENT"), nil
	}

	// A person's shell has no agent identity. The pass still carries the live
	// seat holder, including its instance.
	personEnv, err := stewardDirectorPassEnv([]string{"PATH=/bin"}, &stewardSession{Agent: stewardAgent, SeatHeld: true, Epoch: 17}, stewardAgent)
	if err != nil {
		t.Fatal(err)
	}
	if envValue(personEnv, "BASHY_AGENT") != stewardAgent || envValue(personEnv, "BASHY_INSTANCE") != instance {
		t.Fatalf("person-launched pass env = %#v", personEnv)
	}

	// An agent's shell can carry another identity in any case. None of it may
	// survive into the director's record.
	launcherEnv := []string{
		"PATH=/bin",
		"bashy_agent=" + otherAgent,
		"BaShY_PrInCiPaL=dhnt:agent/" + otherAgent,
		"BASHY_INSTANCE=11111111-1111-4111-8111-111111111111",
		"BASHY_AGENT_ID=" + otherAgent,
		"WEAVE_AGENT=" + otherAgent,
		"CODEX_THREAD_ID=other-session",
		"AI_AGENT=" + otherAgent,
	}
	env, err := stewardDirectorPassEnv(launcherEnv, &stewardSession{Agent: stewardAgent, SeatHeld: true, Epoch: 17}, stewardAgent)
	if err != nil {
		t.Fatal(err)
	}
	if got := envValue(env, "BASHY_AGENT"); got != stewardAgent {
		t.Fatalf("BASHY_AGENT = %q, want seat steward %q", got, stewardAgent)
	}
	if got := envValue(env, "BASHY_INSTANCE"); got != instance {
		t.Fatalf("BASHY_INSTANCE = %q, want seat instance %q", got, instance)
	}
	for _, name := range []string{"BASHY_PRINCIPAL", "BASHY_AGENT_ID", "WEAVE_AGENT", "CODEX_THREAD_ID", "AI_AGENT"} {
		if got := envValue(env, name); got != "" {
			t.Errorf("inherited %s survived as %q", name, got)
		}
	}
	for _, entry := range env {
		if strings.Contains(entry, otherAgent) {
			t.Errorf("launcher identity survived in director environment: %q", entry)
		}
	}
	if envValue(env, "PATH") != "/bin" {
		t.Fatalf("non-identity environment was not preserved: %#v", env)
	}

	// invokeDirectorInboxPass must use that checked environment, not os.Environ.
	report, err := invokeDirectorInboxPass(t.Context(), stewardAgent)
	if err != nil {
		t.Fatal(err)
	}
	if report != "director accepted pass by "+stewardAgent || envValue(gotEnv, "BASHY_AGENT") != stewardAgent || envValue(gotEnv, "BASHY_INSTANCE") != instance {
		t.Fatalf("director pass report=%q env=%#v", report, gotEnv)
	}
}

func TestStewardDirectorPassRefusesSessionThatDoesNotHoldSeat(t *testing.T) {
	hermeticStewardEnv(t)
	const sessionAgent = "recorded-steward"
	if err := saveStewardSession(&stewardSession{Agent: sessionAgent, SeatHeld: true, Epoch: 23}); err != nil {
		t.Fatal(err)
	}

	oldSeat, oldRun := loadDirectorStewardSeat, runDirectorPassCommand
	t.Cleanup(func() { loadDirectorStewardSeat, runDirectorPassCommand = oldSeat, oldRun })
	loadDirectorStewardSeat = func() (steward.View, error) {
		return steward.View{
			Authority: steward.Authority{Holder: principal.Ref{Kind: principal.KindAgent, Name: "actual-holder"}, Epoch: 23},
			Liveness:  steward.LivenessLive,
		}, nil
	}
	run := false
	runDirectorPassCommand = func(context.Context, []string, string) (string, error) {
		run = true
		return "", nil
	}

	_, err := invokeDirectorInboxPass(t.Context(), sessionAgent)
	if err == nil {
		t.Fatal("director pass ran for a session identity that does not hold the seat")
	}
	for _, want := range []string{sessionAgent, "actual-holder", "epoch 23", "bashy steward stop", "bashy steward start --agent recorded-steward"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q lacks %q", err, want)
		}
	}
	if run {
		t.Fatal("director subprocess ran after the seat-holder refusal")
	}
}

func envValue(env []string, want string) string {
	for i := len(env) - 1; i >= 0; i-- {
		name, value, ok := strings.Cut(env[i], "=")
		if ok && strings.EqualFold(name, want) {
			return value
		}
	}
	return ""
}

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
