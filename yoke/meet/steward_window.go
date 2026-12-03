// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/qiangli/yoke/pkg/meet"
)

// adapterStewardHost is meet.StewardHost for the standalone meet adapter: the
// Steward window's status, start and stop. It mirrors bashy's in-process host
// (internal/agentos/steward_window.go) by running the same hidden
// `bashy steward window` verbs.
type adapterStewardHost struct{}

func (adapterStewardHost) run(ctx context.Context, args ...string) ([]byte, error) {
	exe, err := meetBashyExe()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, exe, append([]string{"steward", "window"}, args...)...).Output()
}

func (h adapterStewardHost) Status(ctx context.Context) (meet.StewardStatus, error) {
	var st meet.StewardStatus
	out, err := h.run(ctx, "status")
	if err != nil {
		return st, fmt.Errorf("steward status: %w", err)
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return st, fmt.Errorf("steward status: %w", err)
	}
	return st, nil
}

// Start validates at once (so a wrong epoch is reported in the app), then
// takes the seat and starts the steward in the background; no terminal. The
// outcome is posted to replyRoom.
func (adapterStewardHost) Start(ctx context.Context, req meet.StewardStartRequest, replyRoom string) (string, error) {
	exe, err := meetBashyExe()
	if err != nil {
		return "", err
	}
	agent := req.Agent
	args := []string{"steward", "window", "start", "--confirm", req.Confirm}
	if req.Auto {
		args = append(args, "--auto")
	}
	if strings.TrimSpace(agent) != "" {
		args = append(args, agent)
	}
	out, err := exec.CommandContext(ctx, exe, append(args, "--check")...).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		if msg == "" {
			msg = err.Error()
		}
		// The last line is the refusal; earlier lines are logs.
		lines := strings.Split(msg, "\n")
		line := strings.TrimSpace(lines[len(lines)-1])
		for _, p := range []string{"Error: ", "bashy steward: ", "steward: "} {
			line = strings.TrimPrefix(line, p)
		}
		return "", fmt.Errorf("%s", line)
	}
	if msg != "" {
		return msg, nil // already running
	}
	if replyRoom != "" {
		args = append(args, "--reply-room", replyRoom)
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go func() { _ = cmd.Wait() }()
	return "starting the steward: taking the seat and launching the agent; the outcome will be posted in this chat", nil
}

func (adapterStewardHost) Stop(_ context.Context, replyRoom string) (string, error) {
	exe, err := meetBashyExe()
	if err != nil {
		return "", err
	}
	args := []string{"steward", "window", "stop"}
	if replyRoom != "" {
		args = append(args, "--reply-room", replyRoom)
	}
	// The stop waits minutes for the handoff note and posts its own outcome.
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go func() { _ = cmd.Wait() }()
	return "stopping: the steward is writing its handoff note; the outcome will be posted in this chat", nil
}
