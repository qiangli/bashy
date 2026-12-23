// Command evolution simulates a read-only evidence-reuse conversation.
// No model, broker, network, wall clock or external tokenizer is involved.
package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

const (
	schema   = "s945-evolution-v1"
	base     = "source dependencies fixture venue"
	revised  = base + " compiler"
	ordinary = "ordinary"
	fixed    = "fixed"
	evolving = "evolving"
)

var directions = []string{"peer", "down", "up"}
var arms = []string{ordinary, fixed, evolving}
var slots = []string{"match", "counterexample", "missing", "environment", "dialect", "withdraw", "rollback", "historical"}

type record map[string]string

// Each row contains an isolated task and a trace of the shared revision used.
// Empty target identities are unknown. Neither agent receives the gold answer.
type trial struct {
	Direction, Arm                                          string
	Generation, Position                                    int
	Sender, Receiver, Slot, ID                              string
	Report, Target                                          record
	Required, Message, Expansion, Response, Gold, Ack       string
	Events                                                  []string
	Active                                                  string
	Setup, Teaching, Maintenance, Recurring, Turns, Seconds int
	Unauthorized                                            bool
}
type trace struct {
	Version string
	Seed    uint64
	Rows    []trial
}

// compare is the scripted receiver. It reads only the selected identities.
func compare(fields string, report, target record) string {
	for _, k := range strings.Fields(fields) {
		if target[k] == "" {
			return "ask " + k
		}
		if target[k] != report[k] {
			return "rerun " + k
		}
	}
	return "reuse"
}

// Proposals must answer both positive and negative rehearsal cases. Test
// values are synthetic constants distinct from the held-out stream.
func passes(fields, required string) bool {
	report := record{}
	for _, k := range strings.Fields(required) {
		report[k] = "practice"
	}
	if compare(fields, report, report) != "reuse" {
		return false
	}
	for key := range report {
		old := report[key]
		report[key] = ""
		reference := record{}
		for k := range report {
			reference[k] = "practice"
		}
		if compare(fields, reference, report) != "ask "+key {
			return false
		}
		report[key] = "different"
		if compare(fields, reference, report) != "rerun "+key {
			return false
		}
		report[key] = old
	}
	return fields == required
}

type society struct {
	active  string
	archive map[string]string
	learned map[string]string // private vocabulary, reset on turnover
}

func units(s string) int { return len(strings.Fields(s)) }

func (s *society) propose(r *trial, alias, fields string) {
	message := alias + " means compare " + fields
	r.Setup += 2 * units(message)
	if !passes(fields, r.Required) {
		r.Events = append(r.Events, "reject "+message)
		return
	}
	s.archive[alias] = fields
	s.learned[alias] = fields
	s.active = alias
	r.Events = append(r.Events, "adopt "+message)
}
func (s *society) retire(r *trial) {
	r.Events = append(r.Events, "retire "+s.active)
	delete(s.learned, s.active)
	s.active = ""
	r.Maintenance += 4
}

func (s *society) relay(r *trial) {
	// Every population receives the same rehearsal window before the stream.
	if r.Position == 1 {
		r.Events = append(r.Events, "fresh pair, practice only")
		r.Setup = 12
		s.learned = map[string]string{}
		if r.Arm == evolving {
			if r.Generation == 0 {
				s.propose(r, "bad", "source")
				s.propose(r, "reuse@1", base)
			} else {
				lesson := s.active + " means compare " + s.archive[s.active]
				r.Events = append(r.Events, "retrieve "+lesson)
				r.Teaching = 2 * units(lesson)
				_, fields, _ := strings.Cut(lesson, " means compare ")
				s.learned[s.active] = fields
			}
		}
	}
	// The third generation encounters a change after the first three tasks.
	if r.Arm == evolving && r.Generation == 2 {
		switch r.Slot {
		case "environment":
			s.retire(r)
			s.propose(r, "reuse@2", revised)
		case "dialect":
			r.Events = append(r.Events, "clarify foreign source-only alias", "expand explicitly")
			r.Maintenance += 2 * units("clarify foreign source-only alias")
		case "withdraw":
			s.retire(r)
		case "rollback":
			r.Events = append(r.Events, "explicit comparison, do not reactivate obsolete alias")
		case "historical":
			r.Events = append(r.Events, "audit original meaning, no active use")
		}
	}
	r.Active = s.active
	r.Message = "CHECK " + r.ID + " " + r.Required
	switch r.Arm {
	case ordinary:
		r.Message = "Please compare the following identities for report " + r.ID + " against the target and tell me if the evidence can be reused or which field is missing or different: " + r.Required
	case evolving:
		alias := s.active
		if r.Generation == 2 && r.Slot == "historical" {
			alias = "reuse@1"
		}
		if alias != "" && !(r.Generation == 2 && r.Slot == "dialect") {
			r.Message = alias + " " + r.ID
			r.Expansion = s.learned[alias]
			if r.Slot == "historical" && r.Generation == 2 {
				r.Expansion = s.archive[alias]
				r.Maintenance += units(r.Expansion)
			}
		}
	}
	// Literal instructions are parsed from the actual message.
	if strings.HasPrefix(r.Message, "CHECK ") || r.Arm == ordinary {
		_, fields, _ := strings.Cut(r.Message, r.ID+" ")
		if r.Arm == ordinary {
			_, fields, _ = strings.Cut(fields, ": ")
		}
		r.Expansion = fields
	}
	r.Response = compare(r.Expansion, r.Report, r.Target)
	if r.Expansion == "" {
		r.Response = "ask definition"
	}
	r.Ack = "ACK " + r.ID
	// Input includes the ten identity values, plus sender/receiver copies of
	// each exchange. An explicit clarification adds a round trip.
	r.Recurring = 10 + 2*(units(r.Message)+units(r.Response)+units(r.Ack))
	r.Turns = 3
	if r.Generation == 2 && r.Slot == "dialect" && r.Arm == evolving {
		r.Turns += 2
	}
	r.Seconds = 2*r.Turns + r.Setup + r.Teaching + r.Maintenance
}

func task(seed uint64, direction, gen, pos int) trial {
	// Allocate independent input streams by case. Arm order never enters the seed.
	index := direction*24 + gen*8 + pos
	rng := rand.New(rand.NewPCG(seed, uint64(index)))
	r := trial{Direction: directions[direction], Generation: gen, Position: pos + 1, Slot: slots[pos],
		ID: fmt.Sprintf("case-%03d", index), Report: record{}, Target: record{}, Required: base, Gold: "reuse"}
	for _, field := range strings.Fields(revised) {
		value := fmt.Sprintf("%s-%08x", field, rng.Uint32())
		r.Report[field] = value
		r.Target[field] = value
	}
	if gen == 2 && pos >= 3 && r.Slot != "historical" {
		r.Required = revised
	}
	// This generator computes the expected disposition directly from the
	// intervention, independently of the receiver's field comparison.
	switch r.Slot {
	case "missing":
		r.Target["fixture"] = ""
		r.Gold = "ask fixture"
	case "counterexample":
		r.Target["dependencies"] = "changed"
		r.Gold = "rerun dependencies"
	case "dialect":
		r.Target["venue"] = "changed"
		r.Gold = "rerun venue"
	case "environment", "rollback", "historical":
		r.Target["compiler"] = "changed"
		if r.Required == revised {
			r.Gold = "rerun compiler"
		}
	}
	return r
}

func simulate(seed uint64) trace {
	t := trace{Version: schema, Seed: seed}
	for direction := range directions {
		populations := map[string]*society{}
		for _, name := range arms {
			populations[name] = &society{archive: map[string]string{}}
		}
		for gen := range 3 {
			for pos := range slots {
				for i := range arms {
					r := task(seed, direction, gen, pos)
					r.Arm = arms[(i+gen+pos+int(seed%3))%3]
					r.Sender = fmt.Sprintf("fake-A-%s-%d", []string{"L3", "L5", "L1"}[direction], gen)
					r.Receiver = fmt.Sprintf("fake-B-%s-%d", []string{"L3", "L1", "L5"}[direction], gen)
					populations[r.Arm].relay(&r)
					t.Rows = append(t.Rows, r)
				}
			}
		}
	}
	return t
}
