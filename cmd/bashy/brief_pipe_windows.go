package main

import (
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Peek without consuming the first command. Only a disconnected writer
// with no remaining bytes means EOF.
func emptyPipe(in *os.File) bool {
	peek := windows.NewLazySystemDLL("kernel32.dll").NewProc("PeekNamedPipe")
	for {
		var available uint32
		ok, _, err := peek.Call(in.Fd(), 0, 0, 0, uintptr(unsafe.Pointer(&available)), 0)
		if ok == 0 {
			return err == windows.ERROR_BROKEN_PIPE
		}
		if available != 0 {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}
