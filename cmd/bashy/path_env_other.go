//go:build !windows

package main

// respellInheritedPath is a no-op off Windows, where PATH is already PATH.
func respellInheritedPath() {}
