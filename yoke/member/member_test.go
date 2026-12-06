package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/fleet"
)

func TestStandaloneHelpAndDeps(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"store", "--help"}} {
		cmd := newMemberCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		if code := adapter.RunCobraArgs(cmd, args, "bashy member:", fleet.ExitCode); code != 0 || out.Len() == 0 {
			t.Fatalf("member %v code=%d out=%q", args, code, out.String())
		}
		if args[0] == "store" && !strings.Contains(out.String(), "Set, show, verify or unlink a circle's backing store") {
			t.Fatalf("member store --help did not reach yoke circle store command:\n%s", out.String())
		}
	}
	adapter.AssertStandaloneDeps(t, "member")
}
