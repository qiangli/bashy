// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/meet"
)

func TestStewardDigestFakeWeek(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(ask.DirEnv, t.TempDir())
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	need := fakeDigestNeed(now)
	var pending []ask.Request
	var posted []string
	check := func() {
		t.Helper()
		if err := checkStewardDigest(dir, "owner", now, func() ([]ask.Request, error) {
			return pending, nil
		}, func(_, text string) error {
			posted = append(posted, text)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check()
	now = now.Add(time.Hour)
	runs, err := os.Create(filepath.Join(dir, "duty-runs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	schedule := newStewardDutySchedule(stewardDuties, func() time.Time { return now }, func(_ context.Context, _ stewardDuty) int { return 0 })
	if err := schedule.check(t.Context(), json.NewEncoder(runs)); err != nil {
		t.Fatal(err)
	}
	if err := runs.Close(); err != nil {
		t.Fatal(err)
	}

	findings, err := os.Create(filepath.Join(dir, "duty-findings.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(findings).Encode(maintenanceEvent{
		Duty: "wakeup", At: now.Format(time.RFC3339Nano), Outcome: "connected",
		Finding: "a journal detail containing SECRET",
		Undo:    []string{"install-agent", "opencode", "--all", "--uninstall"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := findings.Close(); err != nil {
		t.Fatal(err)
	}
	pending = []ask.Request{need}
	check()
	if len(posted) != 0 {
		t.Fatal("a normal need posted before the week ended")
	}
	now = now.Add(stewardDigestWeek - time.Hour)
	check()
	check()
	if len(posted) != 1 {
		t.Fatalf("posts = %q, want one update", posted)
	}
	for _, want := range []string{"Checked for tools", "Checked that Bashy", "Connected opencode", "Connect codex", "Open Needs"} {
		if !strings.Contains(posted[0], want) {
			t.Errorf("digest is missing %q: %s", want, posted[0])
		}
	}
	for _, forbidden := range []string{"SECRET", "install-agent", "--uninstall"} {
		if strings.Contains(posted[0], forbidden) {
			t.Errorf("digest copied %q", forbidden)
		}
	}
	pending = nil
	now = now.Add(stewardDigestWeek)
	check()
	if len(posted) != 1 {
		t.Fatalf("an empty week posted another update: %q", posted)
	}
}

func TestStewardDigestUrgentRetryAndPrivacy(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(ask.DirEnv, t.TempDir())
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	urgent := fakeDigestNeed(now)
	urgent.Approval.Need.Urgency = "urgent"
	urgent.Approval.Need.Title = "SECRET: paste a credential"
	urgent.Approval.Need.Kind = ask.NeedInfo
	foreign := fakeDigestNeed(now)
	foreign.ID = "fedcba9876543210fedcba9876543210"
	foreign.Approval.Need.Human = "owner@another-circle.example"
	foreign.Approval.Need.Urgency = "urgent"
	closed := fakeDigestNeed(now)
	closed.Expires = now
	closed.Approval.Need.Urgency = "urgent"
	load := func() ([]ask.Request, error) { return []ask.Request{foreign, closed, urgent}, nil }

	failed := errors.New("chat is unavailable")
	firstKey := ""
	err := checkStewardDigest(dir, "owner", now, load, func(key, _ string) error {
		firstKey = key
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("failed delivery: %v", err)
	}
	attempts := 0
	send := func(key, text string) error {
		attempts++
		if key != firstKey || strings.Count(text, "\n- ") != 1 || !strings.Contains(text, "needs information") || strings.Contains(text, "SECRET") {
			t.Fatalf("urgent delivery %q: %s", key, text)
		}
		return nil
	}
	for range 2 {
		if err := checkStewardDigest(dir, "owner", now, load, send); err != nil {
			t.Fatal(err)
		}
	}
	if attempts != 1 {
		t.Fatalf("sent %d times, want one", attempts)
	}

	// An unchanged week stays quiet even if a routine duty ran.
	if err := os.WriteFile(filepath.Join(dir, "duty-runs.jsonl"), []byte(`{"name":"health","finished_at":"2026-12-08T12:00:00Z"}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkStewardDigest(dir, "owner", now.Add(stewardDigestWeek), func() ([]ask.Request, error) {
		return nil, nil
	}, send); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 {
		t.Fatal("an unchanged week posted")
	}
}

func TestStewardDigestPostsOnceToPrivateChat(t *testing.T) {
	t.Setenv("BASHY_MEET_DIR", t.TempDir())
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	t.Setenv("BASHY_AGENT_MEMORY_DIR", t.TempDir())
	t.Setenv("BASHY_MEET_ROOMS_FILE", filepath.Join(t.TempDir(), "rooms.json"))
	h := meet.Handler(t.Context())
	read := func(who string) string {
		t.Helper()
		t.Setenv("USER", who)
		r := httptest.NewRequest(http.MethodGet, "http://localhost/api/dms/steward", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("steward chat: status %d, body %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	read("neighbor")
	read("owner")
	const message = "Your weekly steward update"
	for range 2 {
		if err := postStewardDigest("owner", "week/fake", message); err != nil {
			t.Fatal(err)
		}
	}
	if body := read("owner"); strings.Count(body, message) != 1 {
		t.Fatalf("want one digest in the owner's chat: %s", body)
	}
	if body := read("neighbor"); strings.Contains(body, message) {
		t.Fatalf("digest reached the neighbor's chat: %s", body)
	}
}

func fakeDigestNeed(now time.Time) ask.Request {
	return ask.Request{
		ID: "0123456789abcdef0123456789abcdef", Kind: ask.KindApproval,
		Created: now, Expires: now.Add(ask.NeedTTL),
		Approval: &ask.Approval{Need: &ask.Need{
			Human: "owner", Kind: ask.NeedDecision, Key: "steward:wakeup:codex",
			Title: "Connect codex to Bashy with its current login shell?",
		}},
	}
}
