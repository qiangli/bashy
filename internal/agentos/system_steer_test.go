// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/room"
)

// The steward duty and the remote worker run in a service, which can prove no
// caller. Their own steers still reach the session; any other steer does not.
func TestServiceSteersWithoutCaller(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/somebody") // never the person, wherever this runs
	sock := filepath.Join(t.TempDir(), "sock")
	card := room.Card{ID: "seat-1", Tool: "claude", Mode: "interactive", PID: os.Getpid(), CtlSock: sock}
	if err := room.Join(card); err != nil {
		t.Fatal(err)
	}
	typed := func(text string) bool { b, _ := os.ReadFile(sock); return strings.Contains(string(b), text) }
	reset := func() {
		if err := os.WriteFile(sock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reset()
	if _, err := chat.Steer("seat-1", "steward", "claimed"); err == nil || typed("claimed") {
		t.Fatalf("control: an unproven caller steered: %v", err)
	}
	reset()
	if err := steerSupervised("seat-1", "the brief"); err != nil || !typed("the brief") {
		t.Fatalf("the steward duty does not reach its seat: %v", err)
	}
	reset()
	if _, err := steerRemoteWorker(card, "remote-owner", "go on"); err != nil || !typed("go on") {
		t.Fatalf("the remote owner does not reach the run: %v", err)
	}
}
