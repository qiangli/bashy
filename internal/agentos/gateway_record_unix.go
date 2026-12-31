//go:build !windows

package agentos

import "syscall"

// An ExtraFiles descriptor survives execve only with FD_CLOEXEC clear. Runtime
// descriptors opened after exec (such as Darwin's kqueue) always carry
// FD_CLOEXEC and must never be closed.
func isRecordFD(fd int) bool {
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
	if errno != 0 || flags&syscall.FD_CLOEXEC != 0 {
		return false
	}
	// Take a pipe too, so it is closed and never reaches a grandchild; only
	// bus.ProveGatewayParent decides whether a record is believed.
	var st syscall.Stat_t
	if syscall.Fstat(fd, &st) != nil {
		return false
	}
	mode := st.Mode & syscall.S_IFMT
	return mode == syscall.S_IFSOCK || mode == syscall.S_IFIFO
}
