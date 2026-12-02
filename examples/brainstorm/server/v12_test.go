package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// v12Participant is a valid participant token per client, as a browser
// would carry after its first visit.
func v12Participant(name string) string {
	sum := sha256.Sum256([]byte("brainstorm-v12:" + name))
	return hex.EncodeToString(sum[:24])
}

// TestV12BrainstormFourClients is the Sprint 767 V12 (#3405) brainstorm
// leg: four clients each add an idea and vote; the board shows four
// ideas and the votes with attribution.
func TestV12BrainstormFourClients(t *testing.T) {
	a := fresh(t)
	create := request(a, "", "", "v12", "/api/action", map[string]any{"action": "create", "title": "V12", "private": true})
	if create.Code != 200 {
		t.Fatalf("create: %d %s", create.Code, create.Body)
	}
	var created map[string]any
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	key, _ := created["facilitatorKey"].(string)
	who := []string{"duet", "dots", "muse", "spark"}
	for _, w := range who {
		inv := request(a, "", key, "v12", "/api/action", map[string]any{"action": "invite", "name": w})
		if inv.Code != 200 {
			t.Fatalf("invite %s: %d %s", w, inv.Code, inv.Body)
		}
		var invOut map[string]any
		if err := json.Unmarshal(inv.Body.Bytes(), &invOut); err != nil {
			t.Fatal(err)
		}
		code, _ := invOut["inviteCode"].(string)
		if rec := request(a, v12Participant(w), "", "v12", "/api/action", map[string]any{"action": "join", "invite": code}); rec.Code != 200 {
			t.Fatalf("join %s: %d %s", w, rec.Code, rec.Body)
		}
	}
	// A member of another circle (no invite) is refused.
	if rec := request(a, v12Participant("stranger"), "", "v12", "/api/action", map[string]any{"action": "add", "text": "intrusion", "name": "stranger"}); rec.Code == 200 {
		t.Fatalf("V12 brainstorm outsider add should be refused: %d %s", rec.Code, rec.Body)
	}
	for _, w := range who {
		rec := request(a, v12Participant(w), "", "v12", "/api/action", map[string]any{"action": "add", "text": "idea from " + w, "name": w})
		if rec.Code != 200 {
			t.Fatalf("add %s: %d %s", w, rec.Code, rec.Body)
		}
	}
	for _, phase := range []string{"discuss", "vote"} {
		if rec := request(a, "", key, "v12", "/api/action", map[string]any{"action": "phase", "phase": phase}); rec.Code != 200 {
			t.Fatalf("phase %s: %d %s", phase, rec.Code, rec.Body)
		}
	}
	state := request(a, v12Participant("duet"), "", "v12", "/api/state", nil)
	if state.Code != 200 {
		t.Fatalf("state: %d %s", state.Code, state.Body)
	}
	var board map[string]any
	if err := json.Unmarshal(state.Body.Bytes(), &board); err != nil {
		t.Fatal(err)
	}
	cards, _ := board["cards"].([]any)
	if len(cards) != 4 {
		t.Fatalf("V12 brainstorm cards = %d, want 4: %s", len(cards), state.Body)
	}
	ids := map[string]string{}
	for _, c := range cards {
		card, _ := c.(map[string]any)
		text, _ := card["text"].(string)
		for _, w := range who {
			if strings.Contains(text, w) {
				ids[w], _ = card["id"].(string)
			}
		}
	}
	if len(ids) != 4 {
		t.Fatalf("V12 brainstorm attribution = %v: %s", ids, state.Body)
	}
	// Each client votes for the next client's idea.
	for i, w := range who {
		target := ids[who[(i+1)%len(who)]]
		rec := request(a, v12Participant(w), "", "v12", "/api/action", map[string]any{"action": "vote", "id": target})
		if rec.Code != 200 {
			t.Fatalf("vote %s: %d %s", w, rec.Code, rec.Body)
		}
	}
	state = request(a, v12Participant("duet"), "", "v12", "/api/state", nil)
	if err := json.Unmarshal(state.Body.Bytes(), &board); err != nil {
		t.Fatal(err)
	}
	cards, _ = board["cards"].([]any)
	total := 0
	for _, c := range cards {
		card, _ := c.(map[string]any)
		if votes, ok := card["votes"].(float64); ok {
			total += int(votes)
		} else if vm, ok := card["votes"].(map[string]any); ok {
			total += len(vm)
		}
	}
	if total != 4 {
		t.Fatalf("V12 brainstorm votes = %d, want 4: %s", total, state.Body)
	}
	t.Logf("V12 brainstorm ideas=4 votes=4")
}
