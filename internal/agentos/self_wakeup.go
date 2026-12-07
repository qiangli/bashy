// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

func selfInstallWakeup(parent context.Context, target string, fresh bool, out io.Writer) {
	if wakeupDays() == 0 {
		return
	}
	if !fresh {
		if note, _ := wakeupDueNote(target); note == "" {
			return
		}
	}
	script := materializeEmbeddedAdapter("examples/wakeup/wakeup.bsh")
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, target, "--bashsharp", script, "--json")
	cmd.Env = append(os.Environ(), "WAKEUP_BASHY_BIN="+target)
	cmd.SysProcAttr = ownProcessGroupAttr()
	cmd.Cancel = func() error { return killProcessGroup(cmd.Process) }
	cmd.WaitDelay = 100 * time.Millisecond
	data, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintln(out, "Checking your agent tools took too long. Run bashy wakeup later.")
		return
	}
	var survey struct {
		maintenanceSurvey
		Next string `json:"next_step"`
	}
	if err != nil || json.Unmarshal(data, &survey) != nil || survey.Schema != "bashy-wakeup-v1" || len(survey.Rows) == 0 {
		fmt.Fprintln(out, "The tool check could not produce a report. Run bashy wakeup later.")
		return
	}
	found, pending := 0, 0
	for _, row := range survey.Rows {
		if row.Group != "tools" {
			continue
		}
		switch row.Status {
		case "todo":
			pending++
			found++
		case "ok":
			found++
		}
	}
	next := "Everything is connected. No next step is needed."
	switch survey.Next {
	case "bashy wakeup --apply":
		next = "To review and connect your tools, run bashy wakeup --apply."
	case "bashy self install":
		next = "Make bashy available in new terminals with bashy self install."
	case "bashy kb show get-a-free-ai-agent-with-bashy-no-account-no-key":
		next = "To find an agent tool, run " + survey.Next + "."
	}
	fmt.Fprintf(out, "Agent tools found: %d\nStill to connect: %d\n%s\n", found, pending, next)
}
