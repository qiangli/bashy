package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
)

// The adapter belongs in a _test.go file. Supply only fake identity, clock
// and delivery at the host boundary. Exercise the real decision reader,
// verifier, seat store and room writer. No product flag supplies an origin.
type stewardAnswerCase struct {
	Channel, Origin, Outcome string
	Concurrent               bool
}

var deliverStewardTestAnswer func(*testing.T, ask.Request, stewardAnswerCase) error

func checkStewardAnswer(t *testing.T, c stewardAnswerCase, want bool) {
	t.Helper()
	isolatedStewardFleet(t)
	dir := hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	const member = "test-candidate"
	spawned := stubStewardLaunch(t, member)
	store, err := openHostStewardStore()
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rooms := filepath.Join(dir, "rooms.json")
	original, _ := os.ReadFile(rooms)
	cmd := newStewardStartCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--agent", member, "--ask"})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}
	rs, err := ask.PendingNeeds()
	if err != nil || len(rs) != 1 || *spawned != 0 {
		t.Fatalf("expected one unanswered question and no launch, got %d, %v, %d", len(rs), err, *spawned)
	}
	if deliverStewardTestAnswer == nil {
		t.Fatal("connect the authenticated answer test fixture to the host")
	}
	answerErr := deliverStewardTestAnswer(t, rs[0], c)
	after, err := store.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(rooms)
	if !want {
		if *spawned != 0 || after.Authority.Epoch != before.Authority.Epoch || !after.Authority.Vacant || !bytes.Equal(original, data) {
			t.Fatal("refused answer changed state")
		}
		if c.Outcome == "stale epoch" && (answerErr == nil || !strings.Contains(strings.ToLower(answerErr.Error()), "epoch")) {
			t.Errorf("expected a changed epoch explanation, got %v", answerErr)
		}
		return
	}
	if answerErr != nil || *spawned != 1 || after.Authority.Vacant || after.Authority.Epoch != before.Authority.Epoch+1 {
		t.Fatalf("want exactly one launch and acquisition, got %d, %+v, %v", *spawned, after.Authority, answerErr)
	}
	var config struct {
		Rooms []struct{ Name, Agent string }
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	matched := false
	for _, room := range config.Rooms {
		if room.Name == "steward" && room.Agent == member {
			matched = true
		}
	}
	if !matched {
		t.Error("service configuration disagrees with the approved member")
	}
	rep, err := store.Replay()
	if err != nil {
		t.Fatal(err)
	}
	grants := 0
	for _, e := range rep.Entries {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte(`"grant_id"`)) {
			continue
		}
		grants++
		for _, field := range []string{rs[0].ID, c.Origin, "claim", member} {
			if !bytes.Contains(b, []byte(field)) {
				t.Errorf("grant entry itself lacks %q", field)
			}
		}
	}
	if grants != 1 {
		t.Errorf("want one audited grant, got %d", grants)
	}
}

func TestStewardAskOwnerDecision(t *testing.T) {
	for _, channel := range []string{"agent", "assistant", "delegate", "mail", "free text", "rule", "caller assertion", "agent chat event", "unpaired phone", "phone without answer rights", "signed-out browser", "other person", "missing origin", "origin withdrawn before spend"} {
		t.Run(channel, func(t *testing.T) { checkStewardAnswer(t, stewardAnswerCase{Channel: channel, Outcome: "yes"}, false) })
	}
	for _, channel := range []string{"owner sign-in", "owner signed-in chat control", "paired phone with answer rights"} {
		t.Run(channel, func(t *testing.T) {
			checkStewardAnswer(t, stewardAnswerCase{Channel: channel, Origin: "audit-device-42", Outcome: "yes"}, true)
		})
	}
}
func TestStewardAskNoChange(t *testing.T) {
	for _, outcome := range []string{"no", "timeout", "expired", "other option", "no stored answer", "stale epoch", "changed binding", "wrong member", "different action", "claim on held seat", "decision withdrawn before spend"} {
		t.Run(outcome, func(t *testing.T) {
			checkStewardAnswer(t, stewardAnswerCase{Channel: "owner sign-in", Origin: "audit-session-17", Outcome: outcome}, false)
		})
	}
}
func TestStewardAskStartOnce(t *testing.T) {
	for _, mode := range []string{"repeated delivery", "concurrent delivery"} {
		t.Run(mode, func(t *testing.T) {
			checkStewardAnswer(t, stewardAnswerCase{Channel: "paired phone with answer rights", Origin: "audit-phone-23", Outcome: "yes", Concurrent: mode == "concurrent delivery"}, true)
		})
	}
}
