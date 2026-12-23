package agentos

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social/card"
)

func TestDirectoryAgentNames(t *testing.T) {
	hub := cloudboxfake.New(t)
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	agent := func(name, verb string) card.AgentEntry {
		return card.AgentEntry{Name: name, Skills: []card.Skill{{Sentence: "bashy " + verb}}, Terms: &card.Terms{Autonomous: "read", Approval: "write", Response: "today"}}
	}
	a, b := agent("Editor", "edit"), agent("Reader", "read")
	p := card.Profile{ID: "studio", Visibility: card.VisibilityPublic, Cards: map[string]card.Card{}}
	seed := func(entries ...card.AgentEntry) {
		p.Cards[card.PublicAudience] = card.Card{DisplayName: "Workshop", Agents: entries}
		p.Cards["private"] = card.Card{Agents: []card.AgentEntry{agent("Secret", "edit")}}
		hub.SeedProfile("studio@example.invalid", p)
	}
	publish := func() {
		hub.ReplaceDirectoryListingForTest(card.NewListing(hub.URL(), p, "studio", "Studio").Sign(key))
	}
	search := func(need string, jsonMode bool) string {
		t.Helper()
		cmd := newDirectoryCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		args := []string{"search", need, "--master", hub.URL()}
		if jsonMode {
			args = append(args, "--json")
		}
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	check := func(need string, want ...string) {
		t.Helper()
		raw := search(need, true)
		var rows []struct {
			card.SignedListing
			Agents []struct {
				Name, Source string
				card.Offer
			}
		}
		if err := json.Unmarshal([]byte(raw), &rows); err != nil || len(rows) != 1 || rows[0].Verify(hub.URL()) != nil || len(rows[0].Agents) != len(want) || strings.Contains(raw, "Secret") {
			t.Fatalf("search %s: %s (%v)", need, raw, err)
		}
		for i, name := range want {
			got := rows[0].Agents[i]
			if got.Name != name || got.Source != "unsigned public card" || len(got.Skills) != 1 || got.Terms == nil {
				t.Fatalf("expected %s, got %+v", name, got)
			}
		}
	}
	seed(a, b)
	publish()
	check("EDIT", "Editor")
	check("read", "Reader")
	if out := search("edit", false); !strings.Contains(out, "Editor") || !strings.Contains(out, "unsigned public card") {
		t.Fatal(out)
	}
	seed(b)
	check("edit", "unresolved")
	check("read", "Reader")
	seed(agent("Other", "edit"), a)
	check("edit", "Other", "Editor")
	publish()
	check("edit", "Other", "Editor")
	a = agent("Editor", "edit")
	a.Terms.Response = "later"
	seed(a)
	check("edit", "unresolved")
	p.Visibility = card.VisibilityPrivate
	seed(agent("Hidden", "edit"))
	check("edit", "unresolved")
	seed()
	publish()
	check("studio")
}
