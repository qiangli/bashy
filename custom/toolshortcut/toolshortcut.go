// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Package toolshortcut is the minimal legal import bridge for the
// optional/<agent-cli> standalone adapters: custom/ and optional/ are
// separate Go modules, and the actual mechanism
// (custom/internal/toolshortcut) is an internal package only custom/ code
// may import. This non-internal re-export lets optional/ (via a
// local-path replace in its go.mod) depend on the one mechanism retained
// under custom/, instead of carrying a second copy of it.
package toolshortcut

import (
	"io"
	"os"

	internal "github.com/qiangli/bashy/custom/internal/toolshortcut"
)

func RunToolShortcut(defaultTool string, args []string) int {
	return internal.RunToolShortcut(defaultTool, args)
}

func DispatchToolShortcut(toolName string, args []string, stdin *os.File, stdout, stderr io.Writer) int {
	return internal.DispatchToolShortcut(toolName, args, stdin, stdout, stderr)
}

func RunVendor(tool, agent string, yolo bool, args []string, lookup func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	return internal.RunVendor(tool, agent, yolo, args, lookup, stdin, stdout, stderr)
}
