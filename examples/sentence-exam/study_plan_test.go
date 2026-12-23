package main

import (
	"strings"
	"testing"

	"github.com/qiangli/bashy/examples/sentence-exam/internal/design"
)

func testPlan(t *testing.T, ch string) frozenPlan {
	t.Helper()
	f := frozenPlan{Channel: ch, Book: "open", Seed: 945, TemplateSHA256: "81d102c7ebf43581ebb29cf8a8098787d6d9f13a1c0d4d3b4ce88aeaecb4554f"}
	m, err := design.Generate(".", f.Book, f.Seed)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, b := range m.Blocks {
		if b.Channel != ch {
			continue
		}
		for _, s := range strings.Split(b.Pair, ">") {
			if !seen[s] {
				seen[s] = true
				f.Models = append(f.Models, planModel{Slot: s, Agent: "alias-" + s, Binding: s, Vendor: s, Version: "1"})
			}
		}
	}
	return f
}

func TestFullInventory(t *testing.T) {
	for ch, n := range map[string]int{"A": 480, "B": 320, "C": 192} {
		f := testPlan(t, ch)
		for i, v := range f.Models {
			f.Models[i] = planModel{Slot: v.Slot, Unavailable: "offline"}
		}
		p, err := resolvePlan(".", f)
		if err != nil {
			t.Fatal(err)
		}
		rows := p.reconcile(nil)
		if len(rows) != n || len(p.index) != 0 {
			t.Fatal(ch, len(rows))
		}
		out, err := studyReport(rows)
		if err != nil {
			t.Fatal(err)
		}
		result := out.(studyResults)
		for name, c := range result.Cells {
			if c.Missing != c.Planned || c.Unobserved != c.Planned || c.Attempts+c.Faults+c.Operational.UnknownUsage != 0 || c.Correct.Rate != nil {
				t.Fatal(name, c)
			}
		}
		if ch == "B" {
			m := result.Matched["B/cross-vendor"]
			if m.Incomplete != 128 || m.Difference != nil || *m.MinDifference != -1 || *m.MaxDifference != 1 {
				t.Fatal(m)
			}
		}
	}
}

func TestPlanReconciliation(t *testing.T) {
	f := testPlan(t, "B")
	p, err := resolvePlan(".", f)
	if err != nil {
		t.Fatal(err)
	}
	logAt := func(i int) pilotLog {
		r := p.scheduled[i]
		r.Fault = ""
		parts := strings.Split(r.Pair, ">")
		bindings := append([]string(nil), parts...)
		for j := range parts {
			parts[j] = "alias-" + parts[j]
		}
		r.Pair = strings.Join(parts, ">")
		return pilotLog{Row: r, Book: "open", Bindings: bindings}
	}
	l := logAt(1)
	for _, change := range []func(*pilotLog){
		func(l *pilotLog) { l.Book = "none" }, func(l *pilotLog) { l.Row.Trial = "R01/3" }, func(l *pilotLog) { l.Row.Band = "L0" }, func(l *pilotLog) { l.Bindings = nil }, func(l *pilotLog) { l.Row.Pair = "scripted>scripted" }, func(l *pilotLog) { l.Row.Channel = "C" },
	} {
		bad := l
		change(&bad)
		if p.check(bad) == nil {
			t.Fatal(bad)
		}
	}
	if p.check(l) != nil || p.check(logAt(0)) == nil {
		t.Fatal("order")
	}
	l.Row.Correct = true
	rows := p.reconcile([]studyRow{l.Row})
	if len(rows) != 320 || rows[0].Pair != p.scheduled[1].Pair {
		t.Fatal("slot mapping")
	}
	if _, err := studyReport(rows); err != nil {
		t.Fatal(err)
	}
	f.Seed++
	if _, err = resolvePlan(".", f); err == nil {
		t.Fatal("wrong seed")
	}
	f.Seed--
	for i := range f.Models {
		f.Models[i].Vendor = "same"
	}
	if _, err = resolvePlan(".", f); err == nil {
		t.Fatal("same vendor")
	}
}

func TestCodingPlanBinding(t *testing.T) {
	a := agent{"opencode-glm-5.3", "opencode:glm-5.3", "flat"}
	if checkCodingPlan([]agent{a}) != nil {
		t.Fatal("flat binding rejected")
	}
	for _, bad := range []agent{{a.Name, a.Binding, "flat_then_metered"}, {a.Name, "other", a.Billing}, {"other", a.Binding, a.Billing}} {
		if checkCodingPlan([]agent{bad}) == nil {
			t.Fatal("unsafe binding accepted")
		}
	}
	for _, args := range [][]string{{"--glm-coding-plan"}, {"--glm-coding-plan", "--translate", "--allow-metered", "--band", "L4"}, {"--glm-coding-plan", "--study-dry"}} {
		if run(args) == nil {
			t.Fatal(args)
		}
	}
}

func TestPlanProviderModel(t *testing.T) {
	f := testPlan(t, "A")
	p, err := resolvePlan(".", f)
	if err != nil {
		t.Fatal(err)
	}
	r := p.scheduled[0]
	s := p.slots[r.Pair]
	r.Pair = s.Agent
	l := pilotLog{Book: f.Book, Row: r, Bindings: []string{s.Binding}, Turns: []pilotTurn{{Role: "translator", ChatModel: "different"}}}
	l.Row.Fault = ""
	if p.check(l) == nil {
		t.Fatal("model drift")
	}
	l.Turns[0].ChatModel = s.Version
	if err := p.check(l); err != nil {
		t.Fatal(err)
	}
	l.Turns[0] = pilotTurn{Role: "translator", Fault: "delegate envelope missing"}
	l.Row.Fault = l.Turns[0].Fault
	if err := p.check(l); err != nil {
		t.Fatal(err)
	}
}
