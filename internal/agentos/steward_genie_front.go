// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/meet"
)

// steward.front: which triage front sits in front of the backing steward agent.
//
//   mediator (default) — the existing cheap-agent digest in steward_mediator.go.
//   genie              — genie on a LOCAL model answers read-only host questions
//                        itself and routes the rest to the backing agent via the
//                        existing relay (the turn-boundary Say notice).
//
// rooms.json cannot carry this: meet decodes it with DisallowUnknownFields and
// has no free-form fields, so the front is read from the --front flag first,
// then BASHY_STEWARD_FRONT, defaulting to mediator. The rooms.json schema is
// deliberately untouched.

const (
	stewardFrontMediator = "mediator"
	stewardFrontGenie    = "genie"

	stewardFrontEnv          = "BASHY_STEWARD_FRONT"
	stewardDailyUSDEnv       = "BASHY_STEWARD_DAILY_USD"
	stewardBudgetReachedText = "budget reached"
)

// stewardRelayCostUSD is the per-relayed-turn charge against the daily cap.
// chat.Result exposes only token Usage, not a USD cost, and the delegate
// budget accounting (pkg/llmbudget) gates per-model admission, not a per-day
// USD total for relayed steward turns — so the cap counts each relayed turn
// at this FIXED ESTIMATE (not a measured cost), kept in a per-day counter
// file under the steward's dir (see stewardDailyLedger). The --front help
// says the same, so an operator setting BASHY_STEWARD_DAILY_USD knows the
// unit: relays/day ≈ cap / 0.01.
var stewardRelayCostUSD = 0.01

// resolveStewardFront resolves the effective front: flag beats env beats default.
func resolveStewardFront(flag string) (string, error) {
	for _, v := range []string{flag, os.Getenv(stewardFrontEnv)} {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		switch v {
		case stewardFrontMediator, stewardFrontGenie:
			return v, nil
		default:
			return "", fmt.Errorf("steward: unknown front %q (want %s or %s; set via --front or %s)",
				v, stewardFrontMediator, stewardFrontGenie, stewardFrontEnv)
		}
	}
	return stewardFrontMediator, nil
}

// stewardDailyCapUSD reads BASHY_STEWARD_DAILY_USD; 0 (or unset/invalid) = no cap.
// The cap is denominated in USD but charged at the fixed per-relay estimate
// stewardRelayCostUSD (chat results carry no real USD cost to reuse).
func stewardDailyCapUSD() float64 {
	v := strings.TrimSpace(os.Getenv(stewardDailyUSDEnv))
	if v == "" {
		return 0
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		return 0
	}
	return f
}

// ─── per-day budget ledger ────────────────────────────────────────────────────

type stewardDailyLedger struct {
	Date     string  `json:"date"`
	SpentUSD float64 `json:"spent_usd"`
	Relayed  int     `json:"relayed"`
}

func stewardBudgetLedgerPathIn(dir string) string { return filepath.Join(dir, "daily-budget.json") }
func stewardBudgetQueuePathIn(dir string) string  { return filepath.Join(dir, "budget-queue.jsonl") }

func stewardDay(now time.Time) string { return now.UTC().Format("2006-01-02") }

func stewardLoadLedgerIn(dir string, now time.Time) stewardDailyLedger {
	b, err := os.ReadFile(stewardBudgetLedgerPathIn(dir))
	if err != nil {
		return stewardDailyLedger{Date: stewardDay(now)}
	}
	var l stewardDailyLedger
	if json.Unmarshal(b, &l) != nil || l.Date != stewardDay(now) {
		return stewardDailyLedger{Date: stewardDay(now)}
	}
	return l
}

func stewardSaveLedgerIn(dir string, l stewardDailyLedger) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(stewardBudgetLedgerPathIn(dir), append(b, '\n'), 0o600)
}

func stewardDailySpendIn(dir string, now time.Time) float64 {
	return stewardLoadLedgerIn(dir, now).SpentUSD
}

// stewardBudgetReachedIn reports whether today's relay spend has hit the cap.
func stewardBudgetReachedIn(dir string, now time.Time) bool {
	cap := stewardDailyCapUSD()
	if cap <= 0 {
		return false
	}
	return stewardDailySpendIn(dir, now) >= cap
}

func stewardRecordRelayIn(dir string, now time.Time, cost float64) error {
	l := stewardLoadLedgerIn(dir, now)
	l.SpentUSD += cost
	l.Relayed++
	return stewardSaveLedgerIn(dir, l)
}

// stewardQueueBudgetMessages appends the messages to the next-day queue file.
func stewardQueueBudgetMessagesIn(dir string, now time.Time, seat, board []bus.Pending) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(stewardBudgetQueuePathIn(dir), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	write := func(kind string, items []bus.Pending) error {
		for _, it := range items {
			rec := map[string]any{"queued_at": now.UTC().Format(time.RFC3339), "channel": kind,
				"from": it.Principal, "topic": it.Topic, "to": it.To, "ts": it.TS, "seq": it.Seq, "body": it.Body}
			b, err := json.Marshal(rec)
			if err != nil {
				return err
			}
			if _, err := f.Write(append(b, '\n')); err != nil {
				return err
			}
		}
		return nil
	}
	if err := write("SEAT", seat); err != nil {
		return err
	}
	return write("BOARD", board)
}

// wrappers resolving the real steward dir
func stewardLedgerDir() (string, error) { return stewardStateDir() }

func stewardBudgetReached(now time.Time) bool {
	dir, err := stewardLedgerDir()
	if err != nil {
		return false
	}
	return stewardBudgetReachedIn(dir, now)
}

func stewardRecordRelay(now time.Time) {
	if dir, err := stewardLedgerDir(); err == nil {
		_ = stewardRecordRelayIn(dir, now, stewardRelayCostUSD)
	}
}

func stewardQueueBudgetMessages(now time.Time, seat, board []bus.Pending) error {
	dir, err := stewardLedgerDir()
	if err != nil {
		return err
	}
	return stewardQueueBudgetMessagesIn(dir, now, seat, board)
}

// ─── genie front delivery ─────────────────────────────────────────────────────
//
// genie's answer (and the 'budget reached' notice) must reach the sender, not
// just the supervisor log: post to the steward meet room and, for seat/bus
// messages, reply to the sender principal on the bus. Both paths are
// package-level func vars so tests can fake them (no real meet/bus writes).

var stewardGeniePostToRoom = func(text string) error {
	_, err := meet.Post("steward", "steward", text)
	return err
}

var stewardGenieReplyOnBus = func(to, text string) error {
	_, err := bus.Send(bus.SendRequest{From: "steward", To: strings.TrimSpace(to), Body: text})
	return err
}

// deliverStewardGenieReply delivers text to where the messages came from: the
// steward meet room, plus a bus reply to each distinct sender principal on the
// seat/board batches. It returns an error if any required delivery fails.
func deliverStewardGenieReply(seat, board []bus.Pending, text string) error {
	var errs []string
	if err := stewardGeniePostToRoom(text); err != nil {
		errs = append(errs, fmt.Sprintf("meet room: %v", err))
	}
	seen := map[string]struct{}{}
	for _, items := range [][]bus.Pending{seat, board} {
		for _, it := range items {
			to := strings.TrimSpace(it.Principal)
			if to == "" || strings.EqualFold(to, "steward") {
				continue
			}
			if _, dup := seen[to]; dup {
				continue
			}
			seen[to] = struct{}{}
			if err := stewardGenieReplyOnBus(to, text); err != nil {
				errs = append(errs, fmt.Sprintf("bus reply to %s: %v", to, err))
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("steward genie delivery failed: %s", strings.Join(errs, "; "))
	}
	return nil
}

// deliverAndCommitStewardGenieResult delivers a handled genie result (direct
// answer or budget notice), queues budget-held messages, and only then marks
// the batch handled via watch.commit(). On any failure nothing is committed,
// so the caller can fall through to the normal relay.
func deliverAndCommitStewardGenieResult(watch *stewardMsgWatch, seat, board []bus.Pending, res stewardFrontResult, now time.Time) error {
	if err := deliverStewardGenieReply(seat, board, res.Answer); err != nil {
		return err
	}
	if res.BudgetReached {
		if err := stewardQueueBudgetMessages(now, seat, board); err != nil {
			return fmt.Errorf("budget queue: %w", err)
		}
	}
	watch.commit()
	return nil
}

// ─── genie front ──────────────────────────────────────────────────────────────

// stewardGenieInvoke is the genie call seam; tests fake it (no real model calls).
var stewardGenieInvoke = func(ctx context.Context, model, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, stewardMediatorTimeout)
	defer cancel()
	res, err := chat.Invoke(ctx, chat.Options{
		Agent:       "genie:" + model,
		ReadOnly:    true,
		Instruction: prompt,
	}, nil)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("genie exited %d", res.ExitCode)
	}
	return res.Output, nil
}

// stewardGenieLocalModel resolves the local model genie would run on.
var stewardGenieLocalModel = func() (string, string) {
	m := strings.TrimSpace(os.Getenv("GENIE_MODEL_ID"))
	if m == "" {
		return "", "no local model available: GENIE_MODEL_ID is not set"
	}
	if msg := genieLocalModelRefusal("steward genie front", m); msg != "" {
		return "", "no local model available: " + strings.TrimSpace(strings.Split(msg, "\n")[0])
	}
	return m, ""
}

type stewardGenieFront struct{ Model string }

// newStewardGenieFront returns nil plus why when no local model is available;
// the caller then falls back to the mediator path and logs why.
func newStewardGenieFront() (*stewardGenieFront, string) {
	m, why := stewardGenieLocalModel()
	if m == "" {
		return nil, why
	}
	return &stewardGenieFront{Model: m}, ""
}

// stewardFrontResult is genie's verdict on one batch of new messages.
type stewardFrontResult struct {
	Answer        string // genie's direct answer (read-only) or "budget reached"
	Relay         bool   // route to the backing agent via the existing relay
	BudgetReached bool
	Handled       bool   // answered or queued: do not relay
	Why           string // fallback reason when neither Answer nor Relay
}

func genieFrontPrompt(seat, board []bus.Pending) string {
	var b strings.Builder
	b.WriteString("You are genie, the front for a host steward, running on a local model. You are READ-ONLY.\n\n")
	b.WriteString("For the messages below decide exactly one outcome:\n")
	b.WriteString("  - If they ask a read-only host question you can answer from the message text alone, output one line: `ANSWER: <answer>`\n")
	b.WriteString("  - Otherwise output exactly: `RELAY`\n")
	b.WriteString("No other output.\n\n")
	n := 0
	write := func(kind string, items []bus.Pending) {
		for _, it := range items {
			n++
			from := it.Principal
			if from == "" {
				from = "unknown"
			}
			fmt.Fprintf(&b, "%d. [%s] from=%s where=%s at=%s\n%s\n\n", n, kind, from, strings.TrimSpace(it.Topic+" "+it.To), it.TS, strings.TrimSpace(it.Body))
		}
	}
	write("SEAT", seat)
	write("BOARD", board)
	return b.String()
}

// parseGenieFrontOutput parses ANSWER:/RELAY; anything else is unparseable.
func parseGenieFrontOutput(out string) stewardFrontResult {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.EqualFold(line, "RELAY") {
			return stewardFrontResult{Relay: true}
		}
		if len(line) >= 7 && strings.EqualFold(line[:7], "ANSWER:") {
			if ans := strings.TrimSpace(line[7:]); ans != "" {
				return stewardFrontResult{Answer: ans, Handled: true}
			}
		}
	}
	return stewardFrontResult{Why: "genie front returned neither ANSWER: nor RELAY — falling back"}
}

// triage runs genie once over the new messages and applies the daily cap to relays.
func (g *stewardGenieFront) triage(ctx context.Context, seat, board []bus.Pending, now time.Time) stewardFrontResult {
	out, err := stewardGenieInvoke(ctx, g.Model, genieFrontPrompt(seat, board))
	if err != nil {
		return stewardFrontResult{Why: fmt.Sprintf("genie front (%s) did not answer: %v", g.Model, err)}
	}
	res := parseGenieFrontOutput(out)
	if !res.Relay {
		return res
	}
	// Relayed turns are what the daily cap meters.
	if stewardBudgetReached(now) {
		return stewardFrontResult{
			Answer:        stewardBudgetReachedText + ": today's relay budget (" + stewardDailyUSDEnv + ") is spent — this message is queued for the next day instead of relayed",
			BudgetReached: true,
			Handled:       true,
		}
	}
	stewardRecordRelay(now)
	return res
}
