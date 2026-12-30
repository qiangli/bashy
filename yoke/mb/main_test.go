package main

import (
	"testing"

	"github.com/qiangli/bashy/yoke/internal/adapter"
)

func TestStandaloneDeps(t *testing.T) {
	adapter.AssertStandaloneDeps(t, "mb", "github.com/qiangli/yoke/pkg/mbcmd", "github.com/qiangli/yoke/pkg/commandcobra", "github.com/qiangli/yoke/pkg/commswire")
}
