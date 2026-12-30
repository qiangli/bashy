//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// Wait for data or EOF without stealing a byte from the shell. A live
// writer can be slow. A closed writer can still have buffered commands.
func emptyPipe(in *os.File) bool {
	fd := int(in.Fd())
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		_, err := unix.Poll(poll, -1)
		if err == unix.EINTR {
			continue
		}
		if err != nil || poll[0].Revents&unix.POLLHUP == 0 {
			return false
		}
		if runtime.GOOS == "linux" {
			return poll[0].Revents&unix.POLLIN == 0
		}
		// BSD reports a readable descriptor even on an empty hangup.
		const fionread = 0x4004667f
		n, err := unix.IoctlGetInt(fd, fionread)
		return err == nil && n == 0
	}
}
