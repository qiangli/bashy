package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/capability"
)

func main() {
	// Keep sentence-exam measurements in separate tool-use columns.
	capability.HarnessCaps = append(capability.HarnessCaps, "tool-use-closed-link", "tool-use-closed-none")
	os.Exit(adapter.RunCobra(capability.NewCapabilityCmd(), "bashy capability:", nil))
}
