//go:build windows

package agentos

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// outputProcessLookup answers from ONE Toolhelp snapshot. Windows keeps a
// dead parent's pid in the child's entry and reuses pids, so a parent link is
// accepted only when the parent was created before the child; a process that
// cannot be opened is unreadable. Toolhelp carries the image name only (an
// interpreter's script is not visible), so here a harness run by node is
// recognized by the markers it adds, not by name.
func outputProcessLookup() func(int) (outputProc, bool) {
	table := map[int]outputProc{}
	if snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0); err == nil {
		var pe windows.ProcessEntry32
		pe.Size = uint32(unsafe.Sizeof(pe))
		for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
			table[int(pe.ProcessID)] = outputProc{
				ppid:  int(pe.ParentProcessID),
				names: []string{windows.UTF16ToString(pe.ExeFile[:])},
			}
		}
		_ = windows.CloseHandle(snap)
	}
	return func(pid int) (outputProc, bool) {
		p, ok := table[pid]
		if !ok {
			return outputProc{}, false
		}
		born, ok := outputProcessCreated(pid)
		if !ok {
			return outputProc{}, false
		}
		parentBorn, ok := outputProcessCreated(p.ppid)
		if !ok || parentBorn > born {
			return outputProc{}, false
		}
		return p, true
	}
}

func outputProcessCreated(pid int) (int64, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, false
	}
	return created.Nanoseconds(), true
}
