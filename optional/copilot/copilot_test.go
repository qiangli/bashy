package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/qiangli/bashy/custom/adapter"
	"github.com/qiangli/bashy/custom/toolshortcut"
)

func TestStandaloneHelpAndDeps(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := toolshortcut.DispatchToolShortcut("copilot", []string{"--help"}, nil, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "session:  copilot") {
		t.Fatalf("copilot --help: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	adapter.AssertStandaloneDeps(t, "copilot", "github.com/qiangli/bashy/custom/toolshortcut")
}
