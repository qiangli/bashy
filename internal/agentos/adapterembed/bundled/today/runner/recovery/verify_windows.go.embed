//go:build windows

package recovery

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	advapi          = syscall.NewLazyDLL("advapi32.dll")
	kernel          = syscall.NewLazyDLL("kernel32.dll")
	getSecurityInfo = advapi.NewProc("GetSecurityInfo")
	convertSid      = advapi.NewProc("ConvertSidToStringSidW")
	localFree       = kernel.NewProc("LocalFree")
)

func verifyHandle(f *os.File, owner bool) error {
	h := syscall.Handle(f.Fd())
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("reparse point is not accepted")
	}
	if !owner {
		return nil
	}
	var sid, descriptor uintptr
	status, _, _ := getSecurityInfo.Call(uintptr(h), 1, 1, uintptr(unsafe.Pointer(&sid)), 0, 0, 0, uintptr(unsafe.Pointer(&descriptor)))
	if status != 0 {
		return syscall.Errno(status)
	}
	defer localFree.Call(descriptor)
	var str *uint16
	ok, _, err := convertSid.Call(sid, uintptr(unsafe.Pointer(&str)))
	if ok == 0 {
		return err
	}
	defer localFree.Call(uintptr(unsafe.Pointer(str)))
	current, err := user.Current()
	if err != nil {
		return err
	}
	var chars []uint16
	for p := unsafe.Pointer(str); ; p = unsafe.Add(p, 2) {
		ch := *(*uint16)(p)
		if ch == 0 {
			break
		}
		chars = append(chars, ch)
	}
	if ownerSID := syscall.UTF16ToString(chars); !strings.EqualFold(ownerSID, current.Uid) && !strings.EqualFold(ownerSID, "S-1-5-32-544") {
		return ErrOtherOwner
	}
	return nil
}

// Open each component from an already opened root, rejecting junctions and
// retaining the final directory handle throughout validation and use.
func openDirectoryRoot(path string) (*os.Root, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	volume := filepath.VolumeName(absolute)
	if volume == "" {
		return nil, fmt.Errorf("missing volume: %s", path)
	}
	base := volume + `\`
	relative, err := filepath.Rel(base, absolute)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	if relative == "." {
		return root, nil
	}
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		f, err := Open(root, part, true, false)
		if err != nil {
			root.Close()
			return nil, err
		}
		before, err := f.Stat()
		f.Close()
		if err != nil {
			root.Close()
			return nil, err
		}
		next, err := root.OpenRoot(part)
		if err != nil {
			root.Close()
			return nil, err
		}
		check, err := next.Open(".")
		if err != nil {
			next.Close()
			root.Close()
			return nil, err
		}
		after, err := check.Stat()
		check.Close()
		if err != nil || !os.SameFile(before, after) {
			next.Close()
			root.Close()
			return nil, fmt.Errorf("directory changed while opening: %s", part)
		}
		root.Close()
		root = next
	}
	return root, nil
}
