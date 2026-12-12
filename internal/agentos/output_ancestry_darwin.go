//go:build darwin

package agentos

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// outputProcessLookup reads kern.proc.pid for the parent and kern.procargs2
// for the executable path and argv. procargs2 is refused for another user's
// process; that process is then unreadable and the walk proves nothing.
func outputProcessLookup() func(int) (outputProc, bool) {
	return func(pid int) (outputProc, bool) {
		ppid, ok := inboxParentProcessID(pid)
		if !ok {
			return outputProc{}, false
		}
		raw, err := unix.SysctlRaw("kern.procargs2", pid)
		if err != nil || len(raw) < 4 {
			return outputProc{}, false
		}
		// int32 argc, the executable path, NUL padding, then argc strings.
		argc := int(binary.LittleEndian.Uint32(raw[:4]))
		rest := raw[4:]
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			return outputProc{}, false
		}
		p := outputProc{ppid: ppid, names: []string{string(rest[:end])}}
		rest = bytes.TrimLeft(rest[end:], "\x00")
		for i := 0; i < argc && i < 2 && len(rest) > 0; i++ {
			end = bytes.IndexByte(rest, 0)
			if end < 0 {
				end = len(rest)
			}
			p.names = append(p.names, string(rest[:end]))
			if end == len(rest) {
				break
			}
			rest = rest[end+1:]
		}
		return p, true
	}
}
