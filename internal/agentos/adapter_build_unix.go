// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build !windows

package agentos

import "os/exec"

func adapterBuildDetach(cmd *exec.Cmd) { stewardDetach(cmd) }
