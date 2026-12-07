package main

import (
	"io"
	"os"
	"strings"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/adapt"
)

// nextStepWriter watches adapt's stderr for the two dead-end preflight
// failures so run can name the next command after them: adapt only covers
// commands with an adapter record, and the bare errors left agents with no
// way forward (todo 348b21cf).
type nextStepWriter struct {
	w           io.Writer
	noMatch     bool
	unsupported bool
}

func (n *nextStepWriter) Write(p []byte) (int, error) {
	s := string(p)
	if strings.Contains(s, "no adapter matches command") {
		n.noMatch = true
	}
	if strings.Contains(s, "does not support --") {
		n.unsupported = true
	}
	return n.w.Write(p)
}

func run(args []string, stdout, stderr io.Writer) int {
	cmd := adapt.NewCmd(adapt.PrepareJSONLens)
	adapter.DisableCompletion(cmd)
	next := &nextStepWriter{w: stderr}
	cmd.SetOut(stdout)
	cmd.SetErr(next)
	cmd.SetArgs(args)
	code := adapt.ExitCode(cmd.Execute())
	if code != 0 {
		switch {
		case next.noMatch:
			io.WriteString(stderr, "adapt: next: `bashy adapter list` shows the commands an adapter covers; add one with `bashy adapter add` (record fields: `bashy adapter schema`).\n")
		case next.unsupported:
			io.WriteString(stderr, "adapt: next: `bashy adapter show NAME` lists the options that adapter supports; `bashy adapter list` shows all adapters.\n")
		}
	}
	return code
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
