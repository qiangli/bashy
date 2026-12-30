package main

import (
	"testing"

	"github.com/qiangli/bashy/yoke/internal/adapter"
)

func TestStandaloneDeps(t *testing.T) {
	adapter.AssertStandaloneDeps(t, "inbox", "github.com/qiangli/yoke/pkg/inboxcmd", "github.com/qiangli/yoke/pkg/commandcobra")
}
