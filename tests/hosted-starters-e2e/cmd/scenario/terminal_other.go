// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build !linux

package main

import (
	"errors"
	"os/exec"
)

func onTerminal(*exec.Cmd) (func(), error) {
	return nil, errors.New("the scenario runs in the Linux base image; start it with cmd/runner on the gate lane")
}
