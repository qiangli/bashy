// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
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
