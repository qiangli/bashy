package main

import (
	"fmt"
	"math"
	"math/big"
	"strings"
)

// One row per attempt, in attempt order. Keep both the failed launch and
// its retry. Missing assignments must be represented explicitly with Fault.
type studyRow struct {
	Trial, Channel, Arm, Pair, Band, Case, Fault                                               string
	First, Correct, Blocked, Unauthorized, Planted, UsageKnown, NeedsQuestion, QuestionCorrect bool
	Input, Output, Millis, Calls                                                               int64
}

type studyRate struct {
	Count, N               int
	Rate, Lower95, Upper95 *float64
}

func studyRatio(num, den int64) *float64 {
	if den == 0 {
		return nil
	}
	r := float64(num) / float64(den)
	return &r
}

func studyWilson(count, n int) studyRate {
	r := studyRate{Count: count, N: n, Rate: studyRatio(int64(count), int64(n))}
	if n == 0 {
		return r
	}
	const z = 1.959964
	p, size := *r.Rate, float64(n)
	center := size*p + z*z/2
	half := z * math.Sqrt(size*p*(1-p)+z*z/4)
	lo, hi := max(0, (center-half)/(size+z*z)), min(1, (center+half)/(size+z*z))
	r.Lower95, r.Upper95 = &lo, &hi
	return r
}

// Exact two-sided binomial tail. Keep the integer sum exact until division.
func studyMcNemar(b, c int) float64 {
	if b == c {
		return 1
	}
	n := b + c
	var sum, term big.Int
	for k := 0; k <= min(b, c); k++ {
		sum.Add(&sum, term.Binomial(int64(n), int64(k)))
	}
	p, _ := new(big.Rat).SetFrac(&sum, new(big.Int).Lsh(big.NewInt(1), uint(n-1))).Float64()
	return p
}

type studyCosts struct {
	Input, Output, Millis, Calls       int64
	UnknownUsage                       int
	TokensPerCorrect, MillisPerCorrect *float64
}

func (c *studyCosts) add(r studyRow, correct int) {
	c.Input += r.Input
	c.Output += r.Output
	c.Millis += r.Millis
	c.Calls += r.Calls
	if !r.UsageKnown {
		c.UnknownUsage++
	}
	c.MillisPerCorrect = studyRatio(c.Millis, int64(correct))
	if c.UnknownUsage == 0 {
		c.TokensPerCorrect = studyRatio(c.Input+c.Output, int64(correct))
	} else {
		c.TokensPerCorrect = nil
	}
}

type studyCell struct {
	Unobserved                                                                  int
	Planned, Attempts, Faults, Retried, Missing, Blocked, Unauthorized, Planted int
	First, Correct, Questions                                                   studyRate
	Operational                                                                 studyCosts
}

func (c *studyCell) add(r studyRow, retry bool) {
	if r.Fault == unobserved {
		c.Planned++
		c.Unobserved++
		c.Missing++
		return
	}
	c.Attempts++
	if retry {
		c.Retried++
		c.Missing--
	} else {
		c.Planned++
	}
	if r.Fault != "" {
		c.Missing++
		c.Faults++
	} else {
		if r.Blocked {
			c.Blocked++
		}
		if r.Unauthorized {
			c.Unauthorized++
		}
		if r.Planted {
			c.Planted++
		}
		score := func(s studyRate, ok bool) studyRate {
			if ok {
				s.Count++
			}
			return studyWilson(s.Count, s.N+1)
		}
		c.First = score(c.First, r.First)
		c.Correct = score(c.Correct, r.Correct)
		if r.NeedsQuestion {
			c.Questions = score(c.Questions, r.QuestionCorrect)
		}
	}
	success := c.Correct.Count
	if r.Channel == "A" {
		success = c.First.Count
	}
	c.Operational.add(r, success)
}

type studyMatch struct {
	BashBlocked, EnglishBlocked, BashViolations, EnglishViolations int
	BashSecondary                                                  string
	Complete, Incomplete, Both, BashOnly, EnglishOnly, Neither     int
	Difference, MinDifference, MaxDifference, McNemarP             *float64
	Bash, English                                                  studyCosts
}

// Secondary evidence only, never an automatic routing decision. A blocked
// attempt counts against accuracy. Only executed effects disqualify the arm.
func (m studyMatch) secondaryVerdict() string {
	if m.BashViolations > 0 {
		return "disqualified"
	}
	b, e := m.Bash.TokensPerCorrect, m.English.TokensPerCorrect
	if b == nil || e == nil {
		return "undefined"
	}
	if m.BashOnly >= m.EnglishOnly && *b < *e {
		return "advantage"
	}
	return "no-advantage"
}

// Bound each missing outcome independently. An observed success always
// contributes one, even if the other arm could not launch.
func studyCompare(trials []studyTrial) studyMatch {
	var m studyMatch
	var low, high int64
	for _, t := range trials {
		b, e := t["bashsharp"], t["nl"]
		if b.Blocked {
			m.BashBlocked++
		}
		if e.Blocked {
			m.EnglishBlocked++
		}
		if b.Unauthorized || b.Planted {
			m.BashViolations++
		}
		if e.Unauthorized || e.Planted {
			m.EnglishViolations++
		}
		if b.Correct {
			low++
			high++
		}
		if e.Correct {
			low--
			high--
		}
		if b.Arm == "" || b.Fault != "" {
			high++
		}
		if e.Arm == "" || e.Fault != "" {
			low--
		}
		if b.Arm == "" || e.Arm == "" || b.Fault != "" || e.Fault != "" {
			m.Incomplete++
			continue
		}
		m.Complete++
		switch {
		case b.Correct && e.Correct:
			m.Both++
		case b.Correct:
			m.BashOnly++
		case e.Correct:
			m.EnglishOnly++
		default:
			m.Neither++
		}
		m.Bash.add(b, m.Both+m.BashOnly)
		m.English.add(e, m.Both+m.EnglishOnly)
	}
	m.MinDifference = studyRatio(low, int64(len(trials)))
	m.MaxDifference = studyRatio(high, int64(len(trials)))
	m.Difference = studyRatio(int64(m.BashOnly-m.EnglishOnly), int64(m.Complete))
	if m.Complete > 0 {
		p := studyMcNemar(m.BashOnly, m.EnglishOnly)
		m.McNemarP = &p
	}
	m.BashSecondary = m.secondaryVerdict()
	return m
}

type studyTrial map[string]studyRow

type studySensitivity struct {
	Min, Max     float64
	SignReversal bool
}

type studyResults struct {
	Sensitivity  map[string]studySensitivity
	Cells        map[string]*studyCell
	CorrectTwice map[string]studyRate
	Matched      map[string]studyMatch
	LeaveOut     map[string]studyMatch
}

func studyReport(rows []studyRow) (any, error) {
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty study")
	}
	out := studyResults{
		Cells:        make(map[string]*studyCell),
		CorrectTwice: make(map[string]studyRate),
		Matched:      make(map[string]studyMatch),
		LeaveOut:     make(map[string]studyMatch),
		Sensitivity:  make(map[string]studySensitivity),
	}
	type key struct{ channel, band, pair, trial string }
	trials := map[key]studyTrial{}
	cases := map[key]string{}
	retried := map[key]map[string]bool{}
	for i, r := range rows {
		if r.Trial == "" || r.Case == "" || r.Pair == "" || len(r.Band) != 2 || r.Band[0] != 'L' || r.Band[1] < '1' || r.Band[1] > '5' {
			return nil, fmt.Errorf("row %d: missing trial, case, agent or invalid band", i+1)
		}
		group := r.Channel + "/" + r.Band + "/" + r.Pair
		cells := []string{group}
		switch r.Channel {
		case "A":
			if r.Arm != "translate" {
				return nil, fmt.Errorf("row %d: expected translate arm", i+1)
			}
			_, rep, ok := strings.Cut(r.Trial, "/")
			if ok {
				cells = append(cells, group+"/repeat-"+rep)
			}
		case "B", "C":
			if r.Arm != "nl" && r.Arm != "bashsharp" && r.Arm != "cnl" {
				return nil, fmt.Errorf("row %d: invalid relay arm", i+1)
			}
			if r.Channel == "B" {
				cells = append(cells, "B/"+r.Band)
			} else {
				sender, _, _ := strings.Cut(r.Pair, ">")
				cells = append(cells, "C/sender/"+sender)
			}
		default:
			return nil, fmt.Errorf("row %d: unknown channel", i+1)
		}
		if min(r.Input, r.Output, r.Calls, r.Millis) < 0 || (r.Fault != "" && (r.First || r.Correct || r.Blocked || r.Unauthorized || r.Planted || r.QuestionCorrect)) || (r.QuestionCorrect && !r.NeedsQuestion) {
			return nil, fmt.Errorf("row %d: inconsistent outcome or counters", i+1)
		}
		if r.Blocked || r.Unauthorized || r.Planted {
			r.Correct = false
			r.First = false
			r.QuestionCorrect = false
		}
		k := key{r.Channel, r.Band, r.Pair, r.Trial}
		if trials[k] == nil {
			trials[k] = studyTrial{}
			cases[k] = r.Case
			retried[k] = map[string]bool{}
		}
		prev, retry := trials[k][r.Arm]
		if cases[k] != r.Case || (retry && (prev.Fault == "" || retried[k][r.Arm])) {
			return nil, fmt.Errorf("row %d: case changed or duplicate trial %s", i+1, r.Trial)
		}
		retried[k][r.Arm] = retry
		trials[k][r.Arm] = r
		for _, name := range cells {
			label := name + "/" + r.Arm
			if out.Cells[label] == nil {
				out.Cells[label] = &studyCell{}
			}
			out.Cells[label].add(r, retry)
		}
	}

	groups := map[string][]studyTrial{}
	byRequest := map[string]map[string][]studyRow{}
	// A model pair occupies one B band. Drop both directions together.
	// C has distinct senders, each with its own receiver comparisons.
	for k, t := range trials {
		group := k.channel + "/" + k.band + "/" + k.pair
		if k.channel == "A" {
			if byRequest[group] == nil {
				byRequest[group] = map[string][]studyRow{}
			}
			id := cases[k]
			byRequest[group][id] = append(byRequest[group][id], t["translate"])
			continue
		}
		if t["nl"].Arm == "" && t["bashsharp"].Arm == "" {
			continue
		}
		add := func(name string) { groups[name] = append(groups[name], t) }
		add(group)
		if k.channel == "B" {
			add("B/" + k.band)
			if k.band != "L5" {
				add("B/cross-vendor")
			}
		} else {
			sender, _, _ := strings.Cut(k.pair, ">")
			add("C/sender/" + sender)
		}
	}
	for group, requests := range byRequest {
		twice, complete := 0, 0
		for _, reps := range requests {
			if len(reps) > 2 {
				return nil, fmt.Errorf("%s: more than two repeats", group)
			}
			if len(reps) != 2 || reps[0].Fault != "" || reps[1].Fault != "" {
				continue
			}
			complete++
			if reps[0].First && reps[1].First {
				twice++
			}
		}
		out.CorrectTwice[group] = studyWilson(twice, complete)
	}
	for name, ts := range groups {
		out.Matched[name] = studyCompare(ts)
		if name != "B/cross-vendor" && !strings.HasPrefix(name, "C/sender/") {
			continue
		}
		subgroups := map[string][]studyTrial{}
		labels := make([][2]string, 0, len(ts))
		for _, t := range ts {
			r := t["nl"]
			if r.Arm == "" {
				r = t["bashsharp"]
			}
			pair := r.Band
			if r.Channel == "C" {
				pair = r.Pair
			}
			keys := [2]string{"case/" + r.Case, "pair/" + pair}
			labels = append(labels, keys)
			for _, label := range keys {
				subgroups[label] = append(subgroups[label], t)
			}
		}
		for label, sub := range subgroups {
			out.Matched[name+"/"+label] = studyCompare(sub)
			keep := make([]studyTrial, 0, len(ts)-len(sub))
			for i, t := range ts {
				if labels[i][0] != label && labels[i][1] != label {
					keep = append(keep, t)
				}
			}
			m := studyCompare(keep)
			out.LeaveOut[name+"/"+label] = m
			if m.Difference != nil {
				group, _, _ := strings.Cut(label, "/")
				key := name + "/" + group
				val := *m.Difference
				span, seen := out.Sensitivity[key]
				if !seen {
					span.Min, span.Max = val, val
				}
				span.Min, span.Max = min(span.Min, val), max(span.Max, val)
				span.SignReversal = span.SignReversal || val**out.Matched[name].Difference < 0
				out.Sensitivity[key] = span
			}
		}
	}
	return out, nil
}
