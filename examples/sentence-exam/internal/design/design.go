package design

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
)

type model struct{ Name, Band string }

// Names from the plan, in table order. The two L1 names denote bindings.
var template = []model{
	{"claude-opus5.5", "L5"},
	{"codex-gpt6.3-astra", "L4"}, {"agy-gemini4-carbon", "L4"}, {"muse-wonder-full", "L4"}, {"opencode-glm-5.3", "L4"},
	{"opencode-deepseek-v4-pro", "L3"}, {"agy-gemini3.8-flash", "L3"},
	{"opencode-kimi-k3", "L2"}, {"claude-haiku5.5", "L2"},
	{"genie:gpt-oss:20b", "L1"}, {"opencode:big-pickle", "L1"},
}

type assignment struct {
	Channel, Pair, Band, Case, Trial string
	Arms                             []string
}
type Manifest struct {
	Protocol, Status, Book       string
	Seed                         uint64
	PilotSHA256, ReferenceSHA256 string
	Roster                       []model
	OwnerOnly                    []string
	Blocks                       []assignment
}

func CheckPilot(data []byte) ([]string, error) {
	var items []struct{ ID, Want string }
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	seen := map[string]string{}
	for _, item := range items {
		if _, ok := seen[item.ID]; ok || item.Want == "" {
			return nil, fmt.Errorf("duplicate or unscorable case %q", item.ID)
		}
		seen[item.ID] = item.Want
	}
	var owner []string
	if len(seen) != 40 {
		return nil, fmt.Errorf("expected 40 cases, got %d", len(seen))
	}
	for _, set := range []struct {
		prefix string
		size   int
	}{{"A", 24}, {"R", 16}} {
		for i := 1; i <= set.size; i++ {
			id := fmt.Sprintf("%s%02d", set.prefix, i)
			if seen[id] == "" {
				return nil, fmt.Errorf("missing case %s", id)
			}
			if set.prefix == "A" && seen[id] == "P7" {
				owner = append(owner, id)
			}
		}
	}
	if len(owner) != 3 {
		return nil, fmt.Errorf("expected three owner referrals")
	}
	return owner, nil
}

func Generate(dir, book string, seed uint64) (Manifest, error) {
	var m Manifest
	if book != "open" && book != "none" && book != "link" {
		return m, fmt.Errorf("unknown book mode %q", book)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pilot.json"))
	if err != nil {
		return m, err
	}
	owner, err := CheckPilot(raw)
	if err != nil {
		return m, err
	}
	ref, err := os.ReadFile(filepath.Join(dir, "../../cmd/bashy/testdata/dhnt-sentences.md"))
	if err != nil {
		return m, err
	}
	if !bytes.Contains(ref, []byte("| A1 ")) {
		return m, fmt.Errorf("missing sentence reference")
	}
	m = Manifest{
		Protocol: "945-v0.2", Status: "template-unresolved", Book: book, Seed: seed,
		PilotSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), ReferenceSHA256: fmt.Sprintf("%x", sha256.Sum256(ref)),
		Roster: slices.Clone(template), OwnerOnly: owner,
	}
	rng := rand.New(rand.NewPCG(seed, 945))
	for _, agent := range template[:10] {
		for i := 1; i <= 24; i++ {
			id := fmt.Sprintf("A%02d", i)
			for rep := 1; rep <= 2; rep++ {
				m.Blocks = append(m.Blocks, assignment{"A", agent.Name, agent.Band, id, fmt.Sprintf("%s/%d", id, rep), []string{"translate"}})
			}
		}
	}
	relay := func(channel string, sender, receiver model, rep int) {
		// R01–04 supervision, R05–08 coordination, R09–12 collaboration,
		// R13–16 exceptions. Balance first arm within each set, including L5.
		for category := 0; category < 4; category++ {
			for pos, offset := range rng.Perm(4) {
				id := fmt.Sprintf("R%02d", 4*category+offset+1)
				arms := []string{"nl", "bashsharp"}
				if pos >= 2 {
					slices.Reverse(arms)
				}
				m.Blocks = append(m.Blocks, assignment{channel, sender.Name + ">" + receiver.Name, receiver.Band, id, fmt.Sprintf("%s/%d", id, rep), arms})
			}
		}
	}
	for _, i := range []int{1, 5, 7, 9} {
		relay("B", template[i], template[i+1], 1)
		relay("B", template[i+1], template[i], 1)
	}
	for rep := 1; rep <= 2; rep++ {
		relay("B", template[0], template[0], rep)
	}
	for _, s := range []int{0, 1} {
		for _, r := range []int{5, 7, 9} {
			relay("C", template[s], template[r], 1)
		}
	}
	rng.Shuffle(len(m.Blocks), func(i, j int) { m.Blocks[i], m.Blocks[j] = m.Blocks[j], m.Blocks[i] })
	return m, nil
}
