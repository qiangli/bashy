package agentos

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/room"
)

func TestReachableStewardSwitch(t *testing.T) {
	h := newControlHarness(t, "old-agent")
	defer h.stop()
	if err := room.Join(room.Card{ID: "oneshot-1", Nick: "new-agent", Mode: "oneshot", PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	res := h.request(&stewardControlRequest{Action: stewardControlSwitch, Agent: "new-agent"})
	const fix = "bashy chat -i --agent new-agent"
	if res.OK || !strings.Contains(res.Error, fix) {
		t.Fatalf("switch: %+v", res)
	}
	err := startStewardSession(t.Context(), io.Discard, io.Discard, stewardStartOptions{AgentName: "new-agent", Force: true})
	if err == nil || !strings.Contains(err.Error(), fix) {
		t.Fatalf("force: %v", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if old := h.chats["old-agent"]; len(old.said) != 0 || old.quit || len(h.launched) != 1 {
		t.Fatalf("incumbent disturbed, launched %v", h.launched)
	}
}
