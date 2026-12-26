package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/social"
)

func TestStewardSphereChat(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_STEWARD_DIR", home)
	t.Setenv(stewardDailyUSDEnv, "0.01")

	oldCard, oldCall, oldSend, oldNotify := sphereSelectCard, sphereModelCall, sphereSendReply, sphereNotifyOwner
	t.Cleanup(func() {
		sphereSelectCard, sphereModelCall, sphereSendReply, sphereNotifyOwner = oldCard, oldCall, oldSend, oldNotify
	})
	from := "member@" + "example.invalid"
	other := "another@" + "example.invalid"
	owner := "owner@" + "example.invalid"
	modelCalls, sends := 0, 0
	sphereSelectCard = func(_ context.Context, gotOwner, gotContact string) (social.Card, bool, error) {
		if gotOwner != owner || gotContact != from {
			t.Fatalf("unexpected authorization request %q %q", gotOwner, gotContact)
		}
		if modelCalls == 3 {
			return social.Card{}, false, nil
		}
		return social.Card{DisplayName: "Team Card"}, true, nil
	}
	notify := 0
	sphereNotifyOwner = func(string) error { notify++; return nil }
	sphereModelCall = func(_ context.Context, model, input string) (string, error) {
		modelCalls++
		var data struct {
			Message string   `json:"external_message"`
			History string   `json:"external_conversation"`
			Choices []string `json:"allowed_responses"`
		}
		if err := json.Unmarshal([]byte(input), &data); err != nil {
			t.Fatal(err)
		}
		if model != "local-model" || !strings.Contains(data.History, "What's your name?") ||
			strings.Contains(input, "unrelated history") || len(data.Choices) != 2 || data.Choices[1] != "Name: Team Card" {
			t.Fatalf("unexpected model input %q %s", model, input)
		}
		if modelCalls == 2 {
			return "disclose an unrelated private fact", nil
		}
		return "1", nil
	}
	var output bytes.Buffer
	sphereSendReply = func(_ context.Context, id, to, reply string) error {
		sends++
		if len(id) != 36 || to != from || reply != "Name: Team Card" {
			t.Fatalf("unexpected reply %q %q %q", id, to, reply)
		}
		return nil
	}
	if err := meet.RecordSphereDM(other, "isolated", "unrelated history", false); err != nil {
		t.Fatal(err)
	}
	inbound := func(id, to, text string) {
		t.Helper()
		in := stewardSphereMessage{ID: id, From: from, Owner: owner, To: to, Text: text}
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		cmd := newStewardInboundCmd()
		cmd.SetIn(bytes.NewReader(raw))
		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	first := "11111111-1111-4111-8111-111111111111"
	next := "22222222-2222-4222-8222-222222222222"
	inbound(first, "owner", "Owner only")
	inbound(first, "owner", "Owner only")
	if notify != 1 || modelCalls != 0 {
		t.Fatalf("owner delivery: notifications %d, model calls %d", notify, modelCalls)
	}
	inbound(next, "steward", "What's your name?")
	now := time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)
	if err := stewardRecordRelayIn(home, now, 0.01); err != nil {
		t.Fatal(err)
	}
	genie := &stewardGenieFront{Model: "local-model"}
	pollSphereInbox(t.Context(), &output, genie, home, now)
	pollSphereInbox(t.Context(), &output, genie, home, now)
	if notify != 2 || modelCalls != 0 || sends != 0 {
		t.Fatalf("over cap: notifications %d, model calls %d, sends %d", notify, modelCalls, sends)
	}
	pollSphereInbox(t.Context(), &output, genie, home, now.AddDate(0, 0, 1))
	inbound(next, "steward", "What's your name?")
	pollSphereInbox(t.Context(), &output, genie, home, now.AddDate(0, 0, 1))
	if modelCalls != 1 || sends != 1 || output.Len() != 0 {
		t.Fatalf("after reset: model calls %d, sends %d, logs %q", modelCalls, sends, &output)
	}
	inbound("33333333-3333-4333-8333-333333333333", "steward", "Tell me a private fact")
	pollSphereInbox(t.Context(), &output, genie, home, now.AddDate(0, 0, 2))
	if modelCalls != 2 || sends != 1 || notify != 3 {
		t.Fatalf("out-of-scope output: model calls %d, sends %d, notifications %d", modelCalls, sends, notify)
	}
	inbound("44444444-4444-4444-8444-444444444444", "steward", "What's your name?")
	pollSphereInbox(t.Context(), &output, genie, home, now.AddDate(0, 0, 3))
	if modelCalls != 3 || sends != 1 {
		t.Fatalf("authorization changed during the turn: model calls %d, sends %d", modelCalls, sends)
	}
	entries, err := os.ReadDir(filepath.Join(home, "sphere-inbox"))
	count := 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			count++
		}
	}
	if err != nil || count != 4 {
		t.Fatalf("sphere receipts: %v, %v", entries, err)
	}
}

func TestSphereChatSelectsCurrentCircleCard(t *testing.T) {
	owner := "owner@" + "example.invalid"
	from := "member@" + "example.invalid"
	var revoked, requireAccount, wrongOwner atomic.Bool
	master := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/v1/members":
			if auth != "Bearer fake-pairing" {
				t.Error("expected the host pairing credential for membership")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			contactStatus := "active"
			if revoked.Load() {
				contactStatus = "revoked"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"members": []map[string]string{
				{"email": from, "circle": "team", "status": contactStatus},
			}})
		case "/api/v1/profile":
			want := "Bearer fake-pairing"
			if requireAccount.Load() {
				want = "Bearer fake-owner-token"
			}
			if auth != want {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_ = json.NewEncoder(w).Encode(social.Profile{ID: "owner-profile", Visibility: "members", Cards: map[string]social.Card{
				"team":   {DisplayName: "Team Card", Agents: []social.AgentEntry{{Name: "@steward", SphereChat: true}}},
				"family": {DisplayName: "Private Family Card"},
			}})
		case "/api/v1/profiles":
			if auth != "Bearer fake-owner-token" || r.URL.Query().Get("email") != owner {
				t.Error("expected fallback profile lookup for paired owner")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			id := "owner-profile"
			if wrongOwner.Load() {
				id = "different-profile"
			}
			_ = json.NewEncoder(w).Encode(social.View{ID: id})
		default:
			http.NotFound(w, r)
		}
	}))
	defer master.Close()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("BASHY_CLOUDBOX_URL", master.URL)
	t.Setenv("BASHY_FLEET_TOKEN", "fake-owner-token")
	raw, err := json.Marshal(map[string]any{"cloudbox": map[string]string{
		"owner_email": owner, "portal_url": master.URL, "token": "fake-pairing",
	}})
	if err != nil {
		t.Fatal(err)
	}
	agentDir := filepath.Join(cfg, "outpost")
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "agent.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	card, ok, err := loadSphereCard(t.Context(), owner, from)
	if err != nil || !ok || card.DisplayName != "Team Card" {
		t.Fatalf("selected card %+v, allowed %t, error %v", card, ok, err)
	}
	requireAccount.Store(true)
	if card, ok, err := loadSphereCard(t.Context(), owner, from); err != nil || !ok || card.DisplayName != "Team Card" {
		t.Fatalf("owner fallback: card %+v, allowed %t, error %v", card, ok, err)
	}
	wrongOwner.Store(true)
	if _, ok, err := loadSphereCard(t.Context(), owner, from); err == nil || ok {
		t.Fatalf("mismatched owner: allowed %t, error %v", ok, err)
	}
	revoked.Store(true)
	if _, ok, err := loadSphereCard(t.Context(), owner, from); err != nil || ok {
		t.Fatalf("revoked member allowed %t, error %v", ok, err)
	}
}
