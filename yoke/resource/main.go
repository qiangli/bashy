package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/resources"
)

func main() {
	os.Exit(adapter.RunCobra(resources.NewCommandWithPending(board.PendingWork), "bashy resource:", nil))
}
