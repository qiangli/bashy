package main

import (
	"os"

	_ "github.com/qiangli/bashy/yoke/internal/adapter" // Apply standalone startup policy.
	"github.com/qiangli/bashy/yoke/pkg/mbcmd"
)

func main() {
	os.Exit(mbcmd.Run(os.Args[1:], os.Stdout, os.Stderr))
}
