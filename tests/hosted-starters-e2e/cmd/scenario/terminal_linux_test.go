// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The two facts bashy reads to tell an attended assistant from a detached
// one: it has a terminal, and it is in that terminal's foreground.
func TestOnTerminalIsForeground(t *testing.T) {
	cmd := exec.Command("cat", "/proc/self/stat")
	done, err := onTerminal(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(out[strings.LastIndexByte(string(out), ')')+1:]))
	if fields[4] == "0" || fields[2] != fields[5] {
		t.Fatalf("terminal %s, group %s, foreground group %s: %s", fields[4], fields[2], fields[5], out)
	}
}
