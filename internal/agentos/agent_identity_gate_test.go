// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/principal"
)

// nativeSession is a vendor-CLI agent session that declared nothing. sessionID
// is the vendor's session id; empty means the tool exposes none, and (under
// `go test`) no harness process is found above the command either.
func nativeSession(t *testing.T, tool, sessionID string) *bytes.Buffer {
	t.Helper()
	isolateUnifiedInbox(t)
	for _, env := range []string{"BASHY_PRINCIPAL", "BASHY_INSTANCE", "BASHY_INSTANCE_UUID",
		"BASHY_INSTANCE_FAMILY", "BASHY_INSTANCE_LABEL", "BASHY_AGENT", "WEAVE_AGENT",
		"BASHY_AGENT_ID", "WEAVE_CONDUCTOR", "BASHY_SESSION_CLAIM", bus.AdHocIdentityEnv} {
		t.Setenv(env, "")
	}
	priorDetect, priorSession, priorNotice := bus.DetectHarness, bus.CurrentSessionClaim, bus.AdHocNotice
	bus.DetectHarness = func() (string, bool) { return tool, tool != "" }
	bus.CurrentSessionClaim = func(string) string { return sessionID }
	named := &bytes.Buffer{}
	bus.AdHocNotice = named
	t.Cleanup(func() {
		bus.DetectHarness, bus.CurrentSessionClaim, bus.AdHocNotice = priorDetect, priorSession, priorNotice
		// The gate records the harness process-wide; a later test must not
		// run as the agent this one simulated (story 2c0c0c11).
		principal.RecordHarness("")
	})
	return named
}

// A vendor session id alone cannot establish who launched it.
func TestAgentIdentityGateRefusesDetachedVendorSession(t *testing.T) {
	named := nativeSession(t, "claude", "native-session-1")
	var stderr bytes.Buffer
	if code, refused := agentIdentityGate([]string{"claim", "list"}, &stderr); !refused || code == 0 {
		t.Fatal("vendor session id accepted without a harness ancestor")
	}
	if os.Getenv("BASHY_AGENT") != "" || os.Getenv("BASHY_INSTANCE") != "" || named.Len() != 0 {
		t.Fatal("a detached caller received a new identity")
	}
}

func TestAgentIdentityGateRefusesAnUnnamedSessionOnCoordinationVerbs(t *testing.T) {
	nativeSession(t, "gemini", "")
	var stderr bytes.Buffer
	code, refused := agentIdentityGate([]string{"claim", "host:x"}, &stderr)
	if !refused || code == 0 {
		t.Fatalf("an unnamed session ran a coordination verb (refused=%v code=%d)", refused, code)
	}
	for _, want := range []string{"bashy claim:", "agent id is required", "gemini", "terminal", "dispatcher"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("refusal lacks %q:\n%s", want, stderr.String())
		}
	}
	if os.Getenv("BASHY_AGENT") != "" {
		t.Fatalf("a refused session was stamped: BASHY_AGENT=%q", os.Getenv("BASHY_AGENT"))
	}

	for name, argv := range map[string][]string{
		"records nobody": {"commands"},
		"how to fix it":  {"agent", "add", "x"},
		"help":           {"claim", "--help"},
		"not a verb":     {"-c", "echo hi"},
		"a script path":  {"./script.sh"},
	} {
		stderr.Reset()
		if _, refused := agentIdentityGate(argv, &stderr); refused || stderr.Len() != 0 {
			t.Errorf("%s (%v): refused=%v stderr=%q; want it to pass silently", name, argv, refused, stderr.String())
		}
	}

	t.Setenv(bus.AdHocIdentityEnv, "off")
	if _, refused := agentIdentityGate([]string{"claim", "host:x"}, &stderr); !refused {
		t.Fatal("environment disabled process attribution")
	}
	stderr.Reset()
	if _, refused := agentIdentityGate([]string{"claim", "list"}, &stderr); refused || stderr.Len() != 0 {
		t.Fatal("off switch blocked anonymous inspection", &stderr)
	}
	if _, refused := agentIdentityGate([]string{"mb", "post", "x"}, &stderr); !refused {
		t.Fatal("off switch allowed anonymous authorship")
	}
}

// A self-declared agent name cannot override missing ancestry.
func TestAgentIdentityGateRejectsForgedNameAndAllowsHuman(t *testing.T) {
	nativeSession(t, "gemini", "")
	t.Setenv("BASHY_AGENT", "a-name-i-chose")
	var stderr bytes.Buffer
	if _, refused := agentIdentityGate([]string{"claim", "host:x"}, &stderr); !refused || os.Getenv("BASHY_AGENT") != "a-name-i-chose" {
		t.Fatalf("a self-named agent: refused=%v BASHY_AGENT=%q", refused, os.Getenv("BASHY_AGENT"))
	}

	nativeSession(t, "", "")
	if _, refused := agentIdentityGate([]string{"claim", "host:x"}, &stderr); refused || os.Getenv("BASHY_AGENT") != "" || os.Getenv("BASHY_INSTANCE") != "" {
		t.Fatalf("a human: refused=%v BASHY_AGENT=%q", refused, os.Getenv("BASHY_AGENT"))
	}
}

func TestAgentIdentityGateDefersTeamTake(t *testing.T) {
	named := nativeSession(t, "claude", "native-session-1")
	var stderr bytes.Buffer
	for _, args := range [][]string{{"team", "take", "assistant"}, {"team", "--json", "take", "assistant"}} {
		if _, refused := agentIdentityGate(args, &stderr); refused || named.Len() != 0 || os.Getenv("BASHY_INSTANCE") != "" {
			t.Fatalf("%v must leave identity to the attended check: %s %s", args, named, &stderr)
		}
	}
	if _, refused := agentIdentityGate([]string{"team", "chain"}, &stderr); refused || os.Getenv("BASHY_INSTANCE") != "" {
		t.Fatalf("team chain created a synthetic instance: %s", &stderr)
	}
}

func TestAgentIdentityGateAppliesDuringAdapterDispatch(t *testing.T) {
	for _, mode := range []string{adapterExecEnv, adapterInprocEnv} {
		t.Run(mode, func(t *testing.T) {
			nativeSession(t, "claude", "detached")
			t.Setenv(mode, "1")
			oldArgs := os.Args
			os.Args = []string{"bashy", "meet", "list"}
			oldObserve := frontDoorObserving.Swap(true)
			defer func() {
				os.Args = oldArgs
				frontDoorObserving.Store(oldObserve)
				if v := recover(); v != frontDoorExit(2) {
					t.Fatalf("expected identity refusal, got %v", v)
				}
			}()
			dispatch()
		})
	}
}
