//go:build !unix

package main

import (
	"fmt"
	"os"
	"os/exec"
)

// lockFile holds the lock as an exclusively created file. The gate host is
// Linux; this keeps the tool building elsewhere. A lock left by a crash is
// removed by hand, and the error says so.
func lockFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("%w: %s exists (%v)\n  fix: if no merge gate is running, delete that file", ErrBusy, path, err)
	}
	fmt.Fprintf(file, "%d\n", os.Getpid())
	file.Close()
	return func() { os.Remove(path) }, nil
}

func ownGroup(cmd *exec.Cmd) {}
