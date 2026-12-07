// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/bus"
)

func TestLeakIsReportedUpTheChainWithoutTheValue(t *testing.T) {
	if bus.LeakReporter == nil {
		t.Fatal("the board's leak reporter is not wired")
	}
	var specs []ask.NeedSpec
	old := leakRaiseNeed
	t.Cleanup(func() { leakRaiseNeed = old })
	leakRaiseNeed = func(s ask.NeedSpec) (ask.Request, error) { specs = append(specs, s); return ask.Request{}, nil }

	var out bytes.Buffer
	r := bus.LeakReport{Surface: "board", From: "worker-1", To: "", PostID: "post-123", Names: []string{"DEPLOY_TOKEN"}}
	reportLeakToChain(&out, r)
	reportLeakToChain(&out, r)

	if len(specs) != 2 || specs[0].Key != specs[1].Key || specs[0].Key != "leak:worker-1:DEPLOY_TOKEN" {
		t.Fatalf("a repeat must carry the same key so it joins the open alert: %+v", specs)
	}
	s := specs[0]
	if s.Kind != "action" || s.Urgency != "urgent" {
		t.Fatalf("alert kind and urgency = %q, %q", s.Kind, s.Urgency)
	}
	for _, want := range []string{"worker-1", "DEPLOY_TOKEN", "everyone on this host", "rotate"} {
		if !strings.Contains(s.Title, want) {
			t.Errorf("alert title lacks %q: %s", want, s.Title)
		}
	}
	if len(s.Risk) != 0 {
		t.Errorf("the alert must reach the supervisor first, not skip to the person: risk = %v", s.Risk)
	}
	if len(s.Refs) != 1 || s.Refs[0] != "mb:post-123" {
		t.Errorf("refs = %v", s.Refs)
	}
	if !strings.Contains(out.String(), "treated as exposed") || !strings.Contains(out.String(), "Your supervisor has been told") {
		t.Errorf("the sender is not told: %s", out.String())
	}

	// If the alert cannot be raised the sender is given the command to raise it.
	leakRaiseNeed = func(ask.NeedSpec) (ask.Request, error) { return ask.Request{}, errors.New("no chain") }
	out.Reset()
	reportLeakToChain(&out, r)
	if !strings.Contains(out.String(), "bashy approve request --kind action --urgency urgent") {
		t.Errorf("no fallback command when the alert fails: %s", out.String())
	}
}

// A leak on a cross-host send is described as leaving the host, not as a
// board post, and still never carries the value.
func TestReportLeakToChainNamesACrossHostSurface(t *testing.T) {
	var got ask.NeedSpec
	old := leakRaiseNeed
	leakRaiseNeed = func(spec ask.NeedSpec) (ask.Request, error) { got = spec; return ask.Request{}, nil }
	defer func() { leakRaiseNeed = old }()
	var out bytes.Buffer
	reportLeakToChain(&out, bus.LeakReport{Surface: "peer", From: "worker", To: "other@host", Names: []string{"DEPLOY_TOKEN"}})
	for _, want := range []string{"in a peer message to another host", "worker", "DEPLOY_TOKEN", "other@host", "before it was sent", "rotate"} {
		if !strings.Contains(got.Title, want) {
			t.Errorf("title %q lacks %q", got.Title, want)
		}
	}
	if strings.Contains(got.Title, "host board") || len(got.Refs) != 0 {
		t.Errorf("a cross-host leak was described as a board post: %q refs=%v", got.Title, got.Refs)
	}
	if got.Key != "leak:worker:DEPLOY_TOKEN" || got.Urgency != "urgent" {
		t.Errorf("key=%q urgency=%q", got.Key, got.Urgency)
	}
}
