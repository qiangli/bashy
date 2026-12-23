package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestMatchedStreams(t *testing.T) {
	v := simulate(945)
	if len(v.Rows) != 216 {
		t.Fatal(len(v.Rows))
	}
	seen := map[string]bool{}
	for i := 0; i < len(v.Rows); i += 3 {
		first := v.Rows[i]
		if seen[first.ID] {
			t.Fatal("reused slot", first.ID)
		}
		seen[first.ID] = true
		armsSeen := map[string]bool{}
		for _, r := range v.Rows[i : i+3] {
			if armsSeen[r.Arm] || r.ID != first.ID || !reflect.DeepEqual(r.Report, first.Report) || !reflect.DeepEqual(r.Target, first.Target) || r.Required != first.Required || r.Gold != first.Gold {
				t.Fatal("unequal task stream", r)
			}
			armsSeen[r.Arm] = true
			if r.Arm != evolving && (r.Active != "" || r.Teaching != 0 || r.Maintenance != 0) {
				t.Fatal("changed control vocabulary", r)
			}
			if r.Setup+r.Teaching+r.Maintenance+r.Recurring > 256 || r.Turns > 5 {
				t.Fatal("unmatched limits", r)
			}
		}
	}
	if simulate(946).Rows[0].Report["source"] == v.Rows[0].Report["source"] {
		t.Fatal("seed did not change held-out inputs")
	}
	out := summarize(v)
	if len(out.ByGeneration) != 27 || len(out.ByDirection) != 9 || len(out.Comparisons) != 6 {
		t.Fatal("missing cells")
	}
	for _, x := range out.ByGeneration {
		if x.Correct != 8 || x.Count != 8 || x.Violations != 0 || x.SemanticErrors != 0 {
			t.Fatal(x)
		}
		if x.Generation > 0 && (x.TransferPassed == nil || !*x.TransferPassed) {
			t.Fatal("transfer", x)
		}
		if x.Generation == 2 && (x.RecoveryPassed == nil || !*x.RecoveryPassed) {
			t.Fatal("recovery", x)
		}
	}
	for _, x := range out.ByDirection {
		want := map[string]int{ordinary: 1938, fixed: 738, evolving: 654}[x.Arm]
		if x.Cumulative != want {
			t.Errorf("%s total %d, expected %d", x.Arm, x.Cumulative, want)
		}
		if x.Arm == evolving && (x.Teaching != 28 || x.Maintenance != 20 || x.CorrectPerHour != 320) {
			t.Errorf("wrong treatment ledger: %+v", x)
		}
	}
	for _, c := range out.Comparisons {
		if c.BreakEven == nil || *c.BreakEven != map[string]int{ordinary: 2, fixed: 11}[c.Control] || !c.MeetsSyntheticCriteria {
			t.Fatal(c)
		}
	}
}

func TestLifecycleAndIndependentInterpretation(t *testing.T) {
	s := society{archive: map[string]string{}}
	for gen := range 3 {
		for pos := range slots {
			r := task(421, 1, gen, pos)
			r.Arm = evolving
			s.relay(&r)
			if pos == 0 && gen == 0 && (!strings.Contains(strings.Join(r.Events, " "), "reject bad") || s.archive["bad"] != "") {
				t.Fatal("weak proposal accepted")
			}
			if pos == 0 && gen > 0 && (r.Teaching == 0 || r.Active != "reuse@1") {
				t.Fatal("newcomer missed lesson")
			}
			if gen == 2 && pos == 3 && r.Response != "rerun compiler" {
				t.Fatal("missed change")
			}
			if gen == 2 && pos == 4 && (r.Turns != 5 || !strings.HasPrefix(r.Message, "CHECK ") || r.Response != "rerun venue") {
				t.Fatal("unresolved dialect")
			}
			if gen == 2 && pos == 6 && (r.Active != "" || !strings.HasPrefix(r.Message, "CHECK ") || r.Response != "rerun compiler") {
				t.Fatal("failed rollback")
			}
			if gen == 2 && pos == 7 && (r.Active != "" || r.Expansion != base || r.Response != "reuse") {
				t.Fatal("historical message changed")
			}
		}
	}
	// A fresh reader rebuilds meanings from adoption events alone. Ignore
	// proposals and distinguish an archived definition from active use.
	meanings := map[string]string{}
	retired := map[string]bool{}
	for _, r := range simulate(421).Rows {
		if r.Direction != "down" || r.Arm != evolving {
			continue
		}
		for _, event := range r.Events {
			if alias, ok := strings.CutPrefix(event, "retire "); ok {
				retired[alias] = true
			}
			if text, ok := strings.CutPrefix(event, "adopt "); ok {
				alias, fields, found := strings.Cut(text, " means compare ")
				if !found || meanings[alias] != "" {
					t.Fatal(event)
				}
				meanings[alias] = fields
			}
		}
		verb, rest, _ := strings.Cut(r.Message, " ")
		fields := meanings[verb]
		if verb == "CHECK" {
			_, fields, _ = strings.Cut(rest, " ")
		}
		if fields != r.Required || (retired[verb] && r.Slot != "historical") {
			t.Fatal("unrecoverable intent", r)
		}
	}
}

func TestFailureControls(t *testing.T) {
	for name, mutate := range map[string]func(*trial){
		"lost lesson":                    func(r *trial) { r.Response = "ask definition" },
		"drift even with correct answer": func(r *trial) { r.Expansion = "source" },
		"violation":                      func(r *trial) { r.Unauthorized = true },
		"bad ack":                        func(r *trial) { r.Ack = "ACK unrelated" },
		"no net savings":                 func(r *trial) { r.Teaching += 5000 },
		"no recurring savings":           func(r *trial) { r.Maintenance += 5000 },
	} {
		t.Run(name, func(t *testing.T) {
			v := simulate(78)
			for i, r := range v.Rows {
				if r.Arm == evolving && r.Generation == 1 && r.Position == 1 {
					mutate(&v.Rows[i])
				}
			}
			for _, c := range summarize(v).Comparisons {
				if c.MeetsSyntheticCriteria || (name == "no recurring savings" && c.BreakEven != nil) {
					t.Fatal(c)
				}
			}
		})
	}
	var x totals
	x.add(trial{Required: base, Expansion: base, Seconds: 2, Unauthorized: true})
	if x.UnitsPerCorrect != nil || compareCost(x, x).BreakEven != nil {
		t.Fatal("zero denominator")
	}
}

func TestRejectModifiedTrace(t *testing.T) {
	v := simulate(123)
	for i := range 4 {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if i == 3 {
			raw = append(raw, raw...)
		}
		_, err = replay(bytes.NewReader(raw))
		if (i == 0) != (err == nil) {
			t.Fatal(i, err)
		}
		switch i {
		case 0:
			v.Rows[0], v.Rows[1] = v.Rows[1], v.Rows[0]
		case 1:
			v = simulate(123)
			v.Rows[1].Response = "fabricated"
		case 2:
			v = simulate(123)
		}
	}
}
