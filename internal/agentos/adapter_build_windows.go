// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// adapterBuildDetach gives the build a console of its own without a window,
// so it outlives the caller's console and shows nothing.
func adapterBuildDetach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
}
