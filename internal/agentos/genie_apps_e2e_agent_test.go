// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
)

// requireNoAgentAbove stops an end-to-end Genie approval test at once when it
// runs below an agent session (story e80b66cf7c36).
//
// Bashy names a process by the session above it, never by a variable: a
// variable can be set to anything, an ancestor process cannot. Below an agent
// the fixture's stand-in owner is that agent too, so its `approve allow` is
// refused, and that refusal is right. TestMain hides the harness from the
// in-process tests; the real bashy processes these tests start do see it. So
// the question is put to the product's own identification, with the
// platform's process lookup, before the first Genie turn: wherever it names a
// session, the test says so and where it can run.
func requireNoAgentAbove(t *testing.T) {
	t.Helper()
	if reason := agentAbove(); reason != "" {
		t.Fatalf("this test runs below an agent session (%s). Bashy names a process by the session above it, "+
			"never by a variable, so here the fixture's stand-in owner is refused as an agent and Genie is not "+
			"owner-genie; those refusals are right. Run it where no agent, service or roster member is above it: "+
			"on a gate lane, or from a person's own terminal.", reason)
	}
}

// agentAboveWalk is the process lookup agentAbove walks with: the platform's,
// saved before TestMain hid the harness from the in-process tests.
var agentAboveWalk = fixtureParentProcess

// agentAbove names the session the product attributes this process to, or ""
// for a plain shell. It asks what the front door asks at every start, as the
// fixture's bashy processes ask it: the same ancestors, and no agent marker in
// the environment. Afterwards the test process is as TestMain left it:
// unrecorded, as in a plain shell.
func agentAbove() string {
	oldWalk, oldDetect := bus.ParentProcess, bus.DetectHarness
	bus.ParentProcess, bus.DetectHarness = agentAboveWalk, noHarnessMarker
	_, session, err := bus.StampAdHocIdentity()
	speaker, _ := bus.CurrentSpeaker()
	bus.ParentProcess = func(int) (int, bool) { return 0, false }
	bus.StampAdHocIdentity()
	bus.ParentProcess, bus.DetectHarness = oldWalk, oldDetect
	switch {
	case err != nil:
		return err.Error()
	case !session:
		return ""
	case speaker.Channel == "service":
		return "the " + speaker.Name + " service is above it"
	case speaker.Channel != "":
		return "an attended " + speaker.Channel + " session is above it"
	default:
		return "the roster member " + speaker.Name + " launched it"
	}
}

// noHarnessMarker is what the front door finds in a fixture process: the
// fixture starts bashy with a clean environment, so no marker is ever there.
func noHarnessMarker() (string, bool) { return "", false }

// withAgentAboveWalk lends agentAbove a process lookup for one test.
func withAgentAboveWalk(t *testing.T, walk func(int) (int, bool)) {
	t.Helper()
	old := agentAboveWalk
	agentAboveWalk = walk
	t.Cleanup(func() { agentAboveWalk = old })
}

// A process with nothing above it is a plain shell: the tests run in full.
func TestAgentAbovePlainShell(t *testing.T) {
	withAgentAboveWalk(t, func(int) (int, bool) { return 0, false })
	if reason := agentAbove(); reason != "" {
		t.Fatalf("a process with no ancestor was named: %q", reason)
	}
	if _, recorded := bus.CurrentSpeaker(); recorded {
		t.Fatal("the probe left a speaker recorded in the test process")
	}
}
