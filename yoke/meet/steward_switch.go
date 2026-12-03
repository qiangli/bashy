// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/qiangli/yoke/pkg/meet"
)

// switchMeetPermanentRole is meet.SwitchPermanentRole for the standalone meet
// adapter: an owner's `@steward switch AGENT` in the steward room or the
// steward's private chat. It mirrors bashy's in-process hook
// (internal/agentos/steward_switch_hook.go): validate now, then run
// `bashy steward switch AGENT` in the background, because the switch waits for
// the incumbent's handoff note and meet calls this while holding a lock.
func switchMeetPermanentRole(ctx context.Context, role, agent string) error {
	if role != "steward" {
		return fmt.Errorf("switching the %s role is not supported", role)
	}
	// Same resolution as `steward start --agent`: a full agent name, or a bare
	// tool name ("codex") meaning that tool's best operable agent.
	sel, err := selectStewardAgent(strings.TrimSpace(agent), "", 0)
	if err != nil {
		return fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "steward start: "))
	}
	canonical := strings.TrimSpace(sel.Chosen.Name)
	if canonical == "" {
		canonical = strings.TrimSpace(agent)
	}
	exe, err := meetBashyExe()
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
		// The switch verb posts its own outcome and says so on stderr; anything
		// else (no binary, or a bashy that died before posting) is reported here.
		if err == nil || strings.Contains(string(out), "steward switch: outcome posted") {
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
		_, _ = meet.Post(ref, "steward", fmt.Sprintf("steward switch to %s failed: %v %s", canonical, err, msg))
	}()
	return nil
}

// meetBashyExe finds the bashy front door that dispatched this adapter.
func meetBashyExe() (string, error) {
	for _, k := range []string{"BASHY_SELF", "BASHY_ADAPTER_SELF", "BASHY_EXE"} {
		if p := strings.TrimSpace(os.Getenv(k)); p != "" {
			return p, nil
		}
	}
	return exec.LookPath("bashy")
}
