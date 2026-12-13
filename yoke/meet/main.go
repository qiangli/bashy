// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/bashy/yoke/internal/commswire"
	"github.com/qiangli/bashy/yoke/pkg/chatmark"
	"github.com/qiangli/yoke/pkg/agentlaunch"
	"github.com/qiangli/yoke/pkg/meet"
	// Registers the app-pair store used by external-sender meet dm.
	_ "github.com/qiangli/yoke/pkg/webconsole"
)

// wireMeet connects every host-owned meet seam in one place: permanent role
// and room-secretary activation (steward_meet.go) and the message-board seam
// (mb_seam.go). Keeping the assignments together makes the wiring testable.
func wireMeet() {
	meet.StartPermanentRole = startMeetPermanentRole
	meet.SwitchPermanentRole = switchMeetPermanentRole
	meet.StewardHost = adapterStewardHost{}
	meet.StartRoomSecretary = activateMeetRoomSecretary
	meet.ValidateRoomSecretary = validateMeetRoomSecretary
	meet.Notify = notifyMeetInvitation
	meet.FetchMB = fetchMeetMessageBoardPosts
	meet.PostMB = postMeetMessageBoardPost
	// Shared boards use the remote resolver hook for attendee admission and
	// the shared room relay to deliver posts.
	commswire.WireRemoteResolver()
	commswire.WireSharedRooms()
}

func main() {
	agentlaunch.SetupShell = adapter.SetupShell
	// Multi-participant deliberation session: agentic CLIs + a human take
	// turns; a dedicated notes-only secretary keeps and files the minutes.
	wireMeet()
	cmd := meet.NewMeetCmd()
	chatmark.AddFlag(cmd, "tell")
	os.Exit(adapter.RunCobra(cmd, "bashy meet:", nil))
}
