package main

import (
	"bytes"
	"testing"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
)

func TestStandaloneHelpAndDeps(t *testing.T) {
	cmd := social.NewProfileCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	if code := adapter.RunCobraArgs(cmd, []string{"--help"}, "bashy profile:", fleet.ExitCode); code != 0 || out.Len() == 0 {
		t.Fatalf("profile --help code=%d out=%q", code, out.String())
	}
	adapter.AssertStandaloneDeps(t, "profile")
}
