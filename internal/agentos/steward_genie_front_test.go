// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/bus"
)

func fakeGenie(t *testing.T, out string, err error) {
	t.Helper()
	orig := stewardGenieInvoke
	stewardGenieInvoke = func(context.Context, string, string) (string, error) { return out, err }
	t.Cleanup(func() { stewardGenieInvoke = orig })
}

func TestStewardFrontDefaultsToMediator(t *testing.T) {
	t.Setenv(stewardFrontEnv, "")
	got, err := resolveStewardFront("")
	if err != nil || got != stewardFrontMediator {
		t.Fatalf("default front = %q, %v; want mediator", got, err)
	}
}

func TestStewardFrontFromEnvAndFlag(t *testing.T) {
	t.Setenv(stewardFrontEnv, "genie")
	if got, _ := resolveStewardFront(""); got != stewardFrontGenie {
		t.Fatalf("env front = %q; want genie", got)
	}
	if got, _ := resolveStewardFront("mediator"); got != stewardFrontMediator {
		t.Fatalf("flag should beat env, got %q", got)
	}
	if _, err := resolveStewardFront("bogus"); err == nil {
		t.Fatal("unknown front should error")
	}
}

func TestStewardStartHasFrontFlag(t *testing.T) {
	cmd := newStewardStartCmd()
	if cmd.Flags().Lookup("front") == nil {
		t.Fatal("steward start is missing --front")
	}
}

func TestStewardGenieFrontAnswersReadOnly(t *testing.T) {
	hermeticStewardEnv(t)
	t.Setenv("GENIE_MODEL_ID", "local-test-model")
	fakeGenie(t, "ANSWER: the host is dragon, 3 conductors running", nil)
	g, why := newStewardGenieFront()
	if g == nil {
		t.Fatalf("genie front unavailable: %s", why)
	}
	res := g.triage(context.Background(), []bus.Pending{{Principal: "human", Body: "what host is this?"}}, nil, time.Now().UTC())
	if !res.Handled || res.Relay || !strings.Contains(res.Answer, "dragon") {
		t.Fatalf("read-only answer not handled: %+v", res)
	}
}

func TestStewardGenieFrontRelaysRest(t *testing.T) {
	hermeticStewardEnv(t)
	t.Setenv("GENIE_MODEL_ID", "local-test-model")
	t.Setenv(stewardDailyUSDEnv, "")
	fakeGenie(t, "RELAY", nil)
	g, _ := newStewardGenieFront()
	res := g.triage(context.Background(), []bus.Pending{{Principal: "conductor", Body: "please merge"}}, nil, time.Now().UTC())
	if !res.Relay || res.Handled {
		t.Fatalf("non-read-only should relay: %+v", res)
	}
	dir, _ := stewardLedgerDir()
	if got := stewardDailySpendIn(dir, time.Now().UTC()); got <= 0 {
		t.Fatalf("relay did not record spend, got %v", got)
	}
}

func TestStewardMediatorGenieBudgetReachedQueues(t *testing.T) {
	meetDir := hermeticStewardEnv(t)
	_ = meetDir
	t.Setenv("GENIE_MODEL_ID", "local-test-model")
	t.Setenv(stewardDailyUSDEnv, "0.05")
	fakeGenie(t, "RELAY", nil)
	dir, _ := stewardLedgerDir()
	now := time.Now().UTC()
	if err := stewardSaveLedgerIn(dir, stewardDailyLedger{Date: stewardDay(now), SpentUSD: 0.05, Relayed: 5}); err != nil {
		t.Fatal(err)
	}
	g, _ := newStewardGenieFront()
	res := g.triage(context.Background(), []bus.Pending{{Principal: "human", Body: "do the thing"}}, nil, now)
	if !res.BudgetReached || !res.Handled || !strings.Contains(res.Answer, "budget reached") {
		t.Fatalf("budget cap not enforced: %+v", res)
	}
	if err := stewardQueueBudgetMessagesIn(dir, now, []bus.Pending{{Principal: "human", Body: "do the thing"}}, nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "budget-queue.jsonl"))
	if err != nil || !strings.Contains(string(b), "do the thing") {
		t.Fatalf("queued message missing: %v %q", err, b)
	}
}

func TestStewardGenieFrontFallsBackWithoutLocalModel(t *testing.T) {
	hermeticStewardEnv(t)
	t.Setenv("GENIE_MODEL_ID", "")
	g, why := newStewardGenieFront()
	if g != nil || !strings.Contains(why, "GENIE_MODEL_ID") {
		t.Fatalf("no local model should fall back with why, got g=%v why=%q", g, why)
	}
}

func fakeGenieDelivery(t *testing.T, postErr, replyErr error) (room *[]string, replies *[][2]string) {
	t.Helper()
	room = &[]string{}
	replies = &[][2]string{}
	origPost, origReply := stewardGeniePostToRoom, stewardGenieReplyOnBus
	stewardGeniePostToRoom = func(text string) error { *room = append(*room, text); return postErr }
	stewardGenieReplyOnBus = func(to, text string) error {
		*replies = append(*replies, [2]string{to, text})
		return replyErr
	}
	t.Cleanup(func() { stewardGeniePostToRoom, stewardGenieReplyOnBus = origPost, origReply })
	return room, replies
}

func genieTestWatch(seat, board []bus.Pending) *stewardMsgWatch {
	w := &stewardMsgWatch{seenSeat: map[string]struct{}{}, seenBoard: map[string]struct{}{}}
	w.newSeat, w.newBoard = seat, board
	return w
}

func TestStewardGenieAnsweredMessageDeliversReplyAndCommits(t *testing.T) {
	hermeticStewardEnv(t)
	room, replies := fakeGenieDelivery(t, nil, nil)
	seat := []bus.Pending{{Principal: "human", Seq: 1, TS: "t1", Body: "what host is this?"}}
	w := genieTestWatch(seat, nil)
	res := stewardFrontResult{Answer: "the host is dragon", Handled: true}
	if err := deliverAndCommitStewardGenieResult(w, seat, nil, res, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if len(*room) != 1 || !strings.Contains((*room)[0], "dragon") {
		t.Fatalf("meet room delivery = %v", *room)
	}
	if len(*replies) != 1 || (*replies)[0][0] != "human" || !strings.Contains((*replies)[0][1], "dragon") {
		t.Fatalf("bus reply = %v", *replies)
	}
	if _, ok := w.seenSeat[pendingID(seat[0])]; !ok {
		t.Fatal("delivered batch was not committed")
	}
}

func TestStewardGenieBudgetNoticeDeliversAndQueues(t *testing.T) {
	hermeticStewardEnv(t)
	room, replies := fakeGenieDelivery(t, nil, nil)
	seat := []bus.Pending{{Principal: "human", Seq: 2, TS: "t2", Body: "do the thing"}}
	w := genieTestWatch(seat, nil)
	res := stewardFrontResult{Answer: stewardBudgetReachedText + ": queued", BudgetReached: true, Handled: true}
	now := time.Now().UTC()
	if err := deliverAndCommitStewardGenieResult(w, seat, nil, res, now); err != nil {
		t.Fatal(err)
	}
	if len(*room) != 1 || len(*replies) != 1 || !strings.Contains((*replies)[0][1], "budget reached") {
		t.Fatalf("budget notice not delivered: room=%v replies=%v", *room, *replies)
	}
	dir, _ := stewardLedgerDir()
	b, err := os.ReadFile(filepath.Join(dir, "budget-queue.jsonl"))
	if err != nil || !strings.Contains(string(b), "do the thing") {
		t.Fatalf("budget queue missing after delivery: %v %q", err, b)
	}
	if _, ok := w.seenSeat[pendingID(seat[0])]; !ok {
		t.Fatal("delivered budget batch was not committed")
	}
}

func TestStewardGenieFailedDeliveryNotCommitted(t *testing.T) {
	hermeticStewardEnv(t)
	fakeGenieDelivery(t, errors.New("meet down"), nil)
	seat := []bus.Pending{{Principal: "human", Seq: 3, TS: "t3", Body: "what host?"}}
	w := genieTestWatch(seat, nil)
	res := stewardFrontResult{Answer: "the host is dragon", Handled: true}
	if err := deliverAndCommitStewardGenieResult(w, seat, nil, res, time.Now().UTC()); err == nil {
		t.Fatal("delivery failure should return an error so the batch falls through to relay")
	}
	if _, ok := w.seenSeat[pendingID(seat[0])]; ok {
		t.Fatal("batch must not be committed when delivery fails — it would be swallowed instead of relayed")
	}
	// A bus-reply failure is likewise not committed.
	fakeGenieDelivery(t, nil, errors.New("bus down"))
	w2 := genieTestWatch(seat, nil)
	if err := deliverAndCommitStewardGenieResult(w2, seat, nil, res, time.Now().UTC()); err == nil {
		t.Fatal("bus reply failure should return an error")
	}
	if _, ok := w2.seenSeat[pendingID(seat[0])]; ok {
		t.Fatal("batch must not be committed when the bus reply fails")
	}
}

func TestStewardGenieFrontUnparseableFallsBack(t *testing.T) {
	hermeticStewardEnv(t)
	t.Setenv("GENIE_MODEL_ID", "local-test-model")
	fakeGenie(t, "some prose with no verdict", nil)
	g, _ := newStewardGenieFront()
	res := g.triage(context.Background(), []bus.Pending{{Body: "hi"}}, nil, time.Now().UTC())
	if res.Handled || res.Relay || res.Why == "" {
		t.Fatalf("unparseable should fall back: %+v", res)
	}
}
