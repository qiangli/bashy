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

func (adapterStewardHost) Start(ctx context.Context, agent, _ string) (string, error) {
	exe, err := meetBashyExe()
	if err != nil {
		return "", err
	}
	args := []string{"steward", "window", "start"}
	if strings.TrimSpace(agent) != "" {
		args = append(args, agent)
	}
	out, err := exec.CommandContext(ctx, exe, args...).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", msg)
	}
	return msg, nil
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
