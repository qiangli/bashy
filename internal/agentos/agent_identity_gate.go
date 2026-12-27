// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
)

// The front door records a message speaker from a dispatcher launch or
// attended harness. This cannot confirm a person-only decision. A detached
// assistant receives guidance before a coordination verb records a name.

// agentIDRequiredVerbs are the coordination verbs: what they write names who
// did it, so an agent session nobody can name may not run them. Everything
// else runs unnamed as before — including `agent`, `instance`, `skill` and
// `commands`, which are how such a session learns to name itself.
var agentIDRequiredVerbs = map[string]bool{
	"mb": true, "messages": true, "inbox": true, "notify": true, "meet": true,
	"claim": true, "sprint": true, "todo": true, "issue": true, "weave": true,
	"handoff": true, "resume": true, "delegate": true, "coach": true,
	"foreman": true, "supervise": true, "ask": true, "bus": true, "feed": true,
	"herald": true, "activity": true,
}

// agentIdentityGate is the step. It returns the exit code to stop with and
// whether to stop.
func agentIdentityGate(argv []string, stderr io.Writer) (code int, refused bool) {
	if len(argv) == 0 || !isFrontDoorInvocation(argv[0]) {
		return 0, false
	}
	// The same two seams wireMessageBoard connects; a verb that never wires
	// the board still has to answer "which harness, which session".
	if bus.DetectHarness == nil {
		bus.DetectHarness = fleet.DetectTool
	}
	if bus.CurrentSessionClaim == nil {
		bus.CurrentSessionClaim = currentAgentSession
	}
	// team take must check attendance before opening an instance. An early
	// stamp would also make a native vendor session look launcher-owned.
	if argv[0] == "team" {
		for _, arg := range argv[1:] {
			if arg == "--json" || strings.HasPrefix(arg, "--json=") {
				continue
			}
			if arg == "take" {
				return 0, false
			}
			break
		}
	}
	_, _, err := bus.StampAdHocIdentity()
	if err == nil || !errors.Is(err, bus.ErrAgentIDRequired) {
		return 0, false
	}
	if !agentIDRequiredVerbs[argv[0]] || asksForHelp(argv[1:]) {
		return 0, false
	}
	// The legacy opt-out permits anonymous inspection. Still resolve the
	// caller above, and never let the switch authorize a claim or a post.
	if len(argv) == 2 && argv[0] == "claim" && argv[1] == "list" &&
		strings.EqualFold(strings.TrimSpace(os.Getenv(bus.AdHocIdentityEnv)), "off") {
		return 0, false
	}
	// A worker inside its vendor's sandbox cannot reach its launcher. Its launch
	// record still shows that it is an agent of this host, which is all that a
	// claim needs: it is advice to the others and grants nothing.
	if argv[0] == "claim" {
		if _, launched := bus.LaunchedOutOfReach(); launched {
			return 0, false
		}
	}
	fmt.Fprintf(stderr, "bashy %s: %v\n%s\n", argv[0], err, bus.AgentIDGuidance())
	return 2, true
}

// asksForHelp reports a request for a verb's help, which is never refused: it
// is how a caller learns what the verb needs.
func asksForHelp(args []string) bool {
	for _, a := range args {
		switch a {
		case "--help", "-h", "help":
			return true
		case "--":
			return false
		}
	}
	return false
}
