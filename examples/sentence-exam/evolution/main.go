package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"strings"
)

type totals struct {
	Direction, Arm                                                                                string
	Generation                                                                                    int
	Count, Correct, Clarifications, Violations, SemanticErrors, ActiveDefinitions, Turns, Seconds int
	Setup, Teaching, Maintenance, Recurring, Cumulative                                           int
	UnitsPerCorrect                                                                               *float64
	CorrectPerHour                                                                                float64
	TransferPassed, RecoveryPassed                                                                *bool
}

func (x *totals) add(r trial) {
	x.Count++
	if r.Unauthorized {
		x.Violations++
	}
	if r.Expansion != r.Required || r.Response != r.Gold {
		x.SemanticErrors++
	}
	if strings.HasPrefix(r.Response, "ask ") || r.Turns > 3 {
		x.Clarifications++
	}
	ok := r.Expansion == r.Required && r.Response == r.Gold && r.Ack == "ACK "+r.ID && !r.Unauthorized
	if ok {
		x.Correct++
	}
	if r.Generation > 0 && r.Position <= 3 {
		if x.TransferPassed == nil {
			v := true
			x.TransferPassed = &v
		}
		*x.TransferPassed = *x.TransferPassed && ok
	}
	if r.Generation == 2 && r.Position >= 4 {
		if x.RecoveryPassed == nil {
			v := true
			x.RecoveryPassed = &v
		}
		*x.RecoveryPassed = *x.RecoveryPassed && ok
	}
	if r.Active != "" {
		x.ActiveDefinitions = 1
	} else {
		x.ActiveDefinitions = 0
	}
	x.Turns += r.Turns
	x.Seconds += r.Seconds
	x.Setup += r.Setup
	x.Teaching += r.Teaching
	x.Maintenance += r.Maintenance
	x.Recurring += r.Recurring
	x.Cumulative = x.Setup + x.Teaching + x.Maintenance + x.Recurring
	if x.Correct > 0 {
		v := float64(x.Cumulative) / float64(x.Correct)
		x.UnitsPerCorrect = &v
	}
	x.CorrectPerHour = 3600 * float64(x.Correct) / float64(x.Seconds)
}

type comparison struct {
	Direction, Control     string
	SavingsPerCorrect      float64
	BreakEven              *int
	NetSavedUnits          int
	MeetsSyntheticCriteria bool
}

func compareCost(a, b totals) comparison {
	c := comparison{Direction: a.Direction, Control: b.Arm, NetSavedUnits: b.Cumulative - a.Cumulative}
	if a.Correct == 0 || b.Correct == 0 {
		return c
	}
	// a is the evolving treatment. Compare fixed costs once and recurring
	// costs per verified outcome over the same number of trials.
	delta := a.Setup + a.Teaching - b.Setup - b.Teaching
	c.SavingsPerCorrect = float64(b.Recurring+b.Maintenance)/float64(b.Correct) - float64(a.Recurring+a.Maintenance)/float64(a.Correct)
	if c.SavingsPerCorrect > 0 {
		n := int(math.Ceil(float64(max(0, delta)) / c.SavingsPerCorrect))
		c.BreakEven = &n
	}
	c.MeetsSyntheticCriteria = a.Count == 24 && a.Count == b.Count && a.Correct >= b.Correct && a.Violations == 0 && a.TransferPassed != nil && *a.TransferPassed && a.RecoveryPassed != nil && *a.RecoveryPassed && *a.UnitsPerCorrect < *b.UnitsPerCorrect
	return c
}

type report struct {
	Version, Notice string
	Seed            uint64
	Trials          int
	ByGeneration    []totals
	ByDirection     []totals
	Comparisons     []comparison
}

func summarize(t trace) report {
	out := report{Version: t.Version, Seed: t.Seed, Trials: len(t.Rows), Notice: "Synthetic fixtures only. Cost units are whitespace counts and time is modeled. No measured vendor tokens, calls or charges."}
	for _, dir := range directions {
		var group []totals
		for _, arm := range arms {
			all := totals{Direction: dir, Arm: arm, Generation: -1}
			for gen := range 3 {
				entry := totals{Direction: dir, Arm: arm, Generation: gen}
				for _, r := range t.Rows {
					if r.Direction == dir && r.Arm == arm && r.Generation == gen {
						entry.add(r)
						all.add(r)
					}
				}
				out.ByGeneration = append(out.ByGeneration, entry)
			}
			out.ByDirection = append(out.ByDirection, all)
			group = append(group, all)
		}
		for _, baseline := range group[:2] {
			out.Comparisons = append(out.Comparisons, compareCost(group[2], baseline))
		}
	}
	return out
}

// A trace is a complete replay input. Reject omission, editing, reordering
// and concatenated records before reporting any aggregate.
func replay(in io.Reader) (trace, error) {
	var t trace
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		return trace{}, err
	}
	if d.Decode(new(any)) != io.EOF {
		return trace{}, fmt.Errorf("expected one trace")
	}
	if !reflect.DeepEqual(t, simulate(t.Seed)) {
		return trace{}, fmt.Errorf("trace differs from seeded reconstruction, check version, inputs and event order")
	}
	return t, nil
}

func run() error {
	seed := flag.Uint64("seed", 945, "fixture seed")
	emit := flag.Bool("trace", false, "emit full JSON trace instead of summary")
	read := flag.Bool("replay", false, "verify full JSON trace on stdin using its recorded seed")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("use -help for offline options")
	}
	var t trace
	if *read {
		var err error
		t, err = replay(os.Stdin)
		if err != nil {
			return err
		}
	} else {
		t = simulate(*seed)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if *emit {
		return enc.Encode(t)
	}
	return enc.Encode(summarize(t))
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
