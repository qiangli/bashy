// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build unix

package adapter

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/spf13/cobra"
)

func TestRunCobraToolExitThree(t *testing.T) {
	checkToolExit(t, "exit 3", 3)
}

func TestRunCobraToolExitZero(t *testing.T) {
	checkToolExit(t, "exit 0", 0)
}

func TestRunCobraToolSignalExit(t *testing.T) {
	checkToolExit(t, "kill -TERM $$", 128+int(syscall.SIGTERM))
}

func checkToolExit(t *testing.T, body string, want int) {
	t.Helper()
	stub := filepath.Join(t.TempDir(), "stub-tool")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf 'tool stderr\\n' >&2\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{
		Use: "stub-tool",
		RunE: func(c *cobra.Command, args []string) error {
			child := exec.CommandContext(c.Context(), stub, args...)
			child.Stderr = c.ErrOrStderr()
			return child.Run()
		},
	}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	cmd.SetOut(&stderr)
	if got := RunCobraArgs(cmd, nil, "", nil); got != want {
		t.Errorf("exit status = %d, want %d", got, want)
	}
	if got, want := stderr.String(), "tool stderr\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}
