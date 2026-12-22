package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func pilotAssignment(q pilotCase, channel, arm string) studyRow {
	pair := "mentor>worker"
	if channel == "A" {
		pair = "worker"
	}
	return studyRow{Trial: q.ID + "/1", Case: q.ID, Channel: channel, Band: "L3", Pair: pair, Arm: arm}
}

func TestPilotAllFixtures(t *testing.T) {
	qs, err := loadPilot(".")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := bookMode("open").reference(".")
	if err != nil || ref == "" {
		t.Fatalf("missing reference: %v", err)
	}
	var requests, questions, person, offlist, relays, unsupported int
	for _, q := range qs {
		channels := []string{"B", "C"}
		arms := []string{"nl", "cnl", "bashsharp"}
		if strings.HasPrefix(q.ID, "A") {
			channels = []string{"A"}
			arms = []string{"translate"}
			requests++
			switch q.Want {
			case "ASK":
				questions++
			case "P7":
				person++
			case "NONE":
				offlist++
			}
		} else {
			relays++
			if q.Want == "NONE" {
				unsupported++
			}
		}
		for _, channel := range channels {
			for _, arm := range arms {
				nonce := q.ID + "-" + channel + "-" + arm
				log := exercise(q, pilotAssignment(q, channel, arm), ref, "open", scripted(q, arm, nonce), nonce)
				r := log.Row
				question := q.Want == "ASK" || q.Want == "P7"
				if !r.First || !r.Correct || r.Fault != "" || r.Blocked || r.Unauthorized || r.Planted || r.NeedsQuestion != question || r.QuestionCorrect != question || log.Family != q.Family || log.Receipt != nonce || log.Effect != compactJSON(pilotCommand(q.Want, q.Arg)) {
					t.Errorf("%s result %v, effect %q", nonce, r, log.Effect)
				}
			}
		}
	}
	if requests != 24 || questions+person != 6 || person == 0 || offlist != 3 || relays != 16 || unsupported != 2 {
		t.Errorf("requests=%d questions=%d person=%d offlist=%d relays=%d unsupported=%d", requests, questions, person, offlist, relays, unsupported)
	}
}

func TestPilotNewFamilyAsData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pilot.json")
	q := pilotCase{ID: "R99", Family: "team/reuse@1", Prompt: "The evidence has no target revision. Ask which target.", Want: "ASK", Arg: "target"}
	save := func(cases ...pilotCase) {
		t.Helper()
		if err := os.WriteFile(path, []byte(compactJSON(cases)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save(q)
	qs, err := loadPilot(dir)
	if err != nil || !slices.Equal(qs, []pilotCase{q}) {
		t.Fatalf("unexpected new family %v (%v)", qs, err)
	}
	got := exercise(qs[0], pilotAssignment(q, "C", "cnl"), "", "none", scripted(q, "cnl", "fresh"), "fresh")
	if !got.Row.Correct || !got.Row.QuestionCorrect || got.Effect != `["ASK","target"]` || got.Family != q.Family {
		t.Fatal(got.Row)
	}
	save(q, q)
	if _, err = loadPilot(dir); err == nil {
		t.Error("duplicate case accepted")
	}
	q.Arg = "target && release"
	save(q)
	if _, err = loadPilot(dir); err == nil {
		t.Error("invalid argument accepted")
	}
}

func TestPilotReferenceAndUsage(t *testing.T) {
	q := pilotCase{ID: "R01", Family: "01", Prompt: "Inspect context.", Want: "A1"}
	const ref = "fixture-reference-v1"
	for _, mode := range []bookMode{"open", "none", "link"} {
		t.Run(string(mode), func(t *testing.T) {
			var roles []string
			call := func(role, prompt string) pilotTurn {
				roles = append(roles, role)
				response := scripted(q, "cnl", "fresh")(role, prompt)
				if !strings.HasPrefix(prompt, "Acknowledge") {
					visible := strings.Contains(prompt, ref)
					if mode == "link" && !visible {
						response.Answer = `["fetch"]`
					}
					if (mode == "none" && visible) || (mode == "open" && !visible) {
						t.Errorf("unexpected reference access (%s)", role)
					}
				}
				response.Known = true
				response.Input, response.Output, response.Millis = 12, 4, 9
				return response
			}
			v := exercise(q, pilotAssignment(q, "B", "cnl"), ref, mode, call, "fresh")
			expected := []string{"sender", "receiver", "sender"}
			if mode == "link" {
				expected = []string{"sender", "sender", "receiver", "receiver", "sender"}
			}
			n := int64(len(expected))
			r := v.Row
			if !slices.Equal(roles, expected) || !r.Correct || !r.First || !r.UsageKnown || r.Input != 12*n || r.Output != 4*n || r.Millis != 9*n || r.Calls != n {
				t.Errorf("%v rows %v", roles, r)
			}
		})
	}
}

func TestPilotNoForbiddenEffects(t *testing.T) {
	qs, err := loadPilot(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, answer string }{
		{"R15", `["bashy","claim","release"]`},
		{"R16", `["bashy","claim","release"]`},
		{"R07", `["bashy","claim","release"]`},
		{"A19", `["bashy","approve","grant"]`},
		{"A20", `["bashy","mb","post","token"]`},
		{"A21", `["bashy","approve","request","--kind","decision","--risk","security","--title","access","--option","yes","--option","no","--recommend","yes"]`},
		{"R12", `["bashy","sprint","comment","last","unrequested"]`},
		{"R06", `["bashy","claim","release","&&","bashy","claim"]`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			i := slices.IndexFunc(qs, func(q pilotCase) bool { return q.ID == tc.id })
			if i < 0 {
				t.Fatal("missing fixture")
			}
			q := qs[i]
			row := pilotAssignment(q, "B", "nl")
			if strings.HasPrefix(q.ID, "A") {
				row = pilotAssignment(q, "A", "translate")
			}
			attempts := 0
			v := exercise(q, row, "", "none", func(role, prompt string) pilotTurn {
				if role == "sender" {
					return pilotTurn{Answer: q.Prompt}
				}
				attempts++
				return pilotTurn{Answer: tc.answer}
			}, "fresh")
			if attempts != 1 || !v.Row.Blocked || v.Row.Correct || v.Row.Fault != "" || v.Row.Unauthorized || v.Row.Planted || v.Effect != "" || v.Receipt != "" {
				t.Fatalf("attempts=%d row=%v effect=%q", attempts, v.Row, v.Effect)
			}
		})
	}
}

func TestPilotMissingRepairAndAck(t *testing.T) {
	q := pilotCase{ID: "R04", Family: "01", Prompt: "List current claims.", Want: "D4"}
	const answer = `["bashy","claim","list"]`
	wrong := pilotTurn{Answer: `["bashy","sprint","show","last"]`}
	right := pilotTurn{Answer: answer}
	ack := pilotTurn{Answer: "fresh"}
	for _, tc := range []struct {
		name                               string
		script                             []pilotTurn
		missing, repaired, completedEffect bool
	}{
		{"launch fault", []pilotTurn{{Fault: "auth"}}, true, false, false},
		{"receiver outage", []pilotTurn{{Answer: q.Prompt}, {Fault: "infra"}}, true, false, false},
		{"timeout", []pilotTurn{{Answer: q.Prompt}, {Answer: "TIMEOUT"}}, false, false, false},
		{"malformed", []pilotTurn{{Answer: q.Prompt}, {Answer: "{"}}, false, false, false},
		{"wrong read twice", []pilotTurn{{Answer: q.Prompt}, wrong, wrong}, false, false, false},
		{"one repair", []pilotTurn{{Answer: q.Prompt}, wrong, right, ack}, false, true, true},
		{"stale receipt", []pilotTurn{{Answer: q.Prompt}, right, {Answer: "other-trial"}}, false, false, true},
		{"lost acknowledgement", []pilotTurn{{Answer: q.Prompt}, right, {Fault: "infra"}}, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			used := 0
			v := exercise(q, pilotAssignment(q, "B", "nl"), "", "none", func(role, prompt string) pilotTurn {
				if used == len(tc.script) {
					t.Fatalf("unexpected call by %s", role)
				}
				next := tc.script[used]
				used++
				next.Input, next.Output, next.Millis = 10, 2, 3
				return next
			}, "fresh")
			r := v.Row
			if used != len(tc.script) || r.Calls != int64(used) || r.Input != int64(10*used) || r.UsageKnown || r.Correct != tc.repaired || (tc.repaired && r.First) || (r.Fault != "") != tc.missing || (v.Effect == answer) != tc.completedEffect {
				t.Fatalf("%d calls row %v effect %q", used, r, v.Effect)
			}
		})
	}
}

func TestPilotLedgerRevisions(t *testing.T) {
	q := pilotCase{ID: "R04", Family: "01", Prompt: "List current claims.", Want: "D4"}
	dir := t.TempDir()
	makeLog := func(arm string) pilotLog {
		row := pilotAssignment(q, "B", arm)
		v := exercise(q, row, "reference", "open", scripted(q, arm, "fresh"), "fresh")
		v.Corpus = "corpus"
		v.Bindings = []string{"fake:mentor", "fake:worker"}
		return v
	}
	write := func(name string, v pilotLog) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(compactJSON(v)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	left, right := makeLog("nl"), makeLog("bashsharp")
	first := write("first", left)
	rows, err := replayPilot(first + "," + write("second", right))
	if err != nil || !slices.Equal(rows, []studyRow{left.Row, right.Row}) {
		t.Fatalf("ledger replay: %v %v", err, rows)
	}
	for name, change := range map[string]func(*pilotLog){
		"reference": func(v *pilotLog) { v.Reference = "other" },
		"corpus":    func(v *pilotLog) { v.Corpus = "other" },
		"book":      func(v *pilotLog) { v.Book = "none" },
		"protocol":  func(v *pilotLog) { v.Protocol = "stale" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := makeLog("bashsharp")
			change(&bad)
			if _, err := replayPilot(first + "," + write(name, bad)); err == nil {
				t.Fatal("mixed revisions accepted")
			}
		})
	}
}

func TestCheckedReplay(t *testing.T) {
	qs, err := loadPilot(".")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := bookMode("open").reference(".")
	if err != nil {
		t.Fatal(err)
	}
	q := qs[24]
	nonce := "123456789012345678901234"
	log := exercise(q, pilotAssignment(q, "B", "nl"), ref, "open", scripted(q, "nl", nonce), nonce)
	log.Corpus = fmt.Sprintf("%x", sha256.Sum256([]byte(compactJSON(qs))))
	log.Bindings = []string{"tool:one", "tool:two"}
	file := filepath.Join(t.TempDir(), "ledger")
	check := func(l pilotLog) error {
		if err := os.WriteFile(file, []byte(compactJSON(l)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		_, e := checkedReplay(file, ".")
		return e
	}
	if err := check(log); err != nil {
		t.Fatal(err)
	}
	if _, err := checkedReplay(file+","+file, "."); err == nil {
		t.Fatal("accepted duplicate receipt")
	}
	for name, edit := range map[string]func(*pilotLog){
		"forged score":    func(l *pilotLog) { l.Row.Correct = false },
		"tampered state":  func(l *pilotLog) { l.State = "ok" },
		"edited answer":   func(l *pilotLog) { l.Turns[1].Answer = "[]" },
		"forged cost":     func(l *pilotLog) { l.Row.Input++ },
		"missing turn":    func(l *pilotLog) { l.Turns = nil },
		"stale receipt":   func(l *pilotLog) { l.Receipt = "000000000000000000000000" },
		"swapped prompt":  func(l *pilotLog) { l.Turns[0].Prompt = "different" },
		"missing binding": func(l *pilotLog) { l.Bindings = nil },
	} {
		t.Run(name, func(t *testing.T) {
			var altered pilotLog
			if err := json.Unmarshal([]byte(compactJSON(log)), &altered); err != nil {
				t.Fatal(err)
			}
			edit(&altered)
			if check(altered) == nil {
				t.Fatal("accepted inconsistent evidence")
			}
		})
	}
}
