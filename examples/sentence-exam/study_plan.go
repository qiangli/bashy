package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/qiangli/bashy/examples/sentence-exam/internal/design"
)

// This fault is created only after replay. Absence of evidence is neither
// evidence of a provider failure nor proof that no charges were incurred.
const unobserved = "no ledger supplied"

type planModel struct {
	Slot, Agent, Binding, Vendor, Version, Unavailable string
}
type frozenPlan struct {
	Channel, Book, TemplateSHA256 string
	Seed                          uint64
	Models                        []planModel
}
type assignmentKey struct{ Pair, Band, Trial, Arm, Case string }

func assignmentOf(r studyRow) assignmentKey {
	return assignmentKey{r.Pair, r.Band, r.Trial, r.Arm, r.Case}
}

type channelPlan struct {
	frozenPlan
	slots     map[string]planModel
	scheduled []studyRow
	index     map[assignmentKey]int
	last      int
}

func resolvePlan(data string, f frozenPlan) (*channelPlan, error) {
	m, err := design.Generate(data, f.Book, f.Seed)
	if err != nil {
		return nil, err
	}
	encoded, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(append(encoded, '\n'))) != f.TemplateSHA256 {
		return nil, errors.New("assignment template digest mismatch")
	}
	p := &channelPlan{frozenPlan: f, slots: map[string]planModel{}, index: map[assignmentKey]int{}, last: -1}
	agents, bindings := map[string]bool{}, map[string]bool{}
	for _, v := range f.Models {
		if v.Slot == "" || p.slots[v.Slot].Slot != "" {
			return nil, errors.New("empty or repeated roster slot")
		}
		if v.Unavailable == "" {
			if v.Agent == "" || v.Agent == "scripted" || strings.ContainsAny(v.Agent, ">/ \t\n") || v.Binding == "" || v.Vendor == "" || v.Version == "" || agents[v.Agent] || bindings[v.Binding] {
				return nil, fmt.Errorf("invalid or duplicate binding for %s", v.Slot)
			}
			agents[v.Agent], bindings[v.Binding] = true, true
		} else if v.Agent != "" || v.Binding != "" || v.Vendor != "" || v.Version != "" {
			return nil, errors.New("unavailable slot has binding metadata")
		}
		p.slots[v.Slot] = v
	}
	used := map[string]bool{}
	for _, b := range m.Blocks {
		if b.Channel != f.Channel {
			continue
		}
		names := strings.Split(b.Pair, ">")
		available := true
		for _, name := range names {
			v, ok := p.slots[name]
			if !ok {
				return nil, fmt.Errorf("unresolved slot %s", name)
			}
			used[name] = true
			available = available && v.Unavailable == ""
		}
		if available && b.Channel == "B" && b.Band != "L5" && strings.EqualFold(p.slots[names[0]].Vendor, p.slots[names[1]].Vendor) {
			return nil, errors.New("same vendor in cross-vendor stratum")
		}
		for _, arm := range b.Arms {
			row := studyRow{Pair: b.Pair, Channel: b.Channel, Band: b.Band, Trial: b.Trial, Case: b.Case, Arm: arm, Fault: unobserved}
			if available {
				for i, name := range names {
					names[i] = p.slots[name].Agent
				}
				key := assignmentOf(row)
				key.Pair = strings.Join(names, ">")
				p.index[key] = len(p.scheduled)
				names = strings.Split(b.Pair, ">")
			}
			p.scheduled = append(p.scheduled, row)
		}
	}
	if len(used) == 0 || len(used) != len(f.Models) {
		return nil, errors.New("unknown channel or extraneous slots")
	}
	return p, nil
}

// Validate file order. Actual dispatch timestamps and provider IDs require
// separate verification against receipts before release.
func (p *channelPlan) check(l pilotLog) error {
	k := assignmentOf(l.Row)
	i, ok := p.index[k]
	if !ok || l.Book != p.Book || l.Row.Channel != p.Channel || i < p.last || l.Row.Fault == unobserved {
		return errors.New("unassigned or out-of-order evidence")
	}
	names := strings.Split(p.scheduled[i].Pair, ">")
	if len(l.Bindings) != len(names) {
		return errors.New("wrong binding count")
	}
	for j, name := range names {
		if p.slots[name].Binding != l.Bindings[j] {
			return errors.New("binding differs from frozen plan")
		}
	}
	for _, turn := range l.Turns {
		slot := names[0]
		if turn.Role == "receiver" {
			slot = names[len(names)-1]
		}
		if turn.ChatModel == "" && turn.Fault == "delegate envelope missing" && turn.Answer == "" && l.Row.Fault != "" {
			continue
		}
		if turn.ChatModel != p.slots[slot].Version {
			return errors.New("provider model differs from frozen plan")
		}
	}
	p.last = i
	return nil
}
func (p *channelPlan) reconcile(rows []studyRow) []studyRow {
	present := make([]bool, len(p.scheduled))
	for i, r := range rows {
		idx := p.index[assignmentOf(r)]
		present[idx] = true
		rows[i].Pair = p.scheduled[idx].Pair
	}
	for i, r := range p.scheduled {
		if !present[i] {
			rows = append(rows, r)
		}
	}
	return rows
}
func plannedReport(data, path, files string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var f frozenPlan
	if err = json.Unmarshal(raw, &f); err != nil {
		return err
	}
	canonical, err := json.MarshalIndent(f, "", "  ")
	if err != nil || !bytes.Equal(append(canonical, '\n'), raw) {
		return errors.New("expected canonical plan JSON with two-space indentation and final newline")
	}
	p, err := resolvePlan(data, f)
	if err != nil {
		return err
	}
	rows, err := replayWithPlan(files, data, p)
	if err != nil {
		return err
	}
	result, err := studyReport(p.reconcile(rows))
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		PlanSHA256 string
		Report     any
	}{fmt.Sprintf("%x", sha256.Sum256(raw)), result})
}
