package main

import (
	"os"

	_ "github.com/qiangli/bashy/yoke/internal/adapter" // Apply standalone startup policy.
	"github.com/qiangli/bashy/yoke/pkg/inboxcmd"
)

func main() {
	os.Exit(inboxcmd.Run(os.Args[1:], os.Stdout, os.Stderr))
}
