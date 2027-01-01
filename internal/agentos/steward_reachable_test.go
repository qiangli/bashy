package agentos

import (
	"os"
	"testing"

	"github.com/qiangli/yoke/pkg/room"
)

func TestReachableStewardSwitch(t *testing.T) {
	for _, first := range []string{"new-agent", "old-agent"} {
		t.Run("from-"+first, func(t *testing.T) {
			h := controlHarnessWithSetup(t, first, func() {
				if err := room.Join(room.Card{ID: "oneshot-1", Member: "new-agent", Mode: "oneshot", PID: os.Getpid()}); err != nil {
					t.Fatal(err)
				}
			})
			if first != "new-agent" {
				res := h.request(&stewardControlRequest{Action: stewardControlSwitch, Agent: "new-agent"})
				if !res.OK || res.Agent != "new-agent" {
					h.stop()
					t.Fatalf("switch: %+v", res)
				}
				h.waitLive("new-agent")
			}
			// The supervisor must deliver a message to the newly opened chat.
			h.stop()
			if c := h.chats["new-agent"]; c == nil || !asked(c) {
				t.Fatal("new steward did not receive the handoff request")
			}
			if _, ok := room.PeekMember("oneshot-1"); !ok {
				t.Fatal("sibling task disappeared")
			}
		})
	}
}
