package main

import (
	"testing"

	"github.com/qiangli/yoke/pkg/gomod"
)

func TestCatalogCommandsBringTheirOwnGo(t *testing.T) {
	for _, name := range []string{"update", "status"} {
		if cmd, _, err := newCmd().Find([]string{name}); err != nil || cmd.Name() != name {
			t.Errorf("fleet %s missing: %v", name, err)
		}
	}
	if gomod.GoCommand == nil {
		t.Error("fleet update would need a Go on PATH")
	}
}
