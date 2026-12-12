//go:build linux

package agentos

import (
	"bytes"
	"fmt"
	"os"
)

// outputProcessLookup reads /proc. cmdline is the program's own argv; exe is
// best effort (unreadable for another user's process) and only adds a name.
func outputProcessLookup() func(int) (outputProc, bool) {
	return func(pid int) (outputProc, bool) {
		ppid, ok := inboxParentProcessID(pid)
		if !ok {
			return outputProc{}, false
		}
		raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			return outputProc{}, false
		}
		p := outputProc{ppid: ppid}
		if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
			p.names = append(p.names, exe)
		} else {
			p.names = append(p.names, "")
		}
		for i, arg := range bytes.Split(bytes.TrimRight(raw, "\x00"), []byte{0}) {
			if i == 2 {
				break
			}
			p.names = append(p.names, string(arg))
		}
		return p, true
	}
}
