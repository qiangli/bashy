// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/qiangli/yoke/pkg/meet"
)

// switchMeetPermanentRole is meet.SwitchPermanentRole for the in-process
// front door: an owner's `@steward switch AGENT` in the steward room or the
// steward's private chat. See stewardSwitchHook for the shared mechanics.
func switchMeetPermanentRole(ctx context.Context, role, agent string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return stewardSwitchHook(ctx, exe, role, agent, validateStewardSwitchAgent, meet.Post)
}

// stewardSwitchHook validates the agent now, so an unknown name is refused in
// the room immediately, then runs `<exe> steward switch AGENT` in the
// background and returns. The switch waits up to minutes for the incumbent's
// handoff note, and meet calls this hook while holding the chat's lock, so it
// must not block. The switch verb posts its own outcome to the steward room on
// success; a failure is posted here so the owner is never left guessing.
func stewardSwitchHook(ctx context.Context, exe, role, agent string,
	validate func(string) (string, error),
	post func(ref, author, text string) (meet.Event, error)) error {
	if role != "steward" {
		return fmt.Errorf("switching the %s role is not supported", role)
	}
	canonical, err := validate(agent)
	if err != nil {
		return err
	}
	replyRoom := meet.SwitchReplyRoom(ctx)
	args := []string{"steward", "switch", canonical}
	if replyRoom != "" {
		args = append(args, "--reply-room", replyRoom)
	}
	go func() {
		out, err := exec.Command(exe, args...).CombinedOutput()
		// The switch verb posts its own outcome, success or failure, to the
		// steward room and the requesting room. Only a switch that could not
		// run at all (no binary, no exec) is reported from here.
		var exitErr *exec.ExitError
		if err == nil || errors.As(err, &exitErr) {
			return
		}
		msg := strings.TrimSpace(string(out))
		if len(msg) > 600 {
			msg = msg[len(msg)-600:]
		}
		ref := "steward"
		if replyRoom != "" {
			ref = replyRoom
		}
		_, _ = post(ref, "steward", fmt.Sprintf("steward switch to %s could not run: %v %s", canonical, err, msg))
	}()
	return nil
}
