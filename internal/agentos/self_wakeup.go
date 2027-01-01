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

// The lines are for a person who is not technical. They never ask the person
// to type a command: each says what an agent will do, with the command in
// brackets for that agent.
func selfInstallWakeup(parent context.Context, target string, fresh bool, out io.Writer) {
	if wakeupDays() == 0 {
		return
	}
	if !fresh {
		if note, _ := wakeupDueNote(target); note == "" {
			return
		}
	}
	script := materializeEmbeddedAdapter("bundled/wakeup/wakeup.bsh")
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, target, "--bashsharp", scriptArg(script), "--json")
	cmd.Env = os.Environ()
	for _, key := range []string{"BASH_ENV", "ENV", "WAKEUP_HOME", "BASHY_WAKEUP_TOOL_KEY"} {
		cmd.Env = stripEnvKey(cmd.Env, key)
	}
	cmd.Env = append(cmd.Env, "WAKEUP_BASHY_BIN="+target, stewardCheckEnv+"=1")
	cmd.SysProcAttr = ownProcessGroupAttr()
	cmd.Cancel = func() error { return killProcessGroup(cmd.Process) }
	cmd.WaitDelay = 100 * time.Millisecond
	data, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintln(out, "Checking your agent tools took too long. Your next agent session will check again.")
		return
	}
	if err != nil {
		fmt.Fprintln(out, "The tool check could not finish. Your next agent session will check again.")
		return
	}
	var survey struct {
		maintenanceSurvey
		Next string `json:"next_step"`
	}
	if json.Unmarshal(data, &survey) != nil || survey.Schema != "bashy-wakeup-v1" || len(survey.Rows) == 0 {
		fmt.Fprintln(out, "The tool check returned an unreadable report. Your next agent session will check again.")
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
		next = "Your agent will offer to connect them (bashy wakeup --apply). You only answer yes or no."
	case "bashy self install":
		next = "New terminals do not find bashy yet. Your agent can fix that (bashy self install)."
	case "bashy kb show get-a-free-ai-agent-with-bashy-no-account-no-key":
		next = "No agent tool was found. bashy has a free one; any agent can set it up (" + survey.Next + ")."
	}
	fmt.Fprintf(out, "Agent tools found: %d\nStill to connect: %d\n%s\n", found, pending, next)
}
