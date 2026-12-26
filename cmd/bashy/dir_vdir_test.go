package main

import (
	"testing"

	"github.com/qiangli/coreutils/tool"
)

func TestDirAndVdirLinked(t *testing.T) {
	for _, name := range []string{"dir", "vdir"} {
		if tool.Lookup(name) == nil {
			t.Errorf("tool.Lookup(%q) = nil; keep blank import in cmd/bashy/main.go", name)
		}
	}
}
