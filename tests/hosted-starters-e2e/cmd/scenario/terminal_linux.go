// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// onTerminal starts cmd in the foreground of a terminal of its own, as an
// assistant that a person opened. Bashy refuses a wish from an assistant
// without one. Standard input and output stay as the caller set them. The
// caller closes the terminal when cmd has ended.
func onTerminal(cmd *exec.Cmd) (func(), error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	var number, unlock int32
	for request, value := range map[uintptr]*int32{syscall.TIOCSPTLCK: &unlock, syscall.TIOCGPTN: &number} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), request, uintptr(unsafe.Pointer(value))); errno != 0 {
			master.Close()
			return nil, errno
		}
	}
	terminal, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, err
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, terminal)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 2 + len(cmd.ExtraFiles)}
	return func() { terminal.Close(); master.Close() }, nil
}
