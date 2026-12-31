//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package main

import "os"

// On systems without poll, preserve the shell's input stream.
func emptyPipe(*os.File) bool { return false }
