//go:build !windows

package agentos

import "syscall"

// An ExtraFiles pipe survives execve only with FD_CLOEXEC clear. Runtime
// descriptors opened after exec (such as Darwin's kqueue, whose fstat also
// reports S_IFIFO) always carry FD_CLOEXEC and must never be closed.
func isRecordPipeFD(fd int) bool {
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
	if errno != 0 || flags&syscall.FD_CLOEXEC != 0 {
		return false
	}
	var st syscall.Stat_t
	return syscall.Fstat(fd, &st) == nil && st.Mode&syscall.S_IFMT == syscall.S_IFIFO
}
