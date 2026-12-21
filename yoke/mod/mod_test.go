package main

import (
	"bytes"
	"testing"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/gomod"
)

func TestStandaloneHelpAndDeps(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := gomod.Run([]string{"--help"}, &out, &errBuf); code != 0 || out.Len() == 0 {
		t.Fatalf("mod --help code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	adapter.AssertStandaloneDeps(t, "mod")
}

// The adapter `bashy mod` runs links the toolchain, so gomod runs the go
// command `bashy go` runs: with GoCommand unset it fell back to a go on
// PATH, and a host whose only go is `bashy go` failed every pin move with
// "exec: go: executable file not found in $PATH" (todo 4fb11a04).
func TestAdapterRunsTheBashyGoToolchain(t *testing.T) {
	if gomod.GoCommand == nil {
		t.Fatal("the mod adapter must link external/gotoolchain so gomod.GoCommand is set")
	}
}
