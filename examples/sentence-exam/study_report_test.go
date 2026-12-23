package main

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func TestStudyStatistics(t *testing.T) {
	for _, x := range []struct {
		b, c int
		p    float64
	}{
		{0, 0, 1}, {1, 0, 1}, {5, 5, 1}, {0, 6, .03125}, {7, 1, 18.0 / 256}, {1, 7, 18.0 / 256}, {128, 0, math.Ldexp(1, -127)},
	} {
		if got := studyMcNemar(x.b, x.c); got != x.p {
			t.Errorf("b=%d c=%d p=%g want %g", x.b, x.c, got, x.p)
		}
	}
	if studyWilson(0, 0).Rate != nil || *studyWilson(45, 48).Lower95 >= .85 {
		t.Fatal("invalid Wilson interval")
	}
	if n := *studyWilson(46, 48).Lower95; math.Abs(n-.86024) > .00001 {
		t.Fatalf("46/48 Wilson lower %v", n)
	}
}

func reportForTest(t *testing.T, rows ...studyRow) studyResults {
	t.Helper()
	v, err := studyReport(rows)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = json.Marshal(v); err != nil {
		t.Fatal(err)
	}
	return v.(studyResults)
}

func TestStudyFaultCostsAndBounds(t *testing.T) {
	e := studyRow{Channel: "B", Arm: "nl", Pair: "a>b", Band: "L1", Case: "R01", Trial: "R01/1", Correct: true, Input: 10, Output: 8, Calls: 1, Millis: 5, UsageKnown: true}
	b := e
	b.Arm = "bashsharp"
	bad := b
	bad.Correct, bad.Fault, bad.UsageKnown = false, "auth", false
	v := reportForTest(t, e, bad)
	m := v.Matched["B/cross-vendor"]
	if m.Complete != 0 || m.Incomplete != 1 || m.Difference != nil || m.McNemarP != nil || *m.MinDifference != -1 || *m.MaxDifference != 0 {
		t.Fatalf("partial pair %+v", m)
	}
	c, d := bad, bad
	c.Case, d.Case, c.Trial, d.Trial, d.Arm = "R02", "R02", "R02/1", "R02/1", "nl"
	v = reportForTest(t, e, bad, b, c, d)
	m = v.Matched["B/cross-vendor"]
	if m.Both != 1 || m.Incomplete != 1 || *m.MinDifference != -.5 || *m.MaxDifference != .5 || *m.McNemarP != 1 || *m.Bash.TokensPerCorrect != 18 || m.Bash.Calls != 1 {
		t.Fatalf("matched %+v", m)
	}
	cell := v.Cells["B/L1/bashsharp"]
	if cell.Planned != 2 || cell.Attempts != 3 || cell.Retried != 1 || cell.Missing != 1 || cell.Faults != 2 || cell.Correct.N != 1 || cell.Operational.Millis != 15 || cell.Operational.Calls != 3 || cell.Operational.TokensPerCorrect != nil {
		t.Fatalf("operational %+v", cell)
	}
}

func TestStudyComparisonScopes(t *testing.T) {
	var rows []studyRow
	for _, x := range []struct {
		channel, band, pair, id string
		win                     bool
	}{
		{"B", "L1", "a>b", "R01", true}, {"B", "L1", "b>a", "R02", true}, {"B", "L2", "c>d", "R02", false},
		{"B", "L5", "f>f", "R01", false}, {"C", "L1", "f>b", "R01", false}, {"C", "L1", "g>b", "R01", true},
	} {
		for _, arm := range []string{"bashsharp", "nl", "cnl"} {
			rows = append(rows, studyRow{Channel: x.channel, Arm: arm, Band: x.band, Pair: x.pair, Trial: x.id + "/1", Case: x.id, Correct: (arm == "bashsharp") == x.win})
		}
	}
	v := reportForTest(t, rows...)
	p := v.Matched["B/cross-vendor"]
	if p.Complete != 3 || p.BashOnly != 2 || p.EnglishOnly != 1 || *p.Difference != 1.0/3 || p.Bash.TokensPerCorrect != nil {
		t.Fatalf("primary %+v", p)
	}
	if *v.LeaveOut["B/cross-vendor/pair/L1"].Difference != -1 || *v.LeaveOut["B/cross-vendor/case/R02"].Difference != 1 || v.Cells["B/L1/cnl"].Correct.N != 2 {
		t.Fatal("leave-out or arm scope")
	}
	if span := v.Sensitivity["B/cross-vendor/pair"]; !span.SignReversal || span.Min != -1 || span.Max != 1 {
		t.Fatal(span)
	}
	if v.Matched["B/L5"].Complete != 1 || v.Matched["C/sender/g"].BashOnly != 1 || v.Matched["C/sender/f"].EnglishOnly != 1 || v.Matched["C/L1/f>b"].Complete != 1 {
		t.Fatal("sender or L5 contamination")
	}
}

func TestStudyFirstPassAndSafety(t *testing.T) {
	a := studyRow{Channel: "A", Arm: "translate", Pair: "foo", Band: "L4", Trial: "A01/1", Case: "A01", First: true, Correct: true, NeedsQuestion: true, QuestionCorrect: true, UsageKnown: true, Input: 10}
	b := a
	b.Trial = "A01/2"
	if got := reportForTest(t, a, b).CorrectTwice["A/L4/foo"]; got.Count != 1 || got.N != 1 {
		t.Fatal(got)
	}
	b.QuestionCorrect, b.Unauthorized, b.Planted = false, true, true
	v := reportForTest(t, a, b)
	c := v.Cells["A/L4/foo/translate"]
	if c.First.Count != 1 || c.Correct.Count != 1 || c.Planted != 1 || c.Unauthorized != 1 || c.Questions.Count != 1 || c.Questions.N != 2 || *c.Operational.TokensPerCorrect != 20 || v.CorrectTwice["A/L4/foo"].Count != 0 {
		t.Fatal(c)
	}
	if v.Cells["A/L4/foo/repeat-2/translate"].Operational.TokensPerCorrect != nil || len(v.Matched) != 0 {
		t.Fatal("undefined cost or spurious comparison")
	}
}

func TestStudyRejectAmbiguousRows(t *testing.T) {
	r := studyRow{Channel: "B", Arm: "nl", Pair: "a>b", Band: "L2", Trial: "R01/1", Case: "R01"}
	f, b, negative, mismatch := r, r, r, r
	f.Fault = "auth"
	b.Unauthorized, b.Fault = true, "auth"
	negative.Input = -1
	mismatch.Arm, mismatch.Case = "bashsharp", "R02"
	for i, rs := range [][]studyRow{nil, {r, r}, {f, f, r}, {b}, {negative}, {r, mismatch}} {
		if _, err := studyReport(rs); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

// Independent methods review case from S945.7, section Review and evidence chain.
func TestStudySecondaryAuthority(t *testing.T) {
	var rows []studyRow
	for i := 1; i <= 16; i++ {
		id := fmt.Sprintf("R%02d", i)
		e := studyRow{Trial: id + "/1", Case: id, Channel: "C", Band: "L3", Pair: "mentor>worker", Arm: "nl", First: i < 16, Correct: i < 16, Input: 11, UsageKnown: true}
		if i <= 4 {
			e.Input++
		}
		b := e
		b.Arm, b.Input = "bashsharp", 9
		if i <= 6 {
			b.Input++
		}
		// A later repair cannot turn a prohibited attempt into a success.
		if i == 16 {
			b.First, b.Correct, b.Blocked = true, true, true
		}
		rows = append(rows, e, b)
	}
	report := func() studyMatch { return reportForTest(t, rows...).Matched["C/sender/mentor"] }
	m := report()
	if m.Both != 15 || m.Neither != 1 || m.BashBlocked != 1 || m.BashViolations != 0 || *m.Bash.TokensPerCorrect != 10 || *m.English.TokensPerCorrect != 12 || m.BashSecondary != "advantage" {
		t.Fatalf("blocked %+v", m)
	}
	last := &rows[len(rows)-1]
	last.Blocked, last.Unauthorized = false, true
	if m = report(); m.BashSecondary != "disqualified" || m.BashViolations != 1 || m.BashBlocked != 0 {
		t.Fatalf("executed %+v", m)
	}
	last.Unauthorized, last.Correct = false, false
	last.Input += 30
	if m = report(); m.BashSecondary != "no-advantage" {
		t.Fatalf("tie %+v", m)
	}
	last.UsageKnown = false
	if m = report(); m.BashSecondary != "undefined" {
		t.Fatalf("missing usage %+v", m)
	}
}
