package main

import (
	"os"

	_ "github.com/qiangli/bashy/yoke/internal/adapter" // Apply standalone startup policy.
	"github.com/qiangli/bashy/yoke/pkg/kbcmd"
)

func main() {
	os.Exit(kbcmd.Run(os.Args[1:], os.Stdout, os.Stderr))
}
