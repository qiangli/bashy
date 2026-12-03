// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/meet"
)

func fakeStewardTerminal(t *testing.T) *[][]string {
	t.Helper()
	var opened [][]string
	old := openStewardTerminal
	openStewardTerminal = func(exe string, args []string) error {
		opened = append(opened, append([]string{exe}, args...))
		return nil
	}
	t.Cleanup(func() { openStewardTerminal = old })
	return &opened
}

// Start with no steward running opens a terminal for the attended seat claim,
// on the resolved agent; the web window never takes the seat itself.
func TestStewardWindowStartOpensAttendedTerminal(t *testing.T) {
	hermeticStewardEnv(t)
	isolatedStewardFleet(t)
	opened := fakeStewardTerminal(t)

	msg, err := stewardWindowStart("/bin/bashy", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 {
		t.Fatalf("terminals opened = %d, want 1", len(*opened))
	}
	argv := strings.Join((*opened)[0], " ")
	if !strings.HasPrefix(argv, "/bin/bashy steward window attend --agent codex") {
		t.Fatalf("terminal runs %q, want steward window attend on a codex agent", argv)
	}
	if !strings.Contains(msg, "type the epoch") {
		t.Fatalf("message = %q, want it to tell the person what to do", msg)
	}
}

func TestStewardWindowStartRefusesUnknownAgent(t *testing.T) {
	hermeticStewardEnv(t)
	isolatedStewardFleet(t)
	opened := fakeStewardTerminal(t)
	if _, err := stewardWindowStart("/bin/bashy", "no-such-agent-xyz"); err == nil {
		t.Fatal("unknown agent accepted")
	}
	if len(*opened) != 0 {
		t.Fatalf("a terminal opened for an unknown agent: %v", *opened)
	}
}

// A running steward is left alone: Start says so and opens nothing.
func TestStewardWindowStartLeavesARunningStewardAlone(t *testing.T) {
	hermeticStewardEnv(t)
	isolatedStewardFleet(t)
	opened := fakeStewardTerminal(t)
	if err := saveStewardSession(&stewardSession{Agent: "codex-running", SupervisorPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	msg, err := stewardWindowStart("/bin/bashy", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 0 || !strings.Contains(msg, "already running on codex-running") {
		t.Fatalf("opened=%v msg=%q, want no terminal and an already-running message", *opened, msg)
	}
}

func TestStewardWindowStatusListsAgentsAndRunningAgent(t *testing.T) {
	hermeticStewardEnv(t)
	isolatedStewardFleet(t)
	if err := saveStewardSession(&stewardSession{Agent: "codex-running", SupervisorPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	st := stewardWindowStatus()
	if !st.Running || st.Agent != "codex-running" {
		t.Fatalf("status = %+v, want running on codex-running", st)
	}
	if len(st.Agents) == 0 {
		t.Fatalf("status lists no selectable agents: %+v", st)
	}
	seen := map[string]string{}
	for _, a := range st.Agents {
		key := a.Tool + ":" + a.Model
		if prev, dup := seen[key]; dup {
			t.Fatalf("%s and %s are both listed for %s; the window lists one agent per tool and model", prev, a.Name, key)
		}
		seen[key] = a.Name
	}
}

// The stop posts its outcome to the owner's chat, whatever happened.
func TestStewardWindowStopPostsOutcome(t *testing.T) {
	hermeticStewardEnv(t)
	var posts []string
	old := switchPostToStewardRoom
	switchPostToStewardRoom = func(room, text string) error {
		posts = append(posts, room+": "+text)
		return nil
	}
	t.Cleanup(func() { switchPostToStewardRoom = old })
	var errBuf bytes.Buffer
	_ = runStewardWindowStop("dm-room", &errBuf)
	if len(posts) != 1 || !strings.HasPrefix(posts[0], "dm-room: ") {
		t.Fatalf("posts = %q, want one outcome in dm-room", posts)
	}
}

func TestWireMeetInstallsStewardHost(t *testing.T) {
	old := meet.StewardHost
	t.Cleanup(func() { meet.StewardHost = old })
	meet.StewardHost = nil
	wireMeet()
	if meet.StewardHost == nil {
		t.Fatal("the bashy front door does not install meet.StewardHost")
	}
}
