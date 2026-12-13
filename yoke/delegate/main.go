package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/agentlaunch"
	"github.com/qiangli/yoke/pkg/chat"
)

func main() {
	agentlaunch.SetupShell = adapter.SetupShell
	os.Exit(adapter.RunCobra(chat.NewDelegateCmd(), "", nil))
}
