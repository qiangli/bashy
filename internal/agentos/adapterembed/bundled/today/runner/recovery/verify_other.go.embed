//go:build !windows

package recovery

import "os"

func verifyHandle(_ *os.File, _ bool) error { return nil }

func openDirectoryRoot(path string) (*os.Root, error) { return os.OpenRoot(path) }
